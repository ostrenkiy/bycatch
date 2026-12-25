package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/ostrenkiy/bycatch/internal/account/web"
	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/inbox"
	"github.com/ostrenkiy/bycatch/internal/project"
)

// Limits is the most that one space can have, so that nobody fills the disk of everybody.
type Limits struct {
	Projects int
	Open     int   // notes of one project that are not sorted
	Bytes    int64 // on the disk
}

// DefaultLimits are far above what the owner's own projects ever had.
var DefaultLimits = Limits{Projects: 200, Open: 2000, Bytes: 200 << 20}

const (
	closeAfter   = 5 * time.Minute // an inbox that nobody uses for this long is closed
	measureEvery = time.Minute     // how old the measured size of a space may be
)

// spaces are the inboxes of everybody: a folder for each space, named by its id, and in it one
// for each project. A request gets the inboxes of its own space and has no way to name another.
type spaces struct {
	dir    string
	limits Limits
	now    func() time.Time

	mu     sync.Mutex
	open   map[string]*space
	gone   map[string]bool // deleted, for requests that began before
	closed bool
}

type space struct {
	hub   *inbox.Hub
	users int
	used  time.Time
	idle  chan struct{} // closed when the last user leaves a space that is being deleted

	size     int64
	measured time.Time
}

func newSpaces(dir string, limits Limits, now func() time.Time) *spaces {
	return &spaces{dir: dir, limits: limits, now: now, open: map[string]*space{}, gone: map[string]bool{}}
}

var spaceID = regexp.MustCompile(`^[0-9a-f]{32}$`)

func (s *spaces) path(id string) (string, error) {
	if !spaceID.MatchString(id) {
		return "", api.Errorf(api.CodeInternal, "a space has an id that cannot be a folder")
	}
	return filepath.Join(s.dir, id), nil
}

// take returns the inboxes of a space for one request, and what to call when it is over.
func (s *spaces) take(id string) (*spaceInbox, func(), error) {
	dir, err := s.path(id)
	if err != nil {
		return nil, nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, nil, api.Errorf(api.CodeUnavailable, "the server is stopping").Hint("try again when it is back")
	}
	if s.gone[id] {
		return nil, nil, api.Errorf(api.CodeUnauthorized, "this account is deleted")
	}
	sp := s.open[id]
	if sp == nil {
		sp = &space{hub: inbox.NewHub(dir)}
		s.open[id] = sp
	}
	sp.users++
	var once sync.Once
	return &spaceInbox{all: s, sp: sp, dir: dir}, func() {
		once.Do(func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			sp.users--
			sp.used = s.now()
			if sp.users == 0 && sp.idle != nil {
				close(sp.idle)
				sp.idle = nil
			}
		})
	}, nil
}

// closeUnused closes the spaces nobody used for a while: an open inbox costs memory and files.
func (s *spaces) closeUnused() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var errs []error
	for id, sp := range s.open {
		if sp.users == 0 && s.now().Sub(sp.used) >= closeAfter {
			errs = append(errs, sp.hub.Close())
			delete(s.open, id)
		}
	}
	return errors.Join(errs...)
}

func (s *spaces) close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	var errs []error
	for _, sp := range s.open {
		errs = append(errs, sp.hub.Close())
	}
	s.open = nil
	return errors.Join(errs...)
}

// spaceInbox is the inbox operations of one space, within its limits. It is a server.Inbox.
type spaceInbox struct {
	all *spaces
	sp  *space
	dir string
}

func (b *spaceInbox) Has(op string) bool { return inbox.Is(op) }

func (b *spaceInbox) Dispatch(ctx context.Context, name, op string, meta api.Meta, args json.RawMessage) (json.RawMessage, error) {
	if inbox.Grows(op) {
		if err := b.room(ctx, name, op, args); err != nil {
			return nil, err
		}
	}
	return b.sp.hub.Dispatch(ctx, name, op, meta, args)
}

// room refuses what would go over a limit. Reading and sorting always work, so that a person can
// make room. Two requests at once can go over by what one of them brings, which does no harm.
func (b *spaceInbox) room(ctx context.Context, name, op string, args json.RawMessage) error {
	size, err := b.size()
	if err != nil {
		return err
	}
	lim := b.all.limits
	if size >= lim.Bytes {
		return api.Errorf(api.CodeRefused, "your space is full: it has %d MB", lim.Bytes>>20).
			Hint("nothing was saved: ask whoever runs the server for more room")
	}
	if !inbox.Adds(op) {
		return nil
	}
	if _, err := os.Stat(buffer.Path(project.StoreDir(b.dir, name))); errors.Is(err, fs.ErrNotExist) {
		have, err := projects(b.dir)
		if err != nil {
			return err
		}
		if len(have) >= lim.Projects {
			return api.Errorf(api.CodeRefused, "your space has %d projects, and that is the most it can have", len(have)).
				Hint("the note is not saved: use the name of a project that is there")
		}
	}
	items, err := b.inbox(name).List(ctx) // none, where the project is new
	if err != nil {
		return err
	}
	if n := inbox.Brings(op, args, items); len(items)+n > lim.Open && n > 0 {
		return api.Errorf(api.CodeRefused, "%s has %d unsorted notes, and the most it can have is %d", name, len(items), lim.Open).
			Hint("nothing was saved: sort some of them first")
	}
	return nil
}

