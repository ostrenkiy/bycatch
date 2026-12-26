// Package service is one server for several people: it puts together the accounts and their pages
// (package account and web below it) and the inbox operations of package server, with a folder
// of inboxes for each space.
//
//	DATA/accounts.db                 who may do what
//	DATA/SPACE/PROJECT/buffer.db     the inbox of one project of one space
//	DATA/.copy-asked                 a wish for a copy at once, for whatever makes the copies
//
// It listens twice: one address for programs, which takes keys only, and one for people, which
// takes the cookie of their browser. Chat apps come to the first one too, to an address of their own
// with tokens of their own (package connector). It has the inbox and not the old tracker.
package service

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/ostrenkiy/bycatch/internal/account"
	"github.com/ostrenkiy/bycatch/internal/account/web"
	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/clock"
	"github.com/ostrenkiy/bycatch/internal/project"
	"github.com/ostrenkiy/bycatch/internal/server"
)

// DefaultPeopleAddr is where the pages are unless told otherwise; the programs' address is
// server.DefaultAddr.
const DefaultPeopleAddr = "127.0.0.1:7879"

// CopyAskedFile is made in the data directory when a key was taken back or an account deleted, so
// that going back to an older copy does not bring them back. Whoever makes the copies removes it.
const CopyAskedFile = ".copy-asked"

// Config is what Run needs.
type Config struct {
	DataDir      string
	ProgramsAddr string // HOST:PORT; empty means server.DefaultAddr
	PeopleAddr   string // empty means DefaultPeopleAddr
	ProgramsURL  string // the public addresses
	PeopleURL    string
	GitHub       web.GitHub
	AppClient    *http.Client // reads the documents of apps (web.Options); nil is the usual one
	Version      string       // of this program
	Limits       Limits       // zero means DefaultLimits
	Clock        clock.Clock  // nil means the system clock

	Ready func(programs, people string)

	// Log gets one line for each thing that happened (web.Event) and for each failure.
	Log func(format string, args ...any)
}

// Run serves until ctx is done.
func Run(ctx context.Context, cfg Config) error {
	if cfg.Limits == (Limits{}) {
		cfg.Limits = DefaultLimits
	}
	if cfg.Clock == nil {
		cfg.Clock = clock.System()
	}
	if cfg.Log == nil {
		cfg.Log = func(string, ...any) {}
	}
	accounts, err := account.Open(ctx, cfg.DataDir, cfg.Clock)
	if err != nil {
		return err
	}
	defer accounts.Close()
	all := newSpaces(cfg.DataDir, cfg.Limits, cfg.Clock.Now)
	defer all.close()

	site, err := web.New(web.Options{Accounts: accounts, Notes: all, GitHub: cfg.GitHub, URL: cfg.PeopleURL, API: cfg.ProgramsURL, Clock: cfg.Clock, AppClient: cfg.AppClient,
		Log: func(e web.Event) {
			switch e.What {
			case web.DidRemoveKey, web.DidEndCopied, web.DidDelete, web.DidSignOutAll:
				if err := askCopy(cfg.DataDir); err != nil {
					cfg.Log("a copy could not be asked for: %v", plain(err))
				}
			}
			cfg.Log("%s", line1(e))
		}})
	if err != nil {
		return err
	}

	// Deletions that a restart cut off are ended before anybody gets in.
	left, err := accounts.Unfinished(ctx)
	if err != nil {
		return err
	}
	for _, id := range left {
		if err := accounts.Delete(ctx, id, all.Delete); err != nil {
			cfg.Log("the deletion of account %s could not be ended: %v", id, err)
			continue
		}
		cfg.Log("the deletion of account %s was ended", id)
		if err := askCopy(cfg.DataDir); err != nil {
			cfg.Log("a copy could not be asked for: %v", plain(err))
		}
	}

	ctx, stop := context.WithCancel(ctx)
	defer stop()
	go func() {
		t := time.NewTicker(time.Minute)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if err := all.closeUnused(); err != nil {
					cfg.Log("an inbox could not be closed: %v", err)
				}
			}
		}
	}()

	return server.RunAccounts(ctx, or(cfg.ProgramsAddr, server.DefaultAddr), or(cfg.PeopleAddr, DefaultPeopleAddr),
		&gate{site, all}, apps(cfg, site, all), site, cfg.Version, cfg.Log, func(programs, people string) {
			if cfg.Ready != nil {
				cfg.Ready(programs, people)
			}
		})
}

