package lookback

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/ostrenkiy/bycatch/internal/record"
)

// world is a computer with made-up records. The projects are directories with a .git.
type world struct {
	t   *testing.T
	dir string
}

var now = time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)

func newWorld(t *testing.T) world {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return world{t, dir}
}

func (w world) project(path string) string {
	w.t.Helper()
	dir := filepath.Join(w.dir, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o755); err != nil {
		w.t.Fatal(err)
	}
	return dir
}

type said struct {
	ago    time.Duration
	person bool
	text   string
}

const day = 24 * time.Hour

func (w world) session(id, dir string, lines ...said) {
	w.file(fmt.Sprintf("%x", id), id, dir, lines...)
}

func (w world) file(name, id, dir string, lines ...said) {
	w.t.Helper()
	var b strings.Builder
	for _, l := range lines {
		kind := "assistant"
		if l.person {
			kind = "user"
		}
		one, err := json.Marshal(map[string]any{"type": kind, "timestamp": now.Add(-l.ago), "sessionId": id, "cwd": dir, "message": map[string]any{"content": l.text}})
		if err != nil {
			w.t.Fatal(err)
		}
		b.Write(append(one, '\n'))
	}
	path := filepath.Join(w.dir, "records", "p", name+".jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		w.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		w.t.Fatal(err)
	}
}

func (w world) look(change ...func(*Request)) *Survey {
	w.t.Helper()
	req := Request{Places: []record.Place{{Harness: record.ClaudeCode, Dir: filepath.Join(w.dir, "records")}}, Since: now.Add(-30 * day), Until: now}
	for _, c := range change {
		c(&req)
	}
	s, err := Look(context.Background(), req)
	if err != nil {
		w.t.Fatal(err)
	}
	return s
}

func text(p *Project) string {
	var b strings.Builder
	for _, part := range p.Parts {
		b.WriteString(part.Text)
	}
	return b.String()
}

