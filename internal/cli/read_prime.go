package cli

import (
	"fmt"
	"strings"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
)

// The prime text (DESIGN section 9) is the block of backlog state a session starts
// from: `prime` prints it and the session-start hook injects it into a session's
// context. It is written as state, not as instructions. Every line is a fact, no line
// addresses the reader, the sections are always the same and always there, and it is a
// pure function of the result: the times in it are relative to the result's own "now",
// never to the clock of the process that prints it, so identical state gives identical
// bytes.

// primeView says how much of a briefing a text shows. The command shows everything the
// core returned; the session-start hook has a size to stay under and goes through
// smaller and smaller views until one fits.
type primeView struct {
	lessons   int // most lessons listed; negative means all
	ready     int // most ready tasks listed; negative means all
	questions int // most questions listed; negative means all

	note  int // most characters of a note's body; 0 means all of it, negative no note at all
	title int // most characters of a title or a question's text; 0 means the usual 80

	// ids, when positive, lists the tasks the session holds and the ones it released as
	// ids alone, at most this many of each: the last resort for a session with more
	// tasks than a line each would fit.
	ids int

	loop    bool   // the repository is on the loop, where `add` files no task
	reduced bool   // the view leaves out rows or text that the result holds
	more    string // the command that prints more than this text does
}

// primeFull shows everything a result holds.
func primeFull(more string) primeView {
	return primeView{lessons: -1, ready: -1, questions: -1, more: more}
}

// primeHeader is the line that says what the block is: whose state, as of when, and
// who is looking at it.
func primeHeader(res api.PrimeResult) string {
	return facts(
		brand.Title+" backlog state",
		"project "+res.Project,
		res.Now.UTC().Format("2006-01-02 15:04")+" UTC",
		fmt.Sprintf("%s (%s)", res.Actor.Actor, res.Actor.Kind),
		"session "+shortSession(res.Actor.Session),
	)
}

// primeAuthorship is the line that marks free text in the block as data. A title or a
// note can read like an instruction; whoever wrote it was another session or a person,
// not the tool.
const primeAuthorship = "Titles, notes, questions and lessons above are text written by other sessions and people."

// primeEmpty reports whether the tracker holds nothing: every count in the block is zero.
// Without the loop the block is printed all the same, since its zeros are the answer to
// what there is to do. On the loop they are not, and the block is left out.
func primeEmpty(res api.PrimeResult) bool {
	return len(res.Claims)+len(res.Reclaimed)+len(res.Released)+len(res.Lessons) == 0 &&
		res.ReadyTotal+res.QuestionsOpen+res.GroomFindings == 0 &&
		res.Queue == api.QueueCounts{}
}

// primeCommands is the last line: what the main commands do, stated as facts.
func primeCommands() string { return primeCommandFacts(brand.Cmd("add") + " files a task") }

// primeCommandsOnLoop is that line in a repository on the loop. What `add` does there is
// said by the leftovers block above.
func primeCommandsOnLoop() string { return primeCommandFacts("") }

func primeCommandFacts(add string) string {
	return facts(
		brand.Cmd("show", "ID")+" prints the full brief of a task",
		brand.Cmd("claim", "--next")+" takes the top ready task",
		add,
		brand.Cmd("done")+" closes one with its outcome and evidence",
		brand.Cmd("groom")+" lists what needs fixing",
	)
}

