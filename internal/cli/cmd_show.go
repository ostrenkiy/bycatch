package cli

import (
	"strconv"
	"strings"
	"time"

	"github.com/spf13/pflag"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/buffer"
)

func init() {
	register(&Command{
		Name:     "show",
		Summary:  "one note or task in full",
		Help:     showHelp,
		LoopHelp: showLoopHelp,
		Flags: func(f *pflag.FlagSet) {
			f.Int("max-tokens", 0, "")
			f.String("notes", "", "")
		},
		Run: runShow,
	})
}

const showHelp = `usage: {cmd} show ID [--max-tokens N] [--notes N|all]

Prints everything a session with no memory needs to pick a task up (T-n): the
task and its done-when, the goal it belongs to, what it waits on and what
waits on it, questions with their answers, notes, matching lessons and the
history of its claims. Also shows one question (Q-n) or one lesson (L-n).

  --max-tokens N   the budget of a task's brief (default 1500). What does not
                   fit is left out, least needed first, and the last line says
                   what went and how to see it. The title, the done-when,
                   questions with their answers and the latest handoff are
                   never cut.
  --notes N|all    show the N newest notes, or all of them; all is exempt from
                   the budget

Showing a task this session holds renews its claim.

examples:
  {cmd} show T-41
  {cmd} show T-41 --notes all
  {cmd} show Q-7
`

const showLoopHelp = `usage: {cmd} show B-n...

Shows leftovers in full, and which entries at their homes are worded like them:
the same as {cmd} sort B-n. It changes nothing.

examples:
  {cmd} show B-12
  {cmd} show B-12 B-14
`

func runShow(c *Context) error {
	if a := c.Args(); !a.More() || !api.LooksLikeID(c.pos[c.next]) {
		if cfg, err := c.Config(); err == nil && hasRules(cfg) {
			return showLeftover(c)
		}
	}
	args := api.ShowArgs{
		ID:        c.Args().AnyID(),
		MaxTokens: c.Count("max-tokens"),
		Notes:     showNotes(c),
	}
	var res api.ShowResult
	if err := c.Call(api.OpShow, args, &res); err != nil {
		return err
	}
	if res.Brief == nil && res.Question == nil && res.Lesson == nil {
		return writeEmptyResult(api.OpShow)
	}
	if c.JSON {
		return c.PrintJSON(res)
	}
	switch {
	case res.Brief != nil:
		c.Printf("%s", briefText(c.Now(), res.Brief, args.MaxTokens))
	case res.Question != nil:
		c.Printf("%s", showQuestion(c.Now(), *res.Question))
	default:
		c.Printf("%s", showLesson(c.Now(), *res.Lesson))
	}
	return nil
}

// showLeftover is `sort B-n` under the name that an agent tries first. A harness lets `show` run
// without a prompt, since it only reads.
func showLeftover(c *Context) error {
	for _, name := range []string{"max-tokens", "notes"} {
		if c.Has(name) {
			return usagef("--%s is about a task in the tracker of %s, and a leftover is always shown whole", name, brand.Title)
		}
	}
	a := c.Args()
	if !a.More() {
		return usagef("missing id").Hint("the ids of leftovers look like B-12; %s lists them", brand.Cmd("sort"))
	}
	var ids []int64
	for a.More() {
		word := a.take()
		id, err := buffer.ParseRef(word)
		if err != nil {
			return sortNoID(word)
		}
		ids = append(ids, id)
	}
	if err := c.Err(); err != nil {
		return err
	}
	l, err := c.Loop()
	if err != nil {
		return err
	}
	if l == nil {
		return loopOff(c)
	}
	return sortShow(c, l, ids)
}

// showNotes reads --notes: a number of notes, or "all", which travels as -1 and exempts
// notes from the budget. Zero is refused: on the wire it means "not given", so
// `--notes 0` would print the default number of notes instead of none.
func showNotes(c *Context) int {
	if !c.Has("notes") {
		return 0
	}
	v := strings.TrimSpace(c.Str("notes"))
	if strings.EqualFold(v, "all") {
		return -1
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 {
		c.Fail(usagef("--notes takes a number of notes, 1 or more, or all; got %q", v).
			Hint("for every note: --notes all"))
		return 0
	}
	return n
}

// showQuestion renders one question in full: who asked what about which task, and the
// answer, or how a person gives one. `groom` and `digest` send a person here.
func showQuestion(now time.Time, q api.Question) string {
	var w strings.Builder
	line := func(label, text string) {
		if text != "" {
			w.WriteString(field(briefLabel, label, text) + "\n")
		}
	}
	kind := q.Kind
	if kind == "" {
		kind = api.QuestionKindQuestion
	}
	w.WriteString(q.ID + "  " + kind + "   " + facts(briefQuestionFacts(now, q, false)...) + "\n")

	task := "none"
	if q.Task != "" {
		task = q.Task
		if q.TaskTitle != "" {
			task += " " + title(q.TaskTitle)
		}
	}
	line("task", task)
	line("asked", showBy(now, q.AskedAt, q.AskedBy, q.AskedKind, q.AskedSession))
	line("text", strings.TrimSpace(q.Text))
	switch answer := strings.TrimSpace(q.Answer); {
	case q.Status == api.QuestionWithdrawn:
		line("reason", answer)
	case q.Status == api.QuestionAnswered:
		line("answer", answer)
	default:
		// Questions exist so that a person looks: the line says so, and gives that
		// person the command.
		line("answer", "none yet; a person gives it with: "+brand.Cmd("answer", q.ID, `"..."`))
	}
	return briefTidy(w.String())
}

// showBy says when something was written and by whom, the way a brief says who filed a
// task: "2d ago by claude-code, session a3f2". A person is marked as one.
func showBy(now, at time.Time, actor, kind, session string) string {
	s := ago(now, at)
	if actor != "" {
		s += " by " + actor
		if kind == api.KindPerson {
			s += " (person)"
		}
	}
	if session != "" {
		s += ", session " + shortSession(session)
	}
	return s
}

// showLesson renders one lesson in full, with what it applies to and, when a newer
// lesson replaced it, which one: lessons are superseded, never edited.
func showLesson(now time.Time, l api.Lesson) string {
	var w strings.Builder
	line := func(label, text string) {
		if text != "" {
			w.WriteString(field(briefLabel, label, text) + "\n")
		}
	}
	superseded := ""
	if l.SupersededBy != "" {
		superseded = "superseded by " + l.SupersededBy
	}
	w.WriteString(l.ID + "  " + l.Kind + "   " + facts(superseded, showBy(now, l.CreatedAt, l.Actor, "", l.Session)) + "\n")
	line("text", strings.TrimSpace(l.Body))
	line("task", l.Task)
	line("keywords", strings.Join(l.Keywords, ", "))
	line("labels", strings.Join(l.Labels, ", "))
	line("paths", strings.Join(l.Paths, ", "))
	return briefTidy(w.String())
}
