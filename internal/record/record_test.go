package record

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/project"
)

func write(t *testing.T, root, name, text string) string {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestFind(t *testing.T) {
	home := t.TempDir()
	const id, codex = "0199a213-81c0-7800-8aa1-bbab2a035a53", "0199b7c4-0000-7800-8aa1-bbab2a035a53"
	inClaude := write(t, home, ".claude/projects/-home-ana-app/"+id+".jsonl", "")
	inCodex := write(t, home, ".codex/sessions/2026/12/25/rollout-2026-12-25T10-00-00-"+codex+".jsonl", "")
	elsewhere := write(t, home, "odd [dir]/projects/p/"+id+".jsonl", "")
	env := func(more ...string) project.Env {
		return project.EnvFrom(append([]string{"HOME=" + home, "USERPROFILE=" + home}, more...))
	}
	for _, c := range []struct {
		name string
		env  project.Env
		id   string
		want string
	}{
		{"Claude Code", env(), id, inClaude},
		{"Codex", env(), codex, inCodex},
		{"a directory of one's own", env("CLAUDE_CONFIG_DIR=" + filepath.Join(home, "odd [dir]")), id, elsewhere},
		{"another session", env(), "0199a213-0000", ""},
		{"a pattern", env(), "*************", ""},
		{"a way out", env(), "../../../../x", ""},
		{"no home", project.EnvFrom(nil), id, ""},
	} {
		if got := Find(c.env, c.id); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// What counts as said by whom is tried where the lines are used (package origin).
func TestTheEndOfALargeRecord(t *testing.T) {
	user := func(content string) string {
		return `{"type":"user","message":{"role":"user","content":` + content + "}}\n"
	}
	file := write(t, t.TempDir(), "s.jsonl", user(`"An older request that is long enough"`)+
		user(`[{"type":"tool_result","content":"`+strings.Repeat("x", maxRecord)+`"}]`)+
		user(`"Keep what somebody typed"`))
	if asked, said := LastWords(file); asked != "Keep what somebody typed" || said != "" {
		t.Errorf("%.200q, %.200q", asked, said)
	}
	if asked, said := LastWords(file + ".gone"); asked != "" || said != "" {
		t.Errorf("of no record: %q, %q", asked, said)
	}
}
