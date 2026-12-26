package record

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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
	// Sessions that went from one folder into another: the record of the first or the second is in use,
	// both were written to just now, or neither.
	now := time.Now()
	two := func(id string, first, second time.Duration) (a, b string) {
		a = write(t, home, ".claude/projects/-home-ana-app/"+id+".jsonl", "")
		b = write(t, home, ".claude/projects/-home-ana-app-worktree/"+id+".jsonl", "")
		for file, ago := range map[string]time.Duration{a: first, b: second} {
			if err := os.Chtimes(file, now.Add(-ago), now.Add(-ago)); err != nil {
				t.Fatal(err)
			}
		}
		return a, b
	}
	const back, gone, both, neither = "0199a213-0000-0000-0000-0000000000aa", "0199a213-0000-0000-0000-0000000000bb", "0199a213-0000-0000-0000-0000000000cc", "0199a213-0000-0000-0000-0000000000dd"
	first, _ := two(back, time.Second, 48*time.Hour)
	_, second := two(gone, 48*time.Hour, time.Second)
	two(both, time.Minute, time.Second)
	two(neither, 50*time.Hour, 48*time.Hour)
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
		{"two, the first in use", env(), back, first},
		{"two, the second in use", env(), gone, second},
		{"two, both written to just now", env(), both, ""},
		{"two, both old", env(), neither, ""},
		{"another session", env(), "0199a213-0000", ""},
		{"a pattern", env(), "*************", ""},
		{"a way out", env(), "../../../../x", ""},
		{"no home", project.EnvFrom(nil), id, ""},
	} {
		if got := Find(c.env, c.id, now); got != c.want {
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
	if asked := LastAsked(file); asked != "Keep what somebody typed" {
		t.Errorf("%.200q", asked)
	}
	if asked := LastAsked(file + ".gone"); asked != "" {
		t.Errorf("of no record: %q", asked)
	}
}

// The records are made up. In a long session, resumed and summarized, words of another subject stand
// near the end, and they must not go along with a note.
func TestAroundALongSession(t *testing.T) {
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	ago := func(minutes int) string {
		return `"timestamp":"` + now.Add(-time.Duration(minutes)*time.Minute).Format(time.RFC3339) + `"`
	}
	line := func(minutes int, format string, args ...any) string {
		return "{" + ago(minutes) + "," + fmt.Sprintf(format, args...) + "}\n"
	}
	user := func(minutes int, text string) string {
		return line(minutes, `"type":"user","message":{"role":"user","content":%q}`, text)
	}
	agent := func(minutes int, text string) string {
		return line(minutes, `"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":%q}]}`, text)
	}
	result := func(minutes int) string {
		return line(minutes, `"type":"user","message":{"role":"user","content":[{"type":"tool_result","content":"output"}]}`)
	}
	reply := func(minutes int) string {
		return line(minutes, `"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","name":"mcp__chat__post_message","input":{"text":"The export is done and all the tests have passed."}}]}`)
	}
	summary := func(minutes int) string {
		return line(minutes, `"type":"system","subtype":"compact_boundary","content":"Conversation compacted"`) +
			line(minutes, `"type":"user","isCompactSummary":true,"message":{"role":"user","content":"This session is being continued from a previous conversation"}`)
	}
	codex := func(minutes int, role, text string) string {
		return line(minutes, `"type":"response_item","payload":{"type":"message","role":%q,"content":[{"type":"text","text":%q}]}`, role, text)
	}
	const ask, tell = "Look at the login page please", "The login page has no title."
	old := user(300, "Clean up the old invoices please") + agent(290, "The invoices are sorted by year.")

	for _, c := range []struct{ name, record, asked, said string }{
		{"the turn of now", old + user(3, ask) + result(2) + agent(1, tell), ask, tell},
		{"nothing is said yet", old + user(1, ask), ask, ""},
		{"a short yes is what they said last", old + user(1, "yes"), "yes", ""},
		{"a request of hours ago that is still worked on", user(200, ask) + agent(190, "I begin with the invoices.") + result(1), ask, ""},
		{"a summary, and nothing said since", old + summary(2) + result(1), "", ""},
		{"a summary in the middle of the work", old + user(5, ask) + summary(3) + agent(1, tell), "", tell},
		{"a summary, and a new request", old + summary(5) + user(2, ask) + agent(1, tell), ask, tell},
		{"resumed after hours, the message is not there yet", old, "", ""},
		{"replies that go through a tool", old + user(280, "<wake>a message from a chat</wake>") + reply(270) + result(1), "", ""},
		{"a message that a program wrapped", old + user(2, "<wake>a message from a chat</wake>") + agent(1, tell), "", tell},
		{"the end of a task in the background", old + user(2, "<task-notification>done</task-notification>") + result(1), "", ""},
		{"a picture without a word", old + line(1, `"type":"user","message":{"role":"user","content":[{"type":"image"}]}`), "", ""},
		{"only a paste", old + user(1, "<pasted_content id='1'>an error</pasted_content>"), "", ""},
		{"stopped by the person", old + user(1, "[Request interrupted by user]"), "", ""},
		{"a reminder is no new request", user(3, ask) + agent(2, tell) + user(1, "<system-reminder>x</system-reminder>") + user(1, "Stop hook feedback: sort"), ask, tell},
		{"typed while the agent works", old + user(5, "Look at the invoices please") + agent(4, "I look at the invoices.") +
			line(1, `"type":"attachment","attachment":{"type":"queued_command","commandMode":"prompt","prompt":%q}`, ask), ask, ""},
		{"without a time", `{"type":"user","message":{"role":"user","content":"Look at this please"}}` + "\n", "", ""},
		{"a clock that is far ahead", user(-600, ask) + agent(-590, tell), "", ""},
		{"Codex", codex(300, "user", "Clean up the old invoices please") + codex(3, "user", ask) + codex(3, "user", "<environment_context>x</environment_context>") + codex(1, "assistant", tell), ask, tell},
		{"Codex, a summary", codex(300, "user", "Clean up the old invoices please") + codex(290, "assistant", "They are sorted.") + line(2, `"type":"compacted","payload":{"message":""}`), "", ""},
		{"Codex, its other word for it", codex(4, "user", ask) + line(2, `"type":"event_msg","payload":{"type":"context_compacted"}`) + codex(1, "assistant", tell), "", tell},
	} {
		t.Run(c.name, func(t *testing.T) {
			if asked, said := Around(write(t, t.TempDir(), "s.jsonl", c.record), now); asked != c.asked || said != c.said {
				t.Errorf("asked %q, said %q\nwant  %q, said %q", asked, said, c.asked, c.said)
			}
		})
	}
	if asked, said := Around("", now); asked != "" || said != "" {
		t.Errorf("of no record: %q, %q", asked, said)
	}
}
