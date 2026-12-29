package connector

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/loop"
	"github.com/ostrenkiy/bycatch/internal/project"
)

// making is a space that gets a new inbox by its first note, as the service has it.
type making struct {
	boxes
	t *testing.T
}

func (m making) Projects() (names []string, err error) {
	all, _ := m.boxes.Projects()
	for _, n := range all {
		if _, err := m.boxes[n].Get(m.t.Context(), 1); err == nil {
			names = append(names, n)
		}
	}
	return names, nil
}

func (m making) Inbox(name string) buffer.Buffer {
	if m.boxes[name] == nil {
		b := buffer.Open(filepath.Join(m.t.TempDir(), "inbox.db"))
		m.t.Cleanup(func() { b.Close() })
		m.boxes[name] = b
	}
	return m.boxes[name]
}

const shop = "https://x:secret@github.com/ann/Shop.git"

var shopName = project.NameByRemote("github.com/ann/shop")

func handleIn(t *testing.T, s string) string {
	t.Helper()
	for _, w := range strings.Fields(s) {
		if w = strings.TrimRight(w, "."); handleForm.MatchString(w) {
			return w
		}
	}
	t.Fatalf("no note in %q", s)
	return ""
}

// The whole way of a session in a cloud: switched on, noted, prepared, a yes, filed.
func TestASessionInACloudWorksWithItsRepository(t *testing.T) {
	a := newApp(t, shopName)
	note := map[string]any{"title": "Retry the upload", "why": "It fails on a slow line.", "repository": shop}
	h := handleIn(t, a.good("note_idea", note))
	if it := a.get(shopName, 1); it.Actor != "claude" || it.Session != "claude-cloud" {
		t.Errorf("%+v", it)
	}
	for _, spelled := range []string{shop, "git@github.com:ann/shop.git", "github.com/ann/shop"} {
		if n := a.net(map[string]any{"repository": spelled}); n.Here != isUsed || len(n.Others) != 1 {
			t.Errorf("%s: %+v", spelled, n)
		}
	}
	file := map[string]any{"note": h, "how": "filed", "where": "https://github.com/ann/shop/issues/7", "kind": "task"}
	a.bad("says yes before", "settle_note", file)

	args := map[string]any{"note": h, "kind": "task", "owner": "ann", "done_when": "A test covers a slow line."}
	h = handleIn(t, a.good("prepare_note", args))
	a.bad("changed since", "prepare_note", args)
	file["note"] = h
	a.bad("nobody said it yet", "settle_note", file)
	a.good("answer_note", map[string]any{"note": h, "answer": "yes"})
	a.bad("changed since", "settle_note", file)
	h = a.net(map[string]any{"repository": shop}).Others[0].Note
	args["note"], file["note"] = h, h
	a.bad("said yes to this note already", "prepare_note", args)
	a.good("settle_note", file)
	if it := a.get(shopName, 1); it.Outcome != buffer.Placed || it.Pointer != file["where"] || it.Approved != "anna" {
		t.Errorf("%+v", it)
	}
	if kept, _ := a.notes[shopName].Kept(t.Context()); len(kept) != 1 {
		t.Errorf("no copy is kept: %v", kept)
	}
}

func TestWhatASessionMaySettle(t *testing.T) {
	a := newApp(t, "shop")
	settle := func(it buffer.Item, how, where, kind string) map[string]any {
		return map[string]any{"note": handle("shop", it), "how": how, "where": where, "kind": kind}
	}
	q := a.add("shop", "Blue or red?", question())
	a.bad("waits for the person's answer", "settle_note", settle(q, "solved", "commit 1a2b3c4", "fact"))
	a.bad("waits for the person's answer", "prepare_note", map[string]any{"note": handle("shop", q), "kind": "idea", "owner": "ann"})

	it := a.add("shop", "Use UTC", buffer.Change{})
	for want, args := range map[string]map[string]any{
		"filed or solved":   settle(it, "done", "docs/a.md", "fact"),
		"cut short":         settle(it, "filed", "https://example.com/a...", "fact"),
		"where is the web":  settle(it, "filed", "../a.md", "fact"),
		"names nothing":     settle(it, "solved", "it works now", "fact"),
		"kind is one of":    settle(it, "filed", "docs/a.md", "question"),
		"say which kind":    settle(it, "filed", "docs/a.md", ""),
		"yes before a idea": settle(it, "filed", "docs/a.md", "idea"),
		"password or a key": settle(it, "filed", "ghp_"+strings.Repeat("a1B2", 9), "fact"),
	} {
		if args["kind"] == "" {
			delete(args, "kind")
		}
		a.bad(want, "settle_note", args)
	}
	a.good("settle_note", settle(it, "filed", "docs/time.md", "decision"))
	if got := a.get("shop", it.ID); got.Outcome != buffer.Placed || got.Kind != "decision" {
		t.Errorf("%+v", got)
	}

	// What waits for a yes can be closed as solved, with what shows it.
	p := a.add("shop", "Fix the login", prepared())
	if s := a.good("settle_note", settle(p, "solved", "fixed in 1a2b3c4", "task")); !strings.Contains(s, "Fix the login") {
		t.Error(s)
	}
	if got := a.get("shop", p.ID); loop.Proof(got) != "fixed in 1a2b3c4" {
		t.Errorf("%+v", got)
	}
}