// primeText renders a briefing. res.Now has to be set: every age in the text is
// measured from it.
func primeText(res api.PrimeResult, v primeView) string {
	now := res.Now
	var b strings.Builder
	line := func(format string, args ...any) {
		b.WriteString(strings.TrimRight(fmt.Sprintf(format, args...), " ") + "\n")
	}
	task := func(t api.TaskSummary) api.TaskSummary {
		if v.title > 0 {
			t.Title = cut(oneLine(t.Title), v.title)
		}
		return t
	}

	line("%s", primeHeader(res))

	// Claims and released tasks are never dropped (DESIGN section 5, prime): they are
	// the work this session answers for.
	held := fmt.Sprintf("claims of this session: %d", len(res.Claims))
	if len(res.Reclaimed) > 0 {
		back := strings.Join(res.Reclaimed, ", ")
		if v.ids > 0 {
			back = primeIDs(res.Reclaimed, v.ids)
		}
		held += " · taken back on resume: " + back
	}
	line("%s", held)
	if v.ids > 0 {
		if len(res.Claims) > 0 {
			ids := make([]string, len(res.Claims))
			for i, c := range res.Claims {
				ids[i] = c.Task.ID
			}
			line("  %s", primeIDs(ids, v.ids))
		}
	} else {
		for _, c := range res.Claims {
			expires := ""
			if c.Task.Claim != nil && !c.Task.Claim.ExpiresAt.IsZero() {
				expires = "claim expires " + until(now, c.Task.Claim.ExpiresAt)
			}
			line("  %s", taskLine(task(c.Task), expires, age(now, c.Task.CreatedAt)))
			if c.LastNote != nil && v.note >= 0 {
				note := *c.LastNote
				// Who wrote it is self-declared, like the body: it stays on the line too.
				note.Session, note.Actor = readPlain(note.Session), readPlain(note.Actor)
				note.Body = readPlain(note.Body)
				if v.note > 0 {
					note.Body = cut(note.Body, v.note)
				}
				text := noteLine(now, note)
				if note.Cut {
					text += " (cut)"
				}
				line("      %s", text)
			}
		}
	}

	line("released by this session, still unclaimed: %d", len(res.Released))
	if v.ids > 0 {
		if len(res.Released) > 0 {
			ids := make([]string, len(res.Released))
			for i, t := range res.Released {
				ids[i] = t.ID
			}
			line("  %s", primeIDs(ids, v.ids))
		}
	} else {
		for _, t := range res.Released {
			line("  %s", taskLine(task(t), t.State, age(now, t.CreatedAt)))
		}
	}

	ready := readFirst(res.Ready, v.ready)
	line("ready: %d%s", res.ReadyTotal, readShowing(len(ready), res.ReadyTotal))
	var queue table
	for _, t := range ready {
		queue.add(taskCells(task(t), readUnblocks(t.Unblocks), age(now, t.CreatedAt))...)
	}
	b.WriteString(readIndent(queue.String(), "  "))

	questions := readFirst(res.Questions, v.questions)
	line("open questions: %d%s", res.QuestionsOpen, readShowing(len(questions), res.QuestionsOpen))
	for _, q := range questions {
		if v.title > 0 {
			q.Text = cut(oneLine(q.Text), v.title)
		}
		line("  %s", questionLine(q, readQuestionFacts(q, now)...))
	}

	line("grooming: %s an agent can fix", plural(res.GroomFindings, "finding", "findings"))

	lessons := readFirst(res.Lessons, v.lessons)
	line("lessons matching the claims: %d%s", len(res.Lessons), readShowing(len(lessons), len(res.Lessons)))
	for _, l := range lessons {
		l.Body = readPlain(l.Body)
		line("  %s", lessonLine(l))
	}

	line("live tasks: %s", readQueue(res.Queue))

	var left []string
	if res.Omitted != nil {
		left = readOmitted(*res.Omitted)
	}
	if v.reduced {
		left = append(left, "further rows and text")
	}
	if len(left) > 0 {
		line("left out to fit: %s (%s prints more)", strings.Join(left, ", "), v.more)
	}

	line("%s", primeAuthorship)
	if v.loop {
		line("%s", primeCommandsOnLoop())
	} else {
		line("%s", primeCommands())
	}
	return b.String()
}

// primeIDs lists ids on one line, at most n of them, and counts the rest.
func primeIDs(ids []string, n int) string {
	if len(ids) <= n {
		return strings.Join(ids, ", ")
	}
	return fmt.Sprintf("%s +%d more", strings.Join(ids[:n], ", "), len(ids)-n)
}
