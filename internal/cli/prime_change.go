package cli

import (
	"fmt"
	"strings"
	"time"

	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/loop"
	"github.com/ostrenkiy/bycatch/internal/project"
	"github.com/ostrenkiy/bycatch/internal/rules"
)

// One comment on a pull or merge request says what was noticed during the change and not done
// (issue 135). The person's agent writes it, with whatever it opened the request with, so this holds
// for any place of the code.

// behindMark begins the comment. It shows nowhere, and the next session finds the comment by it.
func behindMark() string { return "<!-- " + brand.Name + ": left behind -->" }

// behindHead is what its readers see above the list.
const behindHead = "**Noticed on the way, not done in this change**"

// primeChange is `prime --change`.
func primeChange(c *Context) error {
	l, err := c.Loop()
	if err != nil {
		return err
	}
	if l == nil {
		return loopOff(c)
	}
	if !l.Rules.TellsReaders() {
		if c.JSON {
			return c.PrintJSON(loop.LeftBehind{Items: []loop.LeftItem{}})
		}
		c.Printf("this project does not say on its changes what they left behind, so write nothing there; %s in the repository switches it on, with left_behind under [links], and no file of a person's own does\n", brand.RulesFile())
		return nil
	}
	left, err := l.LeftBehind(c.Context(), changeBranch(l), codeAddresses(l))
	if err != nil {
		return err
	}
	if c.JSON {
		return c.PrintJSON(struct {
			loop.LeftBehind
			Mark string `json:"mark"`
		}{left, behindMark()})
	}
	c.Printf("%s", changeText(l.Rules, left))
	return nil
}

// changeBranch is the branch of the change that is worked on, empty on none and on the one that changes go into.
func changeBranch(l *loop.Loop) string {
	at, ok := project.CheckoutOf(l.Rules.Root)
	branch := strings.TrimPrefix(at.Branch, "refs/heads/")
	if !ok || project.IsMain(l.Rules.Root, branch) {
		return ""
	}
	return branch
}

// codeAddresses are the places of the repository's code, without what an address can hold of a password.
func codeAddresses(l *loop.Loop) []string {
	var out []string
	for _, r := range project.GitRemotes(l.Rules.Root) {
		if at := project.CleanAddress(r); at != "" {
			out = append(out, at)
		}
	}
	return out
}

func changeText(r *rules.Rules, left loop.LeftBehind) string {
	hidden := ""
	if left.Hidden > 0 {
		hidden = fmt.Sprintf("%s went where the readers of the change may not look. Do not mention that there.\n", plural(left.Hidden, "note", "notes"))
	}
	switch {
	case left.Branch == "":
		return "no branch with a change is checked out here, so there is nothing to write\n"
	case len(left.Items) == 0 && r.Origin == rules.OriginOff:
		return "notes do not keep their branch in this project (origin = \"off\"), so nothing is known: write no comment\n"
	case len(left.Items) == 0:
		return "nothing to tell the readers of " + quote(flat(left.Branch)) + ": write no comment, and leave one that is there as it is\n" + hidden
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Noticed on %s and gone home, for the readers of its pull or merge request:\n", quote(flat(left.Branch)))
	for _, it := range left.Items {
		b.WriteString("  " + facts(readPlain(it.Address), loopKindName(it.Kind), "noticed "+it.Noticed.Format(time.DateOnly)) + "\n")
	}
	b.WriteString(hidden)
	fmt.Fprintf(&b, `Tell them in one comment on that request, with the tool you use for it. No request yet? Then after you open it.
1. Open each entry. Leave out what is closed, what this change does itself, a file that is not committed, and
   what belongs to an earlier request of the same branch. Nothing left: write no comment.
2. Look through all comments of the request for one that begins with %[1]s
   Change that one, and only if something in it is new or over. Never write a second. Lines about other entries stay:
   a colleague's inbox has them.
3. The comment is this and no more, a line for each entry, with the title that the entry has now:
%[1]s
%[2]s
- [TITLE](ADDRESS)
   A file stands as `+"`PATH`"+` behind its title. No other notes, no numbers such as B-4, nothing from the inbox.
4. Say in your reply in a few words that you did, with the address of the comment.
`, behindMark(), behindHead)
	return b.String()
}

// sortChangeText reminds a session, after an item went home, that the readers of its change are to hear of it.
func sortChangeText(c *Context, l *loop.Loop, res loop.Result) string {
	if c.Bool("undo") || res.Already || changeBranch(l) == "" || res.Item.Origin.Branch != changeBranch(l) ||
		!l.ForReaders(res.Item, codeAddresses(l)) {
		return ""
	}
	return "  when all is sorted and the pull or merge request is open, its readers hear of this: " + brand.Cmd("prime", "--change") + "\n"
}
