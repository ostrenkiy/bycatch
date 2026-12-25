package cli

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/project"
)

// A session may find our hooks more than once: in the user's own settings, in those of the
// repository, and in a plugin. A harness starts every one of them, side by side. The first to
// come does the work and the others say nothing, however they were installed.
//
// What they agree on is a file in the data directory, named after the event. It holds for hooks
// of different builds too, as long as both know of it, so its name is not to change lightly.

// hookOnceDir holds the claims, in the data directory.
const hookOnceDir = ".hooks"

// hookOnceFor is how long a claim holds. Hooks of one event start within moments of each other;
// the same event a second time (a session resumed twice) comes much later. A variable for tests.
var hookOnceFor = 10 * time.Second

// hookFirst reports whether this process is the first to handle an event, and claims it. Where
// that cannot be told it is: twice is a nuisance, and never would lose a question.
func hookFirst(cfg *project.Config, event, harness string, in hookInput) bool {
	if cfg.DataDir == "" || in.SessionID == "" {
		return true
	}
	if event == hookStop && in.TurnID == "" && in.LastMessage == "" {
		return true // nothing tells this turn from the next one, and no item is asked about twice anyway
	}
	dir := filepath.Join(cfg.DataDir, hookOnceDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return true
	}
	if event == hookStart {
		hookForget(dir)
	}
	return hookClaim(filepath.Join(dir, hookEventName(event, harness, in)))
}

// hookEventName is the same for every hook of one event, and for no other event.
func hookEventName(event, harness string, in hookInput) string {
	what, _ := json.Marshal([]any{event, harness, in.SessionID, in.Cwd, in.Source, in.Reason, in.StopHookActive, in.TurnID, in.LastMessage})
	sum := sha256.Sum256(what)
	return hex.EncodeToString(sum[:16])
}

func hookClaim(path string) bool {
	for range 2 {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			f.Close()
			return true
		}
		if !os.IsExist(err) {
			return true
		}
		if hookFresh(path) {
			return false
		}
		// An old claim. Whoever moves it away takes its place, and the look after the move
		// makes sure that it was not a new one, made since.
		old := fmt.Sprintf("%s.%d", path, os.Getpid())
		if os.Rename(path, old) != nil {
			return false
		}
		if hookFresh(old) {
			os.Rename(old, path)
			return false
		}
		os.Remove(old)
	}
	return false
}

func hookFresh(path string) bool {
	info, err := os.Stat(path)
	return err == nil && time.Since(info.ModTime()).Abs() < hookOnceFor
}

// hookForget deletes claims that nobody asks about any more.
func hookForget(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if info, err := e.Info(); err == nil && time.Since(info.ModTime()).Abs() > time.Hour {
			os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}

// hookFormerActs reports whether the program under its former name handles the sessions of this
// repository: it was set up then, its settings still call the old program, and that is still
// installed. It knows nothing of the claims, so this one leaves the repository to it.
func hookFormerActs(c *Context, cfg *project.Config, harness string) bool {
	if filepath.Base(cfg.File) != brand.FormerProjectFile() || !c.app.has(brand.Former) {
		return false
	}
	file := filepath.Join(".claude", "settings.json")
	if harness == project.ActorCodex {
		file = filepath.Join(".codex", "hooks.json")
	}
	text, err := os.ReadFile(filepath.Join(cfg.Root, file))
	return err == nil && bytes.Contains(text, []byte(`"`+brand.Former+` hook `))
}
