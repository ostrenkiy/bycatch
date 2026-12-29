package cli

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/project"
	"github.com/ostrenkiy/bycatch/internal/rules"
)

const offerLine = "grooming: "

// offers starts a session and returns the line that offers a grooming, or "".
func offers(t *testing.T, x *testCLI, session string) string {
	t.Helper()
	x.Stdin = fmt.Sprintf(`{"session_id":%q,"hook_event_name":"SessionStart","cwd":%q}`, session, x.Dir)
	defer func() { x.Stdin = "" }()
	out := sortOK(t, x, "hook", "session-start", "--harness", "claude-code")
	for _, l := range strings.Split(out, "\n") {
		if strings.HasPrefix(l, offerLine) {
			return l
		}
	}
	return ""
}

func offerSetting(t *testing.T, x *testCLI, n int) {
	t.Helper()
	b, err := os.ReadFile(rules.Path(x.Dir))
	if err != nil {
		t.Fatal(err)
	}
	writeIn(t, x, ".bycatch.rules.toml", strings.Replace(string(b), "offer_after = 20", fmt.Sprintf("offer_after = %d", n), 1))
}

// Issue 43, step 2: the brief offers a grooming when enough went home, whatever the home, and a
// person can put it off. It comes once and then rests for a month.
func TestBriefOffersAGrooming(t *testing.T) {
	x := onLoopWith(t)
	offerSetting(t, x, 2)
	send := func(title string) {
		t.Helper()
		sortOK(t, x, "add", title, "--why", "x", "--kind", "idea")
		ref := "B-" + fmt.Sprint(len(x.home("markdown").Sent())+len(x.home("tracker").Sent())+1)
		sortOK(t, x, "sort", ref, "--send", "--owner", "ana")
	}
	send("One")
	if l := offers(t, x, "s-10"); l != "" {
		t.Errorf("after one item: %s", l)
	}
	send("Two")
	l := offers(t, x, "s-11")
	for _, want := range []string{"2 items went home from this computer", "not as a question", "groom says how", "groom --later puts it off"} {
		if !strings.Contains(l, want) {
			t.Errorf("the offer does not say %q: %q", want, l)
		}
	}
	if l := offers(t, x, "s-12"); l != "" {
		t.Errorf("twice on one day: %s", l)
	}
	if out := sortOK(t, x, "prime"); strings.Contains(out, offerLine+"2") {
		t.Errorf("prime offers it again:\n%s", out)
	}
	x.Now = x.Now.Add(29 * 24 * time.Hour)
	if l := offers(t, x, "s-13"); l != "" {
		t.Errorf("the person said nothing, and is asked again: %s", l)
	}
	x.Now = x.Now.Add(24 * time.Hour)
	if l := offers(t, x, "s-13"); l != "" {
		t.Errorf("nothing came in since, and it is offered again: %s", l)
	}
	send("Three")
	send("Four")
	if l := offers(t, x, "s-13"); !strings.Contains(l, "2 items went home from this computer since") {
		t.Errorf("after a month with two more: %q", l)
	}

	if out := sortOK(t, x, "groom", "--later"); !strings.Contains(out, "again after 2 new items") {
		t.Errorf("--later prints %q", out)
	}
	x.Now = x.Now.Add(24 * time.Hour)
	if l := offers(t, x, "s-14"); l != "" {
		t.Errorf("after it was put off: %s", l)
	}
	sortFails(t, x, api.ExitUsage, "goes alone", "groom", "--later", "--list")
}

// A project that comes with a long list is offered one at once, and a grooming that adds up
// ends the offer.
func TestBriefOffersTheFirstGrooming(t *testing.T) {
	x := onLoopWith(t, rules.Choice{Kind: "task", Home: "markdown", Value: "docs/tasks.md"})
	x.Real = true
	offerSetting(t, x, 2)
	writeIn(t, x, "docs/tasks.md", "- **2026-09-02 · A**\n- **2026-09-03 · B**\n")
	if l := offers(t, x, "s-10"); !strings.Contains(l, "2 stand at one place") || !strings.Contains(l, "docs/tasks.md") {
		t.Errorf("the offer: %q", l)
	}
	x.Now = x.Now.Add(31 * 24 * time.Hour)
	if l := offers(t, x, "s-10b"); l != "" {
		t.Errorf("the same list, offered a second time: %s", l)
	}
	writeIn(t, x, "g.jsonl", `{"place":"docs/tasks.md:1","title":"A","result":"stays"}`+"\n"+`{"place":"docs/tasks.md:2","title":"B","result":"stays"}`+"\n")
	sortOK(t, x, "groom", "--count", "g.jsonl", "--applied")
	x.Now = x.Now.Add(48 * time.Hour)
	if l := offers(t, x, "s-11"); l != "" {
		t.Errorf("after a grooming: %s", l)
	}
}