func or(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// gate leads a key to the inboxes of its space (server.Accounts).
type gate struct {
	site *web.Site
	all  *spaces
}

func (g *gate) Open(r *http.Request) (server.Key, server.Inbox, func(), error) {
	k, err := g.site.Key(r)
	if err != nil {
		return server.Key{}, nil, nil, err
	}
	box, done, err := g.all.take(k.Space)
	if err != nil {
		return server.Key{}, nil, nil, err
	}
	return server.Key{Name: keyName(k)}, box, done, nil
}

// keyName is what a note says about the key it came with. The names of apps are ours, and those of
// computers are typed by people, so none of these can pass for an app.
func keyName(k account.Key) string {
	const app = "the app "
	if k.Kind == account.KindApp {
		return app + k.Name
	}
	if strings.HasPrefix(strings.ToLower(k.Name), app) {
		return "a key called " + k.Name
	}
	return k.Name
}

func (g *gate) End(r *http.Request) error { return g.site.EndKey(r) }

func askCopy(dir string) error {
	return os.WriteFile(filepath.Join(dir, CopyAskedFile), nil, 0o600)
}

// line1 is an event as one line of the log. Nothing in it is text of a person: Err is quoted,
// because it can hold what another server answered.
func line1(e web.Event) string {
	s := e.What
	for _, f := range [][2]string{{"account", e.Account}, {"key", e.Key}, {"from", e.From}} {
		if f[1] != "" {
			s += " " + f[0] + "=" + f[1]
		}
	}
	if e.Err != "" {
		s += fmt.Sprintf(" error=%q", e.Err)
	}
	return s
}

// settings is the file that says how the service runs. It holds a secret, so only the service may
// read it.
type settings struct {
	People       string `toml:"people"`
	Programs     string `toml:"programs"`
	PeopleAddr   string `toml:"people_addr"`
	GitHubID     string `toml:"github_id"`
	GitHubSecret string `toml:"github_secret"`
}

const settingsForm = `people = "https://app.example", programs = "https://api.example", github_id and github_secret, one to a line`

// Load reads the settings from a file into a Config. An error never shows what is in the file.
func Load(path string) (Config, error) {
	bad := func(format string, args ...any) (Config, error) {
		return Config{}, api.Errorf(api.CodeUsage, "the settings of the service in "+strings.ReplaceAll(path, "%", "%%")+" cannot be used: "+format, args...).
			Hint("%s", "it holds "+settingsForm)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return bad("%v", plain(err))
	}
	var s settings
	meta, err := toml.Decode(string(data), &s)
	if err != nil {
		var pe toml.ParseError
		if errors.As(err, &pe) {
			return bad("line %d is not TOML", pe.Position.Line)
		}
		return bad("a value is not a text")
	}
	if extra := meta.Undecoded(); len(extra) > 0 {
		return bad("it has no setting %q", extra[0].String())
	}
	for _, f := range [][2]string{{"people", s.People}, {"programs", s.Programs}, {"github_id", s.GitHubID}, {"github_secret", s.GitHubSecret}} {
		if strings.TrimSpace(f[1]) == "" {
			return bad("%s is missing", f[0])
		}
	}
	programs, err := project.CleanServerURL(s.Programs, "programs")
	if err != nil {
		return Config{}, err
	}
	return Config{PeopleURL: s.People, ProgramsURL: programs, PeopleAddr: s.PeopleAddr,
		GitHub: web.GitHub{ClientID: s.GitHubID, ClientSecret: s.GitHubSecret}}, nil
}

// Invite lets the GitHub user with this name make an account.
func Invite(ctx context.Context, dataDir, name string) error {
	a, err := account.Open(ctx, dataDir, nil)
	if err != nil {
		return err
	}
	defer a.Close()
	return a.Invite(ctx, web.ServiceGitHub, name)
}

// WatcherKey returns a new key for the watcher of the machine, which writes a note every few
// minutes. It has an account of its own, so that this is in nobody's inbox.
func WatcherKey(ctx context.Context, dataDir string) (string, error) {
	a, err := account.Open(ctx, dataDir, nil)
	if err != nil {
		return "", err
	}
	defer a.Close()
	return a.MachineKey(ctx, "watcher")
}

// Tried is what Try went through.
type Tried struct {
	Accounts int `json:"accounts"`
	Spaces   int `json:"spaces"`
	Projects int `json:"projects"`
	Notes    int `json:"notes"`
}

// Try opens everything in a data directory with this version, and reads and writes each file. It
// is for a copy, before an update: it leaves a dropped note in every inbox.
func Try(ctx context.Context, dataDir string) (Tried, error) {
	var t Tried
	if _, err := os.Stat(filepath.Join(dataDir, account.FileName)); errors.Is(err, fs.ErrNotExist) {
		return t, api.Errorf(api.CodeNotFound, "there is no %s in this directory", account.FileName).
			Hint("name the copy of a data directory of a server with accounts")
	}
	a, err := account.Open(ctx, dataDir, nil)
	if err != nil {
		return t, err
	}
	defer a.Close()
	ids, err := a.Try(ctx)
	if err != nil {
		return t, fmt.Errorf("%s: %w", account.FileName, err)
	}
	t.Accounts = len(ids)

	// By the folders and not by the accounts, so that nothing on the disk is left out.
	all := newSpaces(dataDir, DefaultLimits, time.Now)
	defer all.close()
	entries, err := os.ReadDir(dataDir)
	if err != nil {
		return t, plain(err)
	}
	for _, e := range entries {
		if !e.IsDir() || !spaceID.MatchString(e.Name()) {
			continue
		}
		b, done, err := all.take(e.Name())
		if err != nil {
			return t, err
		}
		names, err := projects(b.dir)
		for _, name := range names {
			var n int
			if n, err = tryInbox(ctx, b.inbox(name)); err != nil {
				err = fmt.Errorf("the inbox %s of the space %s: %w", name, e.Name(), err)
				break
			}
			t.Projects++
			t.Notes += n
		}
		done()
		if err != nil {
			return t, err
		}
		t.Spaces++
	}
	return t, nil
}

func tryInbox(ctx context.Context, b buffer.Buffer) (int, error) {
	before, err := b.List(ctx)
	if err != nil {
		return 0, err
	}
	now := time.Now()
	it, err := b.Add(ctx, buffer.Note{Title: "A trial before an update", Actor: "update", Session: "update", At: now})
	if err != nil {
		return 0, err
	}
	if got, err := b.Get(ctx, it.ID); err != nil {
		return 0, err
	} else if got.Title != it.Title {
		return 0, errors.New("a note came back changed")
	}
	if _, err := b.Sort(ctx, it.ID, buffer.Sorting{Outcome: buffer.Dropped, Pointer: "update", At: now}); err != nil {
		return 0, err
	}
	after, err := b.List(ctx)
	if err != nil {
		return 0, err
	}
	if len(after) != len(before) {
		return 0, fmt.Errorf("%d notes before the trial and %d after it", len(before), len(after))
	}
	return len(before), nil
}
