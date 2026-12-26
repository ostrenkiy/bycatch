package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// codexSays is an answer of Codex 0.180.0 to hooks/list, with one hook of ours for each event in the
// state given, and what stands beside them.
func codexSays(beside string, states ...string) json.RawMessage {
	var hooks []string
	for i, event := range [][2]string{{"sessionStart", "session-start"}, {"postToolUse", "file"}, {"stop", "stop"}, {"sessionEnd", "session-end"}} {
		state, enabled := states[min(i, len(states)-1)], true
		if state == "off" {
			state, enabled = "trusted", false
		}
		hooks = append(hooks, fmt.Sprintf(`{"key":"/h/.codex/hooks.json:x:0:0","eventName":%q,"handlerType":"command","source":"user","pluginId":null,"enabled":%t,"trustStatus":%q,`+
			`"command":"command -v bycatch >/dev/null 2>&1 && bycatch hook %s --harness codex || true"}`, event[0], enabled, state, event[1]))
	}
	return json.RawMessage(`{"data":[{"cwd":"/r","errors":[],"warnings":[],"hooks":[` + strings.Join(hooks, ",") + beside + `]}]}`)
}

// pluginSays are the four hooks of the plugin in such an answer.
func pluginSays(trust string) (out string) {
	for _, event := range []string{"sessionStart", "postToolUse", "stop", "sessionEnd"} {
		out += fmt.Sprintf(`,{"eventName":%q,"pluginId":"bycatch@bycatch","enabled":true,"trustStatus":%q,"command":"sh \"$PLUGIN_ROOT/hooks/run.sh\" x"}`, event, trust)
	}
	return out
}

func codexAnswers(answer json.RawMessage) func(context.Context, string) (json.RawMessage, error) {
	return func(context.Context, string) (json.RawMessage, error) { return answer, nil }
}

func TestReadCodexHooks(t *testing.T) {
	for _, tt := range []struct {
		name   string
		answer json.RawMessage
		want   codexTrust
	}{
		{"all trusted", codexSays("", "trusted"), codexTrusted},
		{"by the rules of a company", codexSays("", "managed"), codexTrusted},
		{"none trusted", codexSays("", "untrusted"), codexUntrusted},
		{"one is new", codexSays("", "trusted", "untrusted", "trusted"), codexUntrusted},
		{"changed since", codexSays("", "modified"), codexUntrusted},
		{"one is off", codexSays("", "trusted", "off", "trusted"), codexHooksOff},
		{"the plugin is trusted and these are not", codexSays(pluginSays("trusted"), "untrusted"), codexTrusted},
		{"the plugin is not and these are", codexSays(pluginSays("untrusted"), "trusted"), codexTrusted},
		{"somebody else's hook does not count", codexSays(`,{"eventName":"stop","enabled":true,"trustStatus":"untrusted","command":"say done"}`, "trusted"), codexTrusted},
		{"a word we don't know", codexSays("", "trusted", "perhaps"), codexUnknown},
		{"none of ours", json.RawMessage(`{"data":[{"hooks":[{"eventName":"stop","enabled":true,"trustStatus":"trusted","command":"say done"}]}]}`), codexUnknown},
		{"nothing", json.RawMessage(`{}`), codexUnknown},
		{"another form", json.RawMessage(`{"data":"no"}`), codexUnknown},
	} {
		if got := readCodexHooks(tt.answer).trust; got != tt.want {
			t.Errorf("%s: %d, want %d", tt.name, got, tt.want)
		}
	}
}

func TestCheckSaysWhetherCodexTrustsTheHooks(t *testing.T) {
	x, _ := checkCLI(t)
	for _, tt := range []struct{ trust, state, next string }{
		{"trusted", checkOK, ""}, {"untrusted", checkProblem, "Trust all"}, {"off", checkProblem, "switch it on"},
	} {
		x.CodexHooks = codexAnswers(codexSays("", tt.trust))
		if got := x.check(t).part(t, "Codex"); got.State != tt.state || !strings.Contains(got.Next, tt.next) || tt.next == "" && got.Next != "" {
			t.Errorf("%s: %+v", tt.trust, got)
		}
	}
}

