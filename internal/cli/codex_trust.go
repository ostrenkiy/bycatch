package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/home/run"
	"github.com/ostrenkiy/bycatch/internal/project"
	"github.com/ostrenkiy/bycatch/internal/setup"
)

// Codex runs a hook only after a person trusted it, and again after the hook changed. That is the
// person's to do: nothing here writes that trust or goes around it. Codex says how it stands when it is
// asked, so the person is told only where a step is left.

type codexTrust int

const (
	codexUnknown codexTrust = iota // no Codex to ask, one that doesn't say, or none of our hooks
	codexTrusted
	codexUntrusted
	codexHooksOff // trusted, and switched off by the person
)

// codexEvents are the hooks of ours that Codex runs, by its name for the event.
var codexEvents = map[string]string{"sessionStart": hookStart, "postToolUse": hookFile, "stop": hookStop, "sessionEnd": hookEnd}

// askCodexTrust asks Codex about our hooks in a directory. Those of a repository count there alone.
func askCodexTrust(c *Context, dir string, wait time.Duration) codexTrust {
	ask := c.app.CodexHooks
	if ask == nil {
		ask = run.CodexHooks
	}
	ctx, cancel := context.WithTimeout(c.Context(), wait)
	defer cancel()
	answer, err := ask(ctx, dir)
	if err != nil {
		return codexUnknown
	}
	return readCodexTrust(answer)
}

// readCodexTrust reads the answer to hooks/list. Our hooks can be there more than once, in the
// person's settings, in the repository and in the plugin, and one of each event is enough.
func readCodexTrust(answer []byte) codexTrust {
	var list struct {
		Data []struct {
			Hooks []struct {
				Event   string `json:"eventName"`
				Command string `json:"command"`
				Plugin  string `json:"pluginId"`
				Trust   string `json:"trustStatus"`
				Enabled bool   `json:"enabled"`
			} `json:"hooks"`
		} `json:"data"`
	}
	if json.Unmarshal(answer, &list) != nil {
		return codexUnknown
	}
	best := map[string]codexTrust{}
	better := map[codexTrust]int{codexUntrusted: 1, codexHooksOff: 2, codexTrusted: 3}
	for _, place := range list.Data {
		for _, h := range place.Hooks {
			event, known := codexEvents[h.Event]
			ours := strings.HasPrefix(h.Plugin, brand.Name+"@") || strings.Contains(h.Command, brand.Cmd("hook", event, "--harness", "codex"))
			if !known || !ours {
				continue
			}
			state := codexUnknown
			switch {
			case h.Trust == "untrusted" || h.Trust == "modified":
				state = codexUntrusted
			case (h.Trust == "trusted" || h.Trust == "managed") && h.Enabled:
				state = codexTrusted
			case h.Trust == "trusted" || h.Trust == "managed":
				state = codexHooksOff
			}
			if before, seen := best[event]; !seen || better[state] > better[before] {
				best[event] = state
			}
		}
	}
	whole := codexUnknown
	for _, state := range best {
		if state == codexUnknown {
			return codexUnknown
		}
		if whole == codexUnknown || better[state] < better[whole] {
			whole = state
		}
	}
	return whole
}

const (
	codexSaid      = ".said-codex-trust" // in the data directory
	codexSaidAgain = 24 * time.Hour
	codexPrimeWait = 3 * time.Second // a session waits for this
)

// codexTrustLine tells a session in Codex that no hook ran at its start because nobody trusted
// them, with the step for the person. It looks once a day at most.
func codexTrustLine(c *Context, cfg *project.Config) string {
	if harness, _ := project.SessionOf(c.Env); harness != project.ActorCodex || project.InCodexSandbox(c.Env) ||
		cfg.DataDir == "" || checkRan(c, cfg, cfg.DataDir, harness) {
		return ""
	}
	said := filepath.Join(cfg.DataDir, codexSaid)
	if info, err := os.Stat(said); err == nil && c.Now().Sub(info.ModTime()).Abs() < codexSaidAgain {
		return ""
	}
	if os.MkdirAll(cfg.DataDir, 0o700) != nil || os.WriteFile(said, nil, 0o600) != nil {
		return "" // it would come up every time
	}
	_ = os.Chtimes(said, c.Now(), c.Now())
	if askCodexTrust(c, c.Dir, codexPrimeWait) != codexUntrusted {
		return ""
	}
	return "Codex runs no hook of " + brand.Title + " here, because the person has not trusted them yet. At the end of your reply, tell them so in one or two lines, with the way that fits: " +
		setup.CodexTrust + " Leave the step to them, and don't change the settings of Codex for it.\n"
}
