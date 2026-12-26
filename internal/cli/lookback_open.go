package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/project"
)

// A person says once that a project may be looked back at: when `lookback PROJECT` asks them. That
// opens this project for this session, and `lookback --part N`, which the setup lets run without a
// question, prints parts of it and of nothing else. So the yes stands before the private text, and
// not before each part of it (docs/decisions/2026-12-26-one-yes-opens-one-project.md).

// lookbackOpenFor is how long a project stays open. A long look back takes less, and a chat that is
// gone on with the next day asks again.
const lookbackOpenFor = 4 * time.Hour

// lookbackOpen is the project that a session has open. The parts are cut by days and until, so they
// are kept with it: each part is then the same text whenever it is asked for.
type lookbackOpen struct {
	Dir   string    `json:"dir"`
	Name  string    `json:"name"`
	Days  int       `json:"days"`
	Until time.Time `json:"until"`
	At    time.Time `json:"at"`
}

// lookbackOpened is the file of this session. A data directory inside a repository is not the
// person's own: what lies there could have come with the repository, a yes included.
func lookbackOpened(c *Context) (string, error) {
	dataDir, err := project.DataDir(c.Env, c.Dir)
	if err != nil {
		return "", err
	}
	if !project.OwnDataDir(dataDir) {
		return "", api.Errorf(api.CodeRefused, "the data directory lies in a repository, so what it says about a person's yes does not count")
	}
	// Only the id matters, and it is to be the same in every directory.
	who, err := project.Identity(c.Env, "", c.app.host())
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(who.Actor + " " + who.Session))
	return filepath.Join(dataDir, project.LookbackDir, hex.EncodeToString(sum[:16])), nil
}

// openLookback opens a project for this session, in place of the one before. What other sessions had
// open and is over is taken away on the way.
func openLookback(c *Context, open lookbackOpen) error {
	file, err := lookbackOpened(c)
	if err != nil {
		return err
	}
	dir := filepath.Dir(file)
	text, err := json.Marshal(open)
	if err == nil {
		err = os.MkdirAll(dir, 0o700)
	}
	if err == nil {
		err = os.WriteFile(file, text, 0o600)
	}
	if err != nil {
		return api.Errorf(api.CodeRefused, "could not keep that this project was chosen: %v", err).
			Hint("in a sandbox, ask the person to let this one command run outside it; the parts then need no question")
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > lookbackOpenFor {
			os.Remove(filepath.Join(dir, e.Name()))
		}
	}
	return nil
}

// openedLookback is the project that this session has open.
func openedLookback(c *Context) (lookbackOpen, error) {
	var open lookbackOpen
	file, err := lookbackOpened(c)
	if err != nil {
		return open, err
	}
	text, err := os.ReadFile(file)
	if err == nil {
		err = json.Unmarshal(text, &open)
	}
	if age := c.Now().Sub(open.At); err != nil || open.Dir == "" || age < 0 || age > lookbackOpenFor {
		return lookbackOpen{}, api.Errorf(api.CodeRefused, "no project is open for a look back in this session").
			Hint("%s opens the one that the person chose, for %d hours", brand.Cmd("lookback", "PROJECT"), int(lookbackOpenFor.Hours()))
	}
	return open, nil
}