func TestCheckNamesThePluginInCodex(t *testing.T) {
	const spare = "the plugin does their work"
	x, _ := checkCLI(t)
	for _, tt := range []struct {
		own, plugin, state string
		spare              bool
	}{{"untrusted", "trusted", checkOK, true}, {"trusted", "trusted", checkOK, false}, {"untrusted", "untrusted", checkProblem, false}} {
		x.CodexHooks = codexAnswers(codexSays(pluginSays(tt.plugin), tt.own))
		got := x.check(t).part(t, "Codex")
		if got.State != tt.state || !strings.Contains(got.Says, "the plugin is there") || strings.Contains(got.Says, spare) != tt.spare {
			t.Errorf("own %s, plugin %s: %+v", tt.own, tt.plugin, got)
		}
	}

	// Without any setup the plugin is still named, and without the plugin Codex is not.
	bare, home := newSetupCLI(t)
	plugin := filepath.Join(home, ".codex", "config.toml")
	if err := os.WriteFile(plugin, []byte("[plugins.\"bycatch@bycatch\"]\nenabled = true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for beside, want := range map[string]bool{strings.TrimPrefix(pluginSays("trusted"), ","): true, "": false} {
		bare.CodexHooks = codexAnswers(json.RawMessage(`{"data":[{"hooks":[` + beside + `]}]}`))
		if r := bare.run("check"); strings.Contains(r.Stdout, "the plugin is there, and you trusted its hooks") != want || !strings.Contains(r.Stdout, "neither this computer") {
			t.Errorf("no setup, plugin %t: exit %d\n%s%s", want, r.Code, r.Stdout, r.Stderr)
		}
	}
}

// The app of Codex can be there and never have been used. A check must not start it: it would make its
// folder, and the next check would miss our files in it.
func TestCheckStartsNoCodexThatWasNeverUsed(t *testing.T) {
	x, home := newSetupCLI(t)
	folder := filepath.Join(home, ".codex")
	if err := os.Remove(folder); err != nil {
		t.Fatal(err)
	}
	x.CodexHooks = func(context.Context, string) (json.RawMessage, error) {
		return nil, os.MkdirAll(folder, 0o755)
	}
	if r := x.run("check"); !strings.Contains(r.Stdout, "neither this computer") {
		t.Errorf("exit %d\n%s%s", r.Code, r.Stdout, r.Stderr)
	}
	if _, err := os.Stat(folder); err == nil {
		t.Error("the check started Codex, which made its folder")
	}
}

// The step is left out where the hooks are trusted already. The question is about the person's own hooks
// alone, not about those of the repository that the setup is run in.
func TestSetupLeavesOutTheTrustThatIsThere(t *testing.T) {
	x, home := newSetupCLI(t)
	for trust, want := range map[string]bool{"trusted": false, "untrusted": true} {
		asked := ""
		x.CodexHooks = func(_ context.Context, dir string) (json.RawMessage, error) {
			asked = dir
			return codexSays("", trust), nil
		}
		r := x.run("setup", "--ask-first", "none")
		if r.Code != 0 || strings.Contains(r.Stdout, "Trust all") != want || asked != home {
			t.Errorf("%s, asked in %s, want %s: exit %d\n%s%s", trust, asked, home, r.Code, r.Stdout, r.Stderr)
		}
	}
}

func TestPrimeTellsASessionInCodexThatNoHookRuns(t *testing.T) {
	const says = "Codex runs no hook"
	x, _ := checkCLI(t)
	asked := 0
	trust := "untrusted"
	x.CodexHooks = func(context.Context, string) (json.RawMessage, error) {
		asked++
		return codexSays("", trust), nil
	}
	prime := func(want bool, when string) {
		t.Helper()
		if r := x.run("prime"); r.Code != 0 || strings.Contains(r.Stdout, says) != want {
			t.Errorf("%s: exit %d, want the line: %t\n%s%s", when, r.Code, want, r.Stdout, r.Stderr)
		}
	}
	prime(false, "in a terminal")
	x.Env["CODEX_THREAD_ID"] = "s-1"
	x.Env["CODEX_SANDBOX"] = "seatbelt"
	prime(false, "in the sandbox")
	delete(x.Env, "CODEX_SANDBOX")
	if asked != 0 {
		t.Errorf("Codex was asked %d times for nothing", asked)
	}
	prime(true, "the first time")
	prime(false, "the same day")
	x.Now = x.Now.Add(25 * time.Hour)
	prime(true, "the next day")
	x.Now = x.Now.Add(25 * time.Hour)
	trust = "trusted"
	prime(false, "once they are trusted")
	if asked != 3 {
		t.Errorf("Codex was asked %d times, want 3", asked)
	}

	x.Now = x.Now.Add(25 * time.Hour)
	in, _ := json.Marshal(map[string]string{"session_id": "s-1", "cwd": x.Dir, "source": "startup"})
	x.Stdin = string(in)
	x.run("hook", "session-start", "--harness", "codex")
	trust = "untrusted"
	prime(false, "in a session whose hook ran")
	if _, err := os.Stat(filepath.Join(x.Env["BYCATCH_DATA_DIR"], codexSaid)); err != nil {
		t.Error(err)
	}
}
