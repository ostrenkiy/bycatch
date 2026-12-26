package cli

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/client"
	"github.com/ostrenkiy/bycatch/internal/project"
	"github.com/ostrenkiy/bycatch/internal/setup"
)

// Nothing told a person that there is a new version. Now the session that starts says it, and
// offers to update. With a server the word comes along with its answers. Without one the
// install script of the last release is read, once a day at most, which `version --notice off` ends.

const (
	// newerFile lies in the data directory, under a name that no project can have.
	newerFile = ".new-version"
	// newerAsk is how long an answer of the download page counts, and newerAgain how long a word about
	// the same version rests.
	newerAsk   = 24 * time.Hour
	newerAgain = 7 * 24 * time.Hour
	// newerWait is the longest that the start of a session waits for the page.
	newerWait = time.Second
)

// newerState is what this computer remembers of it.
type newerState struct {
	Off    bool      `json:"off,omitempty"`
	Asked  time.Time `json:"asked,omitzero"` // when the page was last asked, whether or not it answered
	Newest string    `json:"newest,omitempty"`
	Said   string    `json:"said,omitempty"` // the version that a session was last told of
	SaidAt time.Time `json:"said_at,omitzero"`
}

func readNewer(dataDir string) (s newerState) {
	if data := setupRead(filepath.Join(dataDir, newerFile)); data != nil {
		_ = json.Unmarshal(data, &s)
	}
	if !client.Released(s.Newest) {
		s.Newest = ""
	}
	return s
}

func (s newerState) write(dataDir string) error {
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return err
	}
	return replaceFile(filepath.Join(dataDir, newerFile), string(data)+"\n")
}

// newerThan reports whether version is a release after this one. A build that is no release is
// compared with nothing.
func newerThan(version, own string) bool {
	if !client.Released(version) || !client.Released(own) {
		return false
	}
	a, b := strings.Split(version[1:], "."), strings.Split(own[1:], ".")
	for i := range a {
		x, _ := strconv.Atoi(a[i])
		y, _ := strconv.Atoi(b[i])
		if x != y {
			return x > y
		}
	}
	return false
}

// askNewest asks the download page.
func (c *Context) askNewest(ctx context.Context, wait time.Duration) (string, error) {
	if c.app.Newest != nil {
		return c.app.Newest(ctx)
	}
	return client.Newest(ctx, setup.InstallAt+"/install.sh", wait)
}

// newerLine is the word at the start of a session, or nothing. It is about the program that the
// hooks start, which is this one. A machine in a cloud gets its program from a setup script
// and is gone after the session, so nothing is asked or said there.
func newerLine(ctx context.Context, c *Context, cfg *project.Config) string {
	if !client.Released(Version) || cfg.DataDir == "" || c.Env.Get(envCloud) != "" || c.Env.Get("CI") != "" {
		return ""
	}
	s, now := readNewer(cfg.DataDir), c.Now()
	if s.Off {
		return ""
	}
	was := s
	if cfg.Server != "" {
		for _, cl := range c.opened {
			if h, ok := cl.(interface{ Version() string }); ok && h.Version() != "" {
				s.Newest = h.Version()
			}
		}
	} else if now.Sub(s.Asked) >= newerAsk || now.Before(s.Asked) {
		s.Asked = now
		// Kept first: where it cannot be kept, every session would ask.
		if s.write(cfg.DataDir) != nil {
			return ""
		}
		if v, err := c.askNewest(ctx, newerWait); err == nil {
			s.Newest = v
		}
	}
	tell := newerThan(s.Newest, Version) && (s.Said != s.Newest || now.Sub(s.SaidAt) >= newerAgain)
	if tell {
		s.Said, s.SaidAt = s.Newest, now
	}
	if s != was && s.write(cfg.DataDir) != nil || !tell {
		return ""
	}
	how := "It is updated the way it was installed"
	if run := newerCommand(c); run != "" {
		how = "After their yes: `" + run + "`. Then they restart their agent"
	}
	return fmt.Sprintf("%s %s is out, and this computer has %s. Tell the person in one line, after what they asked for, and offer to update. %s. This is no leftover: do not note it.\n",
		brand.Title, s.Newest, Version, how)
}

// newerCommand updates this program the way it was installed, or is empty where that is not known.
func newerCommand(c *Context) string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	real := exe
	if to, err := filepath.EvalSymlinks(exe); err == nil {
		real = to
	}
	place, err := setupPlaces(c)
	if err != nil {
		return ""
	}
	return updateCommand(filepath.ToSlash(real), filepath.ToSlash(place.Home), filepath.ToSlash(place.Claude), cmp.Or(c.app.System, runtime.GOOS), project.ComputerIsSetUp(place.DataDir))
}

// updateCommand goes by where the program lies. Paths have forward slashes. Homebrew and Scoop
// renew the program alone, so on a computer that is set up the setup follows, which renews the skill
// and the hooks and keeps every choice. The install line runs it by itself.
func updateCommand(program, home, claude, system string, isSetUp bool) string {
	lower := strings.ToLower(program)
	then := func(sep string) string {
		if !isSetUp {
			return ""
		}
		return sep + brand.Cmd("setup")
	}
	switch {
	case strings.Contains(program, "/Cellar/"):
		return "brew upgrade " + brand.Name + then(" && ")
	case strings.Contains(lower, "/scoop/"):
		return "scoop update; scoop update " + brand.Name + then("; ")
	case strings.HasPrefix(lower, strings.ToLower(claude)+"/plugins/"):
		return fmt.Sprintf("claude plugin marketplace update %[1]s; claude plugin update %[1]s@%[1]s", brand.Name)
	case !strings.HasPrefix(lower, strings.ToLower(home)+"/.local/bin/"):
		return ""
	case system == "windows":
		return `powershell -NoProfile -Command "irm ` + setup.InstallAt + `/install.ps1 | iex"`
	}
	return "curl -fsSL " + setup.InstallAt + "/install.sh | sh"
}

// newerWhere is where the program lies, which often says how it came there.
func newerWhere() string {
	exe, _ := os.Executable()
	return flat(exe)
}
