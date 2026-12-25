package cli

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
)

// Seen in a real session on 2026-12-24: told to check that directories can be read, the
// agent went looking for path options. In Codex's sandbox the one thing that helps is to
// ask for the command to run outside it.
func TestAnErrorInCodexsSandboxSaysHowToGetOut(t *testing.T) {
	broken := func(err error) func(string, json.RawMessage) (any, error) {
		return func(string, json.RawMessage) (any, error) { return nil, err }
	}
	internal := api.Errorf(api.CodeInternal, "cannot open the store: access is denied").Hint("check that the directory can be read")
	for _, variable := range []string{"CODEX_SANDBOX", "CODEX_SANDBOX_NETWORK_DISABLED"} {
		x := newTestCLI(t)
		x.Env[variable] = "1"
		x.Fake.Answer = broken(internal)
		r := x.run("ready")
		if r.Code != api.ExitFailure || strings.Count(r.Stderr, "try: ") != 1 ||
			!strings.Contains(r.Stderr, "ask for approval to run `bycatch ready ...` outside the sandbox") || !strings.Contains(r.Stderr, "access is denied") {
			t.Errorf("%s: exit %d, stderr:\n%s", variable, r.Code, r.Stderr)
		}
	}

	// Outside the sandbox, and for an error that has nothing to do with it, the hints stay.
	x := newTestCLI(t)
	x.Fake.Answer = broken(internal)
	if r := x.run("ready"); !strings.Contains(r.Stderr, "check that the directory can be read") || strings.Contains(r.Stderr, "sandbox") {
		t.Errorf("without a sandbox:\n%s", r.Stderr)
	}
	x = newTestCLI(t)
	x.Env["CODEX_SANDBOX"] = "seatbelt"
	x.Fake.Answer = broken(api.Errorf(api.CodeNotFound, "no such task"))
	if r := x.run("show", "T-9"); strings.Contains(r.Stderr, "sandbox") {
		t.Errorf("a wrong id is put down to the sandbox:\n%s", r.Stderr)
	}
	if len(internal.Hints) != 1 {
		t.Error("the error that was raised has been changed")
	}
}
