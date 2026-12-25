package cli

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
)

// A brief is everything a session with no memory needs to pick a task up. `show` and
// `claim` print it with the same function, so that what a session reads when it claims
// is what `show` tells it later (DESIGN section 7, "Text shapes").
//
// The shape: the task line, then labelled lines with the labels in a column nine wide.
// A label is printed only when it has something to say, except "done when", whose
// absence is the one thing a reader must not overlook. The order runs from what the
// work is (goal, why, done when) through where it stands (result, links, questions,
// handoff, notes) to what is known about it (lessons, history, origin and tags); the
// last line says what the token budget left out and how to see it.

// briefLabel is the width of the label column. "done when" fills it exactly, which is
// why that label stands on a line of its own.
const briefLabel = 9

// briefDefaultBudget is the token budget of a brief when --max-tokens is not given
// (DESIGN section 5, show).
const briefDefaultBudget = 1500

// briefText renders a brief. maxTokens is the budget the brief was asked for (0 for the
// default); it only serves to suggest a larger one when something was left out.
func briefText(now time.Time, b *api.Brief, maxTokens int) string {
	var w strings.Builder
	line := func(s string) {
		w.WriteString(s)
		w.WriteByte('\n')
	}
	labelled := func(label, text string) {
		if text != "" {
			line(field(briefLabel, label, text))
		}
	}
	t := b.Task

	line(briefHead(now, t))
	labelled("goal", briefGoals(b.Goals))
	labelled("why", strings.TrimSpace(t.Why))
	line("done when")
	if len(t.DoneWhen) == 0 {
		// Said outright: a task without criteria is never handed out, and a missing
		// section is easy to read past.
		line("  (none)")
	}
	for _, k := range t.DoneWhen {
		prefix := fmt.Sprintf("  %d. ", k.N)
		line(field(len(prefix), prefix, strings.TrimSpace(k.Text)))
	}
	labelled("paths", strings.Join(t.Paths, ", "))

	labelled("outcome", strings.TrimSpace(t.Outcome))
	labelled("evidence", strings.TrimSpace(t.Evidence))
	if t.DupOf != "" {
		labelled("merged", "into "+t.DupOf)
	}

	linkFact := func(s api.TaskSummary) string { return briefLinkFact(now, s) }
	w.WriteString(briefTasks("blocked by", b.BlockedBy, linkFact))
	w.WriteString(briefTasks("blocks", b.Blocks, linkFact))
	w.WriteString(briefTasks("children", b.Children, linkFact))
	w.WriteString(briefTasks("related", b.Related, linkFact))

	if len(b.Questions) > 0 {
		line("questions")
		for _, q := range b.Questions {
			w.WriteString(briefQuestion(now, q))
		}
	}

	// The latest handoff an actor wrote is where the last session stopped: it gets its
	// own label, ahead of the other notes. Notes arrive newest first.
	handoff := -1
	for i, n := range b.Notes {
		if n.Kind == api.NoteHandoff && !n.Auto {
			handoff = i
			break
		}
	}
	if handoff >= 0 {
		n := b.Notes[handoff]
		labelled("handoff", briefWho(n.Session, n.Actor)+", "+ago(now, n.CreatedAt)+": "+briefBody(n))
	}
	var notes []string
	for i, n := range b.Notes {
		if i != handoff {
			notes = append(notes, briefNote(now, n))
		}
	}
	labelled("notes", strings.Join(notes, "\n"))

	var lessons []string
	for _, l := range b.Lessons {
		lessons = append(lessons, lessonLine(l))
	}
	labelled("lessons", strings.Join(lessons, "\n"))

	var history []string
	for _, e := range b.History {
		what := e.Summary
		if what == "" {
			what = e.Op
		}
		history = append(history, oneLine(what)+" "+ago(now, e.At))
	}
	labelled("history", strings.Join(history, " · "))

	labelled("filed", briefFiled(now, t))
	labelled("labels", strings.Join(t.Labels, ", "))
	labelled("keywords", strings.Join(t.Keywords, ", "))
	var aliases []string
	for _, a := range t.Aliases {
		aliases = append(aliases, title(a))
	}
	labelled("aliases", strings.Join(aliases, ", "))

	labelled("omitted", briefOmitted(b, maxTokens))
	return briefTidy(w.String())
}

// briefTidy drops the blank space at the end of every line. A text of several
// paragraphs is indented line by line, which leaves its empty lines holding nothing
// but the indent.
func briefTidy(s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " \t")
	}
	return strings.Join(lines, "\n")
}