// A rules file from before says nothing of it, and nothing changes there.
func TestNoOfferWithoutTheSetting(t *testing.T) {
	x := onLoopWith(t, rules.Choice{Kind: "task", Home: "markdown", Value: "docs/tasks.md"})
	x.Real = true
	b, err := os.ReadFile(rules.Path(x.Dir))
	if err != nil {
		t.Fatal(err)
	}
	text, rest, _ := strings.Cut(string(b), "[groom]\n")
	_, rest, _ = strings.Cut(rest, "every = \"off\"\n")
	writeIn(t, x, ".bycatch.rules.toml", text+rest)
	writeIn(t, x, "docs/tasks.md", strings.Repeat("- **2026-09-02 · A**\n", 40))
	if l := offers(t, x, "s-10"); l != "" {
		t.Errorf("offered: %s", l)
	}
	if out := sortOK(t, x, "prime"); strings.Contains(out, offerLine+"4") {
		t.Errorf("prime offers it:\n%s", out)
	}
}

// Issue 228: tasks in a tool that only the agent reads are counted by the agent, once,
// and "not now" ends it. Other kinds in such a tool are no reason to ask.
func TestBriefAsksTheAgentToLook(t *testing.T) {
	x := onLoopWith(t, rules.Choice{Kind: "task", Home: "agent", Value: "Linear, team Web"})
	l := offers(t, x, "s-10")
	for _, want := range []string{"what is in Linear, team Web", "only count", "With 20 or more", "groom --later"} {
		if !strings.Contains(l, want) {
			t.Errorf("the brief does not say %q: %q", want, l)
		}
	}
	if l := offers(t, x, "s-11"); l != "" {
		t.Errorf("twice on one day: %s", l)
	}
	x.Now = x.Now.Add(24 * time.Hour)
	if l := offers(t, x, "s-12"); l != "" {
		t.Errorf("on the next day again: %s", l)
	}

	x = onLoopWith(t, rules.Choice{Kind: "task", Home: "agent", Value: "Linear, team Web"})
	offers(t, x, testSession)
	const again = "say it again in one line before the notes"
	if out := sortOK(t, x, "prime", "--mine", "--told"); !strings.Contains(out, again) {
		t.Errorf("the look back lets the offer get lost:\n%s", out)
	}
	x.Env[project.EnvSession] = "s-other"
	if out := sortOK(t, x, "prime", "--mine", "--told"); strings.Contains(out, again) {
		t.Errorf("a session that did not offer it says it again:\n%s", out)
	}
	x.Env[project.EnvSession] = testSession
	sortOK(t, x, "groom", "--later")
	if out := sortOK(t, x, "prime", "--mine", "--told"); strings.Contains(out, again) {
		t.Errorf("the look back wants an offer that was put off:\n%s", out)
	}
	x.Now = x.Now.Add(24 * time.Hour)
	if l := offers(t, x, "s-12"); l != "" {
		t.Errorf("after it was put off: %s", l)
	}
	x = onLoopWith(t, rules.Choice{Kind: "task", Home: "agent", Value: "Linear, team Web"})
	x.Env[envCloud] = "true"
	if l := offers(t, x, "s-10"); l != "" {
		t.Errorf("in the cloud, where every session would look again: %s", l)
	}
	x = onLoopWith(t, rules.Choice{Kind: "decision", Home: "agent", Value: "Notion, page Decisions"})
	if l := offers(t, x, "s-10"); l != "" {
		t.Errorf("for decisions: %s", l)
	}
}
