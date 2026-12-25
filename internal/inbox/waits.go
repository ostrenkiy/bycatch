package inbox

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/ostrenkiy/bycatch/internal/buffer"
)

// A person can answer on another computer, and the server cannot call this one. So the session that
// asked looks at the end of its turns, while something of its own waits for a person: waits/ has a
// folder for each such session and in it an empty file for each such item, named by its number.
// A session with nothing there asks the server nothing.

const (
	// waitsFor is how long a session is remembered that nobody went on with.
	waitsFor = 60 * 24 * time.Hour
	// lookAgain is how long a session leaves a server alone that it could not reach. Otherwise
	// every turn would wait for it, for as long as a question is open.
	lookAgain = 2 * time.Minute
	// lookedInVain is the file whose time says when that was.
	lookedInVain = "unreachable"
)

func (s *shared) waitsPath(session string) string {
	return filepath.Join(s.dir, "waits", short(session))
}

// follow remembers an item that waits for a person, for the session that noted it, and forgets
// one that does not.
func (s *shared) follow(it buffer.Item) {
	if s.dir == "" || it.Session == "" {
		return
	}
	name := strconv.FormatInt(it.ID, 10)
	if !it.Open() || !it.Waits {
		s.forget(it.Session, name)
		return
	}
	s.sweepWaits()
	s.write("waits/"+short(it.Session)+"/"+name, nil) // without it the next brief has the answer
}

func (s *shared) forget(session, name string) {
	os.Remove(filepath.Join(s.waitsPath(session), name))
	os.Remove(s.waitsPath(session)) // only when nothing is left in it
}

// followed returns the item of a session that was looked at longest ago, and whether it is time to
// look: something waits, and the server was not found to be away a moment ago.
func (s *shared) followed(session string) (id int64, due bool) {
	entries, err := os.ReadDir(s.waitsPath(session))
	if s.dir == "" || err != nil {
		return 0, false
	}
	var oldest time.Time
	for _, e := range entries {
		info, err := e.Info()
		if err != nil {
			continue
		}
		if e.Name() == lookedInVain {
			if age := time.Since(info.ModTime()); age >= 0 && age < lookAgain {
				return 0, false
			}
			continue
		}
		n, err := strconv.ParseInt(e.Name(), 10, 64)
		if err == nil && (id == 0 || info.ModTime().Before(oldest)) {
			id, oldest = n, info.ModTime()
		}
	}
	return id, id != 0
}

// look asks the server for a session whose own notes were all asked about, and has something that
// waits for a person. What was answered comes back as an item to ask about.
func (s *shared) look(ctx context.Context, session string, id int64, min int, at time.Time) ([]buffer.Item, error) {
	items, err := run(s, ctx, func() ([]buffer.Item, error) { return s.Buffer.Ask(ctx, session, min, at) })
	if err == nil {
		os.Remove(filepath.Join(s.waitsPath(session), lookedInVain))
		for _, it := range items {
			s.follow(it)
		}
		if len(items) == 0 {
			err = s.settle(ctx, session, id)
		}
	}
	if unavailable(err) {
		s.write("waits/"+short(session)+"/"+lookedInVain, nil)
	}
	return items, err
}

// settle looks at one item that a session follows, a different one each time: one that was sent
// home or dropped elsewhere is no news to the session, and nothing else would end the looking.
func (s *shared) settle(ctx context.Context, session string, id int64) error {
	name := strconv.FormatInt(id, 10)
	it, err := s.Buffer.Get(ctx, id)
	switch {
	case errors.Is(err, buffer.ErrNotFound):
		s.forget(session, name)
	case err != nil:
		return err
	case !it.Open(), !it.Waits && !it.AskedAt.IsZero():
		s.forget(session, name)
	default:
		now := time.Now()
		os.Chtimes(filepath.Join(s.waitsPath(session), name), now, now)
	}
	return nil
}

// sweepWaits deletes the folders of sessions that are long gone.
func (s *shared) sweepWaits() {
	entries, err := os.ReadDir(filepath.Join(s.dir, "waits"))
	if err != nil {
		return
	}
	for _, e := range entries {
		if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > waitsFor {
			os.RemoveAll(filepath.Join(s.dir, "waits", e.Name()))
		}
	}
}