// briefHead is the task line of a brief: `T-41  p1  "Fix flaky login test"   active,
// yours`. Unlike a line in a list it carries the whole title: a brief never cuts it.
func briefHead(now time.Time, t api.TaskDetail) string {
	state := briefState(now, t.TaskSummary, true)
	if t.ClosedAt != nil && t.ClosedBy != "" {
		state += " by " + shortSession(t.ClosedBy)
	}
	bounced := ""
	if t.Bounces > 0 {
		bounced = "bounced " + plural(t.Bounces, "time", "times")
	}
	head := t.ID + "  " + prio(t.Priority, t.EffectivePriority) + "  " + quote(oneLine(t.Title))
	if tail := facts(state, bounced); tail != "" {
		head += "   " + tail
	}
	return head
}

// briefState says where a task stands and who holds it: "ready", "active, yours",
// "active, held by b7c1 (codex)". With times it also says until when another session's
// claim lasts and how long ago a closed task was closed. The caller's own claim shows
// no expiry: every command that names the task renews it.
func briefState(now time.Time, s api.TaskSummary, times bool) string {
	state := s.State
	if state == "" {
		state = s.Status
	}
	switch {
	case s.Claim != nil && s.Claim.Yours:
		state += ", yours"
	case s.Claim != nil:
		state += ", held by " + briefHolder(*s.Claim)
		if times {
			state += " until " + clockTime(now, s.Claim.ExpiresAt)
		}
	case s.ClosedAt != nil && times:
		state += " " + ago(now, *s.ClosedAt)
	}
	return state
}

// briefHolder names the session that holds a claim, with its actor: "b7c1 (codex)".
func briefHolder(cl api.Claim) string {
	who := shortSession(cl.Session)
	switch {
	case who == "":
		return cl.Actor
	case cl.Actor == "":
		return who
	}
	return who + " (" + cl.Actor + ")"
}

// briefWho names who wrote something in a line of text, the way noteLine does: the
// session, which is what claims and history lines name, or the actor when there is none.
func briefWho(session, actor string) string {
	if who := shortSession(session); who != "" {
		return who
	}
	return actor
}

// briefGoals renders the ancestors, nearest first, each with the criteria it is checked
// against: a session works on a task for the sake of its goal.
func briefGoals(goals []api.GoalRef) string {
	var lines []string
	for _, g := range goals {
		l := g.ID + " " + title(g.Title)
		if g.Status == api.StatusDone || g.Status == api.StatusCanceled {
			l += " (" + g.Status + ")"
		}
		if len(g.DoneWhen) > 0 {
			l += " — done when: " + briefCriteria(g.DoneWhen)
		}
		lines = append(lines, l)
		if why := oneLine(g.Why); why != "" {
			lines = append(lines, "  why: "+why)
		}
	}
	return strings.Join(lines, "\n")
}

// briefCriteria renders criteria on one line: the text alone when there is one, with
// their numbers when there are several.
func briefCriteria(criteria []api.Criterion) string {
	if len(criteria) == 1 {
		return oneLine(criteria[0].Text)
	}
	parts := make([]string, len(criteria))
	for i, k := range criteria {
		parts[i] = fmt.Sprintf("%d. %s", k.N, oneLine(k.Text))
	}
	return strings.Join(parts, "; ")
}

// briefTasks renders a list of tasks under a heading line, one task line each, indented
// and lined up. It returns "" for an empty list.
func briefTasks(heading string, tasks []api.TaskSummary, fact func(api.TaskSummary) string) string {
	if len(tasks) == 0 {
		return ""
	}
	var t table
	for _, s := range tasks {
		cells := taskCells(s, fact(s))
		cells[0] = "  " + cells[0]
		t.add(cells...)
	}
	return heading + "\n" + t.String()
}

// briefLinkFact is what a brief says about a linked task: its state, who holds it, and
// for a done one its outcome, which is what a completion check reads.
func briefLinkFact(now time.Time, s api.TaskSummary) string {
	state := briefState(now, s, false)
	if s.Status == api.StatusDone && s.Outcome != "" {
		state += ": " + oneLine(s.Outcome)
	}
	return state
}

// briefQuestion renders one question of a brief with its answer. Neither is cut (DESIGN
// section 5, show): what a person settled is the part a session cannot work out.
func briefQuestion(now time.Time, q api.Question) string {
	l := "  " + q.ID
	if q.Kind != "" && q.Kind != api.QuestionKindQuestion {
		l += " " + q.Kind
	}
	l += " " + quote(oneLine(q.Text))
	if tail := facts(briefQuestionFacts(now, q, true)...); tail != "" {
		l += "  " + tail
	}
	l += "\n"
	if answer := strings.TrimSpace(q.Answer); answer != "" {
		label := "      answer: "
		if q.Status == api.QuestionWithdrawn {
			label = "      reason: "
		}
		l += field(len(label), label, answer) + "\n"
	}
	return l
}