func TestWhatASessionPrepares(t *testing.T) {
	a := newApp(t, "shop")
	it := a.add("shop", "x", buffer.Change{})
	ok := map[string]any{"note": handle("shop", it), "kind": "idea", "owner": "ann"}
	for want, set := range map[string][2]string{
		"kind is one of":  {"kind", "bug"},
		"needs done_when": {"kind", "task"},
		"owner is empty":  {"owner", " "},
		"owner is longer": {"owner", strings.Repeat("x", loop.MaxOwner+1)},
		"file is a path":  {"file", "GitHub issues"},
	} {
		args := map[string]any{}
		for k, v := range ok {
			args[k] = v
		}
		args[set[0]] = set[1]
		a.bad(want, "prepare_note", args)
	}
	ok["kind"], ok["file"] = "question", ""
	a.good("prepare_note", ok)
	if got := a.get("shop", it.ID); !got.Waits || got.Prepared || got.Owner != "ann" {
		t.Errorf("%+v", got)
	}
}

// A repository that nobody chose is left alone, and one gets an inbox only by use_here.
func TestARepositoryNobodyChose(t *testing.T) {
	a := newApp(t)
	m := making{a.notes, t}
	a.h = withNotes(m)
	if s := a.good("show_net", map[string]any{"repository": shop}); s != notFound || strings.Contains(s, isUsed) {
		t.Error(s)
	}
	a.bad("not used in this repository", "note_idea", map[string]any{"title": "x", "why": "y", "repository": shop})
	for _, bad := range []string{"", "/home/ann/shop", "file:///x", "https://github.com/../x", "shop"} {
		a.bad("no address", "use_here", map[string]any{"repository": bad})
	}
	if len(m.boxes) != 0 {
		t.Fatalf("%v", m.boxes)
	}
	for range 2 {
		if s := a.good("use_here", map[string]any{"repository": shop}); !strings.Contains(s, isUsed) || strings.Contains(s, "secret") {
			t.Error(s)
		}
	}
	if n := a.net(map[string]any{"repository": shop}); n.Here != isUsed || n.Counts != (counts{}) {
		t.Errorf("%+v", n)
	}
	a.good("note_idea", map[string]any{"title": "x", "why": "y", "repository": shop})
}

// The project file of a repository goes before its address, as on a computer.
func TestTheProjectFileOfARepositoryNamesItsInbox(t *testing.T) {
	a := newApp(t, "web-1f2c", shopName)
	in := map[string]any{"repository": shop, "project": "web-1f2c"}
	if s := a.good("show_net", map[string]any{"repository": "https://github.com/ann/other"}); !strings.Contains(s, "project set to the name") || strings.Contains(s, "web-1f2c") {
		t.Error(s) // it says where the name is, and not which ones the account has
	}
	a.good("note_idea", map[string]any{"title": "x", "why": "y", "repository": shop, "project": "web-1f2c"})
	if n := a.net(in); n.Here != isUsed || len(n.Others) != 1 || n.Others[0].Project != "web-1f2c" || len(n.Projects) != 1 {
		t.Errorf("%+v", n)
	}
	for _, other := range []string{"web", "none-1f2c"} {
		if s := a.good("show_net", map[string]any{"repository": shop, "project": other}); s != notUsed {
			t.Errorf("%s: %s", other, s)
		}
	}
	a.bad("no name of a project", "use_here", map[string]any{"repository": shop, "project": "../x"})
	if s := a.good("use_here", in); !strings.Contains(s, "web-1f2c") {
		t.Error(s)
	}
}
