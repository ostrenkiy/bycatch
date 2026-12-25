package cli

import (
	"fmt"
	"strings"
	"time"

	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/loop"
	"github.com/ostrenkiy/bycatch/internal/project"
)

// People settle their notes in the chat and in their own words, and mostly open no list for it
// (ostrenkiy, 2026-12-25). So every text that makes an agent put notes to a person says the same
// about how, and it is written here once.

// askPersonMost is how many notes an agent puts to a person at a time.
const askPersonMost = 3

// askPerson is how an agent puts notes to a person. yes and answer say which commands pass the
// person's word on: for what was prepared, and for a question.
func askPerson(yes, answer bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, `How to put notes to a person, in the chat, as a colleague would:
  **◈ 2 wait for you**
  1. **Offer a dark theme?** Two users asked this week. I'd keep it, it is a day's work. (%[1]s)
  2. **Two buttons say the same.** I'd drop it: the form goes away next week. (%[2]s)
  "Yes" does both as I suggest, or tell me what you want instead.
- At most %[3]d, what matters most first. Say how many more there are and offer to go on.
- For each at most two short sentences in plain words: why it matters, and what you would do. No kinds, owners or commands.
- After the work itself, at the end of your reply. Not in the middle of a task, and not again in a session where they passed over it.
- They answer in their own words, such as "yes to 1 and 3, drop 2". Their numbers are the ones of your list. Take them at their word, ask back only where two readings lead to different things, and leave alone what they do not mention.
- Then do it all, and say in a line what became of each, with its address.
`, buffer.Ref(4), buffer.Ref(7), askPersonMost)
	var pass []string
	if yes {
		pass = append(pass, sayYes("ID", "ID"))
	}
	if answer {
		pass = append(pass, brand.Cmd("sort", "ID", "--answer", "TEXT", "--owner", "NAME"))
	}
	if len(pass) > 0 {
		b.WriteString("- Pass their word on: " + strings.Join(pass, " · ") + "\n")
	}
	return b.String()
}

const (
	// offerKey stands for the offer in the list of what was asked. No session has such an id.
	offerKey = "offer:waiting"
	// offerAgain is how long the offer rests: a line in every session would be a nag.
	offerAgain = 20 * time.Hour
	// envCloud is set where Claude Code runs in the cloud. Each session is a new machine there, and
	// nothing on it remembers the offer.
	envCloud = "CLAUDE_CODE_REMOTE"
)

// offerDue reports whether the session that starts now is to offer the person to go through what
// waits for them, and notes that it does.
func offerDue(c *Context, cfg *project.Config, s loop.State) bool {
	if len(s.Waiting)+len(s.Proposed) == 0 || cfg.DataDir == "" || c.Env.Get(envCloud) != "" {
		return false
	}
	asked := loopAsked(cfg)
	last, _, ok := asked.Last(offerKey)
	return ok && c.Now().Sub(last) >= offerAgain && asked.Add(offerKey, 0, c.Now())
}

// waitsLine makes the session offer it.
func waitsLine(s loop.State) string {
	n := len(s.Waiting) + len(s.Proposed)
	return fmt.Sprintf("Offer the person once, in one line after what they asked for, to go through what waits for them (%s) here in the chat. If they want to, %s says how.\n",
		plural(n, "note", "notes"), brand.Cmd("prime", "--overview"))
}
