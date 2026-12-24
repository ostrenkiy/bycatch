package github

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/ostrenkiy/tq/internal/home"
)

// pages answers the questions for one page after the other, as gh prints them.
type pages struct {
	answers []string
	asked   []string
}

func (p *pages) Has(string) bool { return true }

func (p *pages) Run(_ context.Context, c home.Call) (home.Ran, error) {
	p.asked = append(p.asked, strings.Join(c.Args, " "))
	if len(p.asked) > len(p.answers) {
		return home.Ran{Stderr: "HTTP 500", Exit: 1}, nil
	}
	return home.Ran{Stdout: p.answers[len(p.asked)-1]}, nil
}

func TestTellReadsEveryPage(t *testing.T) {
	bill := `{"title":"Pay the bill","url":"https://github.com/example/repo/issues/1","body":"Due.\r\n\r\n**Done when**\r\n\r\npaid\r\n\r\nOwner: ana · sorted 2026-12-24 · kind: task\r\n","created":"2026-12-01T08:00:00Z","updated":"2026-12-02T08:00:00Z","type":"Task","status":"started"}`
	p := &pages{answers: []string{`{"n":100,"items":[` + bill + `]}`, `{"n":3,"items":[{"title":"No text","url":"https://github.com/example/repo/issues/2","body":null,"created":"2026-12-01T08:00:00Z","updated":"2026-12-02T08:00:00Z","type":null,"status":null}]}`}}
	got, notes, err := (&Home{Run: p}).Tell(t.Context())
	if err != nil || len(got) != 2 || len(p.asked) != 2 || len(notes) != 1 {
		t.Fatalf("%d items, %d questions, notes %q, %v", len(got), len(p.asked), notes, err)
	}
	if g := got[0]; !g.Active || g.Kind != "task" || g.Type != "Task" || g.Text != "Due.\n\n**Done when**\n\npaid" || g.Updated.Day() != 2 {
		t.Errorf("%+v", g)
	}
	if g := got[1]; g.Active || g.Text != "" || g.Kind != "" {
		t.Errorf("%+v", g)
	}
	for _, q := range p.asked {
		if strings.Contains(q, "graphql") || strings.Contains(q, "--method") || !strings.HasPrefix(q, "api repos/{owner}/{repo}/issues?") {
			t.Errorf("asks %q", q)
		}
	}
}

// A list that was cut off says so, and a page that fails gives no half list.
func TestTellSaysWhereItStopped(t *testing.T) {
	var many []string
	for i := range tellMost + 1 {
		many = append(many, fmt.Sprintf(`{"n":100,"items":[{"title":"%d","url":"u%d","created":"2026-12-01T08:00:00Z","updated":"2026-12-01T08:00:00Z"}]}`, i, i))
	}
	p := &pages{answers: many}
	got, notes, err := (&Home{Run: p}).Tell(t.Context())
	if err != nil || len(got) != tellMost || !strings.Contains(strings.Join(notes, "\n"), "only the newest 1000") {
		t.Errorf("%d items, notes %q, %v", len(got), notes, err)
	}
	if got, _, err := (&Home{Run: &pages{answers: many[:1]}}).Tell(t.Context()); err == nil || got != nil {
		t.Errorf("the second page fails: %d items, %v", len(got), err)
	}
}