// briefQuestionFacts says where a question stands: while it is open, who asked, when,
// and how much waits on it; once it is settled, who settled it and when. asker is false
// where the asker has a line of its own (the full view of one question).
func briefQuestionFacts(now time.Time, q api.Question, asker bool) []string {
	settled := func(how string) []string {
		if q.AnsweredAt != nil {
			how += " " + ago(now, *q.AnsweredAt)
		}
		if q.AnsweredBy != "" {
			how += " by " + q.AnsweredBy
		}
		if q.AnsweredFor != "" {
			how += " for " + q.AnsweredFor
		}
		return []string{how}
	}
	switch q.Status {
	case api.QuestionAnswered:
		return settled("answered")
	case api.QuestionWithdrawn:
		return settled("withdrawn")
	}
	state := "open"
	if !q.Open {
		// Unanswered, but its task is closed: it asks nothing of a person until the
		// task is live again.
		state = "unanswered, quiet while its task is closed"
	}
	out := []string{state}
	if asker {
		out = append(out, "asked "+ago(now, q.AskedAt)+" by "+briefWho(q.AskedSession, q.AskedBy))
	}
	if q.Source == api.QuestionSourceRetryCap {
		out = append(out, "raised by the retry cap")
	}
	if q.Blocks > 0 {
		out = append(out, fmt.Sprintf("blocks %d", q.Blocks))
	}
	return out
}

// briefNote renders one note of the notes list in the shape every list of notes has:
// `progress a3f2 5h ago: bisected to commit 4e1f`. Further lines of its body hang two
// columns in, so that the next note is told apart from them. A note the tool wrote
// names the tool as its author, whichever session's command made the tool write it.
func briefNote(now time.Time, n api.Note) string {
	if n.Auto {
		n.Session, n.Actor = "", brand.SystemActor()
	}
	n.Body = briefBody(n)
	return strings.ReplaceAll(noteLine(now, n), "\n", "\n  ")
}

// briefBody is the text of a note. One that the budget shortened is marked, so that
// nobody takes the first 300 characters for the whole note.
func briefBody(n api.Note) string {
	body := strings.TrimSpace(n.Body)
	if n.Cut {
		body += " [cut]"
	}
	return body
}

// briefFiled says where a task came from: who filed it and when, for whom, from which
// session and while working on which task. A person's task is marked: rule 7 guards it.
func briefFiled(now time.Time, t api.TaskDetail) string {
	if t.CreatedAt.IsZero() {
		return ""
	}
	o := t.Origin
	s := ago(now, t.CreatedAt)
	if o.Actor != "" {
		s += " by " + o.Actor
		if o.Kind == api.KindPerson {
			s += " (person)"
		}
	}
	if o.For != "" {
		s += " for " + o.For
	}
	if o.Session != "" {
		s += ", session " + shortSession(o.Session)
	}
	if o.Task != "" {
		s += ", while on " + o.Task
	}
	if t.UpdatedAt.After(t.CreatedAt) {
		s += " · updated " + ago(now, t.UpdatedAt)
	}
	return s
}

// briefOmitted says what the token budget left out, and the command that shows it:
// --notes all for notes, which that flag exempts from the budget, and a larger budget
// for everything else.
func briefOmitted(b *api.Brief, maxTokens int) string {
	var parts []string
	notes, rest := false, false
	o := b.Omitted
	if o == nil {
		o = &api.Omitted{}
	}
	if o.Notes > 0 {
		parts = append(parts, plural(o.Notes, "note", "notes"))
		notes = true
	}
	cut := 0
	for _, n := range b.Notes {
		if n.Cut {
			cut++
		}
	}
	if cut > 0 {
		parts = append(parts, plural(cut, "note", "notes")+" shortened")
		notes = true
	}
	if o.Lessons > 0 {
		parts = append(parts, plural(o.Lessons, "lesson", "lessons"))
		rest = true
	}
	if o.History > 0 {
		parts = append(parts, plural(o.History, "history line", "history lines"))
		rest = true
	}
	if o.Links > 0 {
		parts = append(parts, plural(o.Links, "linked task", "linked tasks"))
		rest = true
	}
	if o.WhyCut {
		parts = append(parts, "why shortened")
		rest = true
	}
	if len(parts) == 0 {
		return ""
	}
	see := []string{"show", b.Task.ID}
	if notes {
		see = append(see, "--notes", "all")
	}
	if rest {
		if maxTokens <= 0 {
			maxTokens = briefDefaultBudget
		}
		see = append(see, "--max-tokens", strconv.Itoa(4*maxTokens))
	}
	return strings.Join(parts, " · ") + " · see: " + brand.Cmd(see...)
}