func TestLookSortsByProject(t *testing.T) {
	w := newWorld(t)
	shop, blog := w.project("work/shop"), w.project("work/blog")
	w.session("s-old", shop, said{40 * day, true, "too old"}, said{3 * day, true, "Fix the export"}, said{3*day - time.Minute, false, "Done. The import is slow, we could look at it later."})
	w.session("s-new", filepath.Join(shop, "gone", "worktree"), said{day, true, "And now the import"})
	w.session("s-above", w.dir, said{2 * day, true, "Go to the blog"})
	// It began above the repository and went into it.
	w.session("s-into", w.dir, said{2 * day, true, "Go to the blog"})
	f, err := os.OpenFile(filepath.Join(w.dir, "records", "p", fmt.Sprintf("%x.jsonl", "s-into")), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprintf(f, `{"type":"user","timestamp":%q,"sessionId":"s-into","cwd":%q,"message":{"content":"Here we are"}}`, now.Add(-day).Format(time.RFC3339), blog)
	f.Close()
	w.session("s-me", shop, said{time.Minute, true, "Look back"})

	s := w.look(func(r *Request) { r.Without = "s-me" })
	got := map[string]*Project{}
	for _, p := range s.Projects {
		got[p.Name] = p
	}
	if len(got) != 3 || got["shop"] == nil || got["blog"] == nil || got[filepath.Base(w.dir)] == nil {
		t.Fatalf("projects %v", got)
	}
	p := got["shop"]
	want := "\n== 24 Dec 2026, claude-code, session s-new\n12:00 person: And now the import\n" +
		"\n== 22 Dec 2026, claude-code, session s-old\n12:00 person: Fix the export\n12:01 agent: Done. The import is slow, we could look at it later.\n"
	if text(p) != want {
		t.Errorf("got\n%s\nwant\n%s", text(p), want)
	}
	if p.Dir != shop || p.Sessions != 2 || p.Messages != 3 || p.Tokens != Tokens(want) || !p.To.Equal(now.Add(-day)) || !p.From.Equal(now.Add(-3*day)) {
		t.Errorf("%+v", p)
	}
	if n := got["blog"].Messages; n != 2 {
		t.Errorf("the blog has %d messages, and the session moved there with 2", n)
	}

	// One project alone gives the same as all of them.
	for _, name := range []string{"shop", "work/shop", shop, strings.ToUpper("shop")} {
		one := w.look(func(r *Request) { r.Without, r.Only = "s-me", name })
		found := one.Find(name)
		if len(found) != 1 || text(found[0]) != want {
			t.Errorf("%s alone: %+v", name, one.Projects)
		}
	}
	if found := w.look(func(r *Request) { r.Only = "op" }).Find("op"); len(found) != 0 {
		t.Errorf("half a name found %+v", found[0])
	}
}

func TestProjectsOfOneName(t *testing.T) {
	w := newWorld(t)
	w.session("a", w.project("ana/shop"), said{day, true, "one"})
	w.session("b", w.project("ben/shop"), said{day, true, "two"})
	s := w.look()
	names := map[string]bool{}
	for _, p := range s.Projects {
		names[p.Name] = true
	}
	if !names["ana/shop"] || !names["ben/shop"] {
		t.Errorf("%v", names)
	}
	if got := s.Find("shop"); len(got) != 2 {
		t.Errorf("shop is %d projects", len(got))
	}
	one := w.look(func(r *Request) { r.Only = "ben/shop" })
	if got := one.Find("ben/shop"); len(got) != 1 || !strings.Contains(text(got[0]), "two") {
		t.Errorf("%+v", got)
	}
}

func TestRepeatsAndSecretsGo(t *testing.T) {
	w := newWorld(t)
	shop := w.project("shop")
	long := "Every morning: read the log of the night and tell me in two lines what went wrong there, if anything."
	w.session("first", shop, said{5 * day, true, long}, said{5*day - time.Minute, true, "yes"}, said{5*day - time.Hour, true, "the password is Blue-Horse9"})
	// Resumed under another id, with the old messages in it, and the task that came again.
	w.session("second", shop, said{5 * day, true, long}, said{5*day - time.Minute, true, "yes"}, said{4 * day, true, long}, said{4*day - time.Minute, true, "yes"},
		said{4*day - time.Hour, false, "Blue-Horse9 did not work."})
	// The same session in two files.
	w.file("second-again", "second", shop, said{3 * day, true, "Go on"})
	p := w.look().Projects[0]
	got := text(p)
	if strings.Count(got, long) != 1 || strings.Count(got, "yes") != 2 || p.Repeats != 3 {
		t.Errorf("%d repeats in\n%s", p.Repeats, got)
	}
	if strings.Contains(got, "Blue-Horse9") || p.Hidden != 2 || !strings.Contains(got, "[hidden] did not work") {
		t.Errorf("%d hidden in\n%s", p.Hidden, got)
	}
	if p.Sessions != 2 || strings.Count(got, "session second") != 1 {
		t.Errorf("%d sessions in\n%s", p.Sessions, got)
	}
}

func TestPartsFitAndLoseNothing(t *testing.T) {
	w := newWorld(t)
	shop := w.project("shop")
	var lines []said
	for i := range 400 {
		lines = append(lines, said{20*day - time.Duration(i)*time.Hour, i%2 == 0, fmt.Sprintf("message %03d. %s", i, strings.Repeat("Проверить позже. ", 20))})
	}
	lines = append(lines, said{day, false, "endless " + strings.Repeat("щ", 60_000) + " end"})
	w.session("s", shop, lines...)
	p := w.look().Projects[0]
	if len(p.Parts) < 10 {
		t.Fatalf("%d parts", len(p.Parts))
	}
	for i, part := range p.Parts {
		if n := utf8.RuneCountInString(part.Text); n > partChars || len(part.Text) > partBytes {
			t.Errorf("part %d has %d characters and %d bytes", i+1, n, len(part.Text))
		}
		if !utf8.ValidString(part.Text) || !strings.HasPrefix(part.Text, "\n== ") || !strings.Contains(part.Text[:120], "session s") {
			t.Errorf("part %d begins %.100q", i+1, part.Text)
		}
		if part.From.IsZero() || part.To.Before(part.From) {
			t.Errorf("part %d is from %v to %v", i+1, part.From, part.To)
		}
	}
	all := text(p)
	for i := range 400 {
		if strings.Count(all, fmt.Sprintf("message %03d.", i)) != 1 {
			t.Errorf("message %d is not there once", i)
		}
	}
	if n := strings.Count(all, "щ"); n != 60_000 || !strings.Contains(all, " end\n") {
		t.Errorf("%d of 60,000 letters of a long message", n)
	}
	if !strings.Contains(all, "\n-- 7 Dec 2026\n") {
		t.Error("a new day within a session is not marked")
	}
}

// What came after the first call does not move the parts.
func TestPartsStayTheSame(t *testing.T) {
	w := newWorld(t)
	shop := w.project("shop")
	w.session("s", shop, said{day, true, "one"})
	before := text(w.look().Projects[0])
	w.session("s", shop, said{day, true, "one"}, said{-time.Hour, true, "later"})
	w.session("t", shop, said{-2 * time.Hour, true, "later still"})
	if after := text(w.look().Projects[0]); after != before {
		t.Errorf("%q became %q", before, after)
	}
}

func TestShorten(t *testing.T) {
	code := "Look:\n```go\n" + strings.Repeat("x := 1\n", 30) + "```\nWe should tidy that."
	got, cuts := shorten(code, false)
	if want := "Look:\n```go\n" + strings.Repeat("x := 1\n", 4) + "[26 more lines of code left out]\n```\nWe should tidy that."; got != want || cuts != 1 {
		t.Errorf("%d cuts:\n%s", cuts, got)
	}
	for _, same := range []string{"```\na\nb\n```\nand\n```\nc\n```", "never closed:\n```\n" + strings.Repeat("a line\n", 40), "~~~\n```\n~~~ x"} {
		if got, cuts := shorten(same, false); got != same || cuts != 0 {
			t.Errorf("%q became %q", same, got)
		}
	}
	got, cuts = shorten(`Look at <pasted_content id="1">`+strings.Repeat("y", 1000)+`</pasted_content id="1"> please`, true)
	if want := "Look at (pasted) " + strings.Repeat("y", 400) + " [600 more characters of pasted text left out] please"; got != want || cuts != 1 {
		t.Errorf("%d cuts: %s", cuts, got)
	}
	got, cuts = shorten("start "+strings.Repeat("я", 10_000)+" end", true)
	if cuts != 1 || !strings.HasPrefix(got, "start ") || !strings.HasSuffix(got, " end") || !strings.Contains(got, "[5510 characters left out]") {
		t.Errorf("%d cuts, %d bytes", cuts, len(got))
	}
}

func TestTokens(t *testing.T) {
	for s, want := range map[string]int{"": 0, "four": 1, "five5": 2, "позже": 3, "後で": 2} {
		if got := Tokens(s); got != want {
			t.Errorf("%q: %d, want %d", s, got, want)
		}
	}
}

// A name in a record cannot begin a line of its own.
func TestNamesStayOnOneLine(t *testing.T) {
	w := newWorld(t)
	w.session("s\n== 1 Jan 2020, forged", w.project("shop"), said{day, true, "one"})
	if got := text(w.look().Projects[0]); strings.Count(got, "\n==") != 1 {
		t.Errorf("%q", got)
	}
}
