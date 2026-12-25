package cli

import (
	"strings"

	"github.com/spf13/pflag"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
)

func init() {
	register(&Command{
		Name:    "note",
		Summary: "append progress, a handoff, a decision or a lesson",
		Help:    noteHelp,
		Flags: func(f *pflag.FlagSet) {
			f.Bool("progress", false, "")
			f.Bool("handoff", false, "")
			f.Bool("decision", false, "")
			f.Bool("problem", false, "")
			f.String("lesson", "", "")
			f.StringArray("keyword", nil, "")
			f.StringArray("label", nil, "")
			f.StringArray("path", nil, "")
			f.String("supersedes", "", "")
		},
		Run: runNote,
	})
}

const noteHelp = `usage: {cmd} note [T] TEXT [--handoff|--decision|--problem|--lesson KIND]

Appends a note to a task; without T, to the one task this session holds.
Notes are never edited. TEXT may be - to read it from stdin.

  --progress       what was done or found (the default)
  --handoff        where the work stands, written for the next session; it
                   also gives the claim back
  --decision       a choice that was made, and why
  --problem        something wrong with the task. Nobody is notified: to put
                   it in front of a person use {cmd} ask --problem
  --lesson KIND    worth keeping beyond this task: decision, gotcha or howto.
                   A lesson needs no task.

with --lesson:
  --keyword K  --label L  --path P   what it applies to (each repeatable)
  --supersedes L   the lesson this one replaces

examples:
  {cmd} note T-41 "bisected to commit 4e1f"
  {cmd} note --handoff "Reproduced with -count=50; suspect the shared clock"
  {cmd} note --lesson gotcha "tests share a clock; reset it in TestMain"
`

// noteLessonKinds are the kinds --lesson takes, in the order the help names them.
var noteLessonKinds = []string{api.LessonDecision, api.LessonGotcha, api.LessonHowTo}

func runNote(c *Context) error {
	args := api.NoteArgs{Kind: api.NoteProgress}
	// The four switches and --lesson all choose the note's kind, so at most one is
	// given. The kind is settled before the text is read: `--lesson "the text"` takes
	// the text for the kind, and that is the mistake to report, not a missing text.
	if kind := writeSwitch(c, "a note has one kind", "progress", "handoff", "decision", "problem", "lesson"); kind == "lesson" {
		args.Kind = api.NoteLesson
		args.LessonKind = noteLessonKind(c)
	} else if kind != "" {
		args.Kind = kind
	}
	a := c.Args()
	args.Task = a.OptID(api.PrefixTask)
	args.Body = a.Text("text")
	if args.Kind == api.NoteLesson {
		args.Keywords = writeWords(c, "keyword")
		args.Labels = writeWords(c, "label")
		args.Paths = writeWords(c, "path")
		args.Supersedes = c.ID("supersedes", api.PrefixLesson)
	} else {
		// Only lessons carry tags. Dropping them from another kind of note without a
		// word would lose what the caller meant to record.
		for _, name := range []string{"keyword", "label", "path", "supersedes"} {
			if c.Has(name) {
				c.Fail(usagef("--%s describes a lesson, and this is a %s note", name, args.Kind).
					Hint("to record a lesson, add --lesson with decision, gotcha or howto"))
				break
			}
		}
	}

	var res api.NoteResult
	if err := c.Call(api.OpNote, args, &res); err != nil {
		return err
	}
	if res.NoteID == 0 && res.Lesson == "" {
		return writeEmptyResult(api.OpNote)
	}
	if c.JSON {
		return c.PrintJSON(res)
	}

	kind := res.Kind
	if kind == "" {
		kind = args.Kind
	}
	if res.Lesson != "" {
		from := ""
		if res.Task != "" {
			from = " from " + res.Task
		}
		c.Printf("+ %s recorded, a %s lesson%s\n", res.Lesson, args.LessonKind, from)
	} else {
		to := ""
		if res.Task != "" {
			to = " to " + res.Task
		}
		c.Printf("+ %s note added%s\n", kind, to)
	}
	if res.Superseded != "" {
		writeFact(c, "superseded", "%s is replaced by %s", res.Superseded, res.Lesson)
	}
	if res.Released {
		writeFact(c, "released", "your claim on %s was given back", res.Task)
	}
	writeRaised(c, res.Raised)
	if kind == api.NoteProblem {
		// A note waits to be read; a question reaches a person through the digest.
		ask := []string{"ask"}
		if res.Task != "" {
			ask = append(ask, res.Task)
		}
		ask = append(ask, "--problem", `"..."`)
		writeFact(c, "nobody is notified", "a note waits to be read. If a person has to act: %s", brand.Cmd(ask...))
	}
	return nil
}

// noteLessonKind reads the kind given with --lesson. The spec writes "how-to", so that
// spelling and upper case are taken for what they mean.
func noteLessonKind(c *Context) string {
	given := c.Str("lesson")
	kind := strings.ReplaceAll(strings.ToLower(strings.TrimSpace(given)), "-", "")
	for _, k := range noteLessonKinds {
		if kind == k {
			return k
		}
	}
	// The usual way to get here is the note's text right after the flag, so the hint
	// shows where the kind goes.
	c.Fail(usagef("--lesson takes %s, not %q", strings.Join(noteLessonKinds[:2], ", ")+" or "+noteLessonKinds[2], given).
		Hint("the kind follows the flag: %s", brand.Cmd("note", "--lesson", "gotcha", `"..."`)))
	return ""
}