// inbox is the inbox of one project as the loop uses it.
func (b *spaceInbox) inbox(name string) buffer.Buffer { return inbox.New(line{b.sp.hub, name}) }

// line leads to inboxes in this process (inbox.Caller).
type line struct {
	hub interface {
		Dispatch(ctx context.Context, project, op string, meta api.Meta, args json.RawMessage) (json.RawMessage, error)
	}
	name string
}

func (l line) Call(ctx context.Context, op string, args, result any) error {
	data, err := json.Marshal(args)
	if err != nil {
		return err
	}
	out, err := l.hub.Dispatch(ctx, l.name, op, api.Meta{}, data)
	if err != nil {
		return err
	}
	return json.Unmarshal(out, result)
}

func (line) Close() error { return nil }

func (b *spaceInbox) size() (int64, error) {
	b.all.mu.Lock()
	size, at := b.sp.size, b.sp.measured
	b.all.mu.Unlock()
	if now := b.all.now(); at.IsZero() || now.Sub(at) >= measureEvery {
		var err error
		if size, err = sizeOf(b.dir); err != nil {
			return 0, err
		}
		b.all.mu.Lock()
		b.sp.size, b.sp.measured = size, now
		b.all.mu.Unlock()
	}
	return size, nil
}

func sizeOf(dir string) (n int64, err error) {
	err = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil // no note yet, or a file that SQLite just removed
		}
		if err != nil || d.IsDir() {
			return err
		}
		if info, err := d.Info(); err == nil {
			n += info.Size()
		}
		return nil
	})
	return n, plain(err)
}

// projects lists the projects that have an inbox in a space.
func projects(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() || !project.ValidName(e.Name()) {
			continue
		}
		if _, err := os.Stat(buffer.Path(project.StoreDir(dir, e.Name()))); err == nil {
			names = append(names, e.Name())
		}
	}
	return names, plain(err)
}

// plain takes the path out of a file error, since an answer or a log could show it.
func plain(err error) error {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return fmt.Errorf("%s: %w", pe.Op, pe.Err)
	}
	return err
}

// Usage, Export and Delete are what the account page does with a space (web.Notes).

func (s *spaces) Usage(ctx context.Context, id string) (web.Usage, error) {
	b, done, err := s.take(id)
	if err != nil {
		return web.Usage{}, err
	}
	defer done()
	names, err := projects(b.dir)
	if err != nil {
		return web.Usage{}, err
	}
	u := web.Usage{Projects: len(names)}
	for _, name := range names {
		items, err := b.inbox(name).List(ctx)
		if err != nil {
			return web.Usage{}, err
		}
		u.Notes += len(items)
	}
	u.Bytes, err = sizeOf(b.dir)
	return u, err
}

// Export writes the inboxes as the files a server of one's own can use: unpacked into a folder,
// `serve --inbox --data FOLDER` opens them.
func (s *spaces) Export(ctx context.Context, id string, add func(string) (io.Writer, error)) error {
	b, done, err := s.take(id)
	if err != nil {
		return err
	}
	defer done()
	names, err := projects(b.dir)
	if err != nil {
		return err
	}
	tmp, err := os.MkdirTemp("", "export-")
	if err != nil {
		return plain(err)
	}
	defer os.RemoveAll(tmp)
	for i, name := range names {
		whole := filepath.Join(tmp, fmt.Sprintf("%d.db", i))
		if err := copyDB(ctx, buffer.Path(project.StoreDir(b.dir, name)), whole); err != nil {
			return err
		}
		if err := exportFile(add, "projects/"+name+"/"+buffer.FileName, whole); err != nil {
			return err
		}
		os.Remove(whole)
	}
	return nil
}

func exportFile(add func(string) (io.Writer, error), as, from string) error {
	f, err := os.Open(from)
	if err != nil {
		return plain(err)
	}
	defer f.Close()
	w, err := add(as)
	if err != nil {
		return err
	}
	_, err = io.Copy(w, f)
	return err
}

// copyDB makes a whole copy of a database that is in use. Copying the file would miss what is
// still in its log.
func copyDB(ctx context.Context, from, to string) error {
	u := url.URL{Scheme: "file", Path: "/" + strings.TrimPrefix(filepath.ToSlash(from), "/"), RawQuery: "mode=ro&_pragma=busy_timeout(10000)"}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return err
	}
	defer db.Close()
	_, err = db.ExecContext(ctx, `VACUUM INTO ?`, to)
	return err
}

// Delete deletes a space. Nothing gets in any more, and what is running ends first.
func (s *spaces) Delete(ctx context.Context, id string) error {
	dir, err := s.path(id)
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.gone[id] = true
	sp := s.open[id]
	var idle chan struct{}
	if sp != nil && sp.users > 0 {
		if sp.idle == nil {
			sp.idle = make(chan struct{})
		}
		idle = sp.idle
	}
	s.mu.Unlock()
	if idle != nil {
		select {
		case <-idle:
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(30 * time.Second):
			return errors.New("a request to this space does not end")
		}
	}
	s.mu.Lock()
	if sp = s.open[id]; sp != nil {
		delete(s.open, id)
	}
	s.mu.Unlock()
	if sp != nil {
		if err := sp.hub.Close(); err != nil {
			return err
		}
	}
	return plain(os.RemoveAll(dir))
}
