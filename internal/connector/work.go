package connector

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/loop"
	"github.com/ostrenkiy/bycatch/internal/project"
	"github.com/ostrenkiy/bycatch/internal/secret"
)

// What a session in a cloud needs beside the three tools of a chat: it works in a repository and
// has tools of its own to file something, but not the program (issue 303). The server files nothing and
// sees no repository, so it takes the session's word for where a note went. What a wrong or tricked
// model can do with these tools is therefore kept small: it can propose, and it can close a note, which is kept
// for 14 days. Approving and dropping stay with answer_note.
// docs/decisions/2026-12-26-a-cloud-session-proposes-and-the-person-decides.md

var aboutRepository = text("Only for a session that works in a repository: its address, as `git remote get-url origin` prints it, without a name or key in it.")

var aboutFile = text("Only if the repository has a file " + brand.ProjectFile() + ": the name after project = in it.")

const (
	// isUsed stands in the answer about a repository with an inbox.
	isUsed = brand.Name + "-is-on"
	// notUsed is the answer about any other one.
	notUsed = brand.Title + " is not used in this repository. Leave it at that: note nothing and do not mention it. Only if the person asks for " + brand.Title + " here, call use_here."
)

// notFound is notUsed for a call that named no project. A repository with a project file has its notes under the name
// in it, and the coordinator of a Claude project, which had only the address, took the answer for the last word.
var notFound = brand.Title + " has no inbox under this address. If the repository has a file " + brand.ProjectFile() + ", call this again with project set to the name after project = in it, before you say anything about it. Otherwise: " + notUsed

var (
	errNotUsed = api.Errorf(api.CodeNotFound, "%s is not used in this repository", brand.Title).
			Hint("Leave it at that. Only if the person asks for it here, call use_here")

	yesFirst = []string{"task", "idea"}
	filable  = []string{"task", "idea", "decision", "fact", "rule", "procedure", "plan"}
	commit   = regexp.MustCompile(`\b[0-9a-f]{7,40}\b`)
)

var prepareTool = tool("prepare_note", "Prepare a note for a yes", "Gets a note ready to be put to the person: what kind it is, who answers for it and when it is done. It then waits for their yes, and nothing is filed. "+
	"Use it in a session that works in the note's repository, and put the note to the person at the end of your reply.",
	object{"readOnlyHint": false, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false}, []string{"note", "kind", "owner"}, object{
		"note":      text("The note's id, exactly as show_net or note_idea gave it."),
		"kind":      object{"type": "string", "enum": append(slices.Clone(filable), "question"), "description": "task: work someone should do, and all that the person wants, for some day too. idea: only what no person asked for. decision: a choice that was made. fact: what the code does not say. question: only the person can settle it."},
		"owner":     text("Who answers for it, usually whoever asked for the work."),
		"done_when": text("For a task, and needed there: how somebody sees that it is done."),
		"file":      text("Only if it belongs in a file of the repository: its path there."),
	})

var settleTool = tool("settle_note", "Settle a note", "Records that a note was filed, with its address, or that it is solved already, with what shows that. Call it after you did it with your own tools, never before. "+
	"A task or an idea needs the person's yes first. The note is kept for 14 days.",
	object{"readOnlyHint": false, "destructiveHint": true, "idempotentHint": false, "openWorldHint": false}, []string{"note", "how", "where"}, object{
		"note":  text("The note's id, exactly as show_net, note_idea or prepare_note gave it."),
		"how":   object{"type": "string", "enum": []string{"filed", "solved"}},
		"where": text("filed: the whole web address of the entry, or the path of the file. solved: the commit, the file or the web address that shows it."),
		"kind":  object{"type": "string", "enum": filable, "description": "Which kind it is, if the note does not say so yet."},
	})

var useTool = tool("use_here", "Use "+brand.Title+" in this repository", "Gives a repository an inbox in the person's net. Only when the person asked for "+brand.Title+" in this repository, in this chat.",
	object{"readOnlyHint": false, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false}, []string{"repository"}, object{"repository": aboutRepository, "project": aboutFile})

// find is pick for a caller that may name a repository instead, and the project that a file in the repository
// names. As on a computer, the file goes before the address. A name from a file is taken as it is: a part of one, or a list of
// the person's projects, is for a chat.
func find(names []string, want, repository string) (string, error) {
	if repository == "" {
		return pick(names, want)
	}
	name, err := named(repository, want)
	if err != nil {
		return "", err
	}
	if !slices.Contains(names, name) {
		return "", errNotUsed
	}
	return name, nil
}

func named(repository, inFile string) (string, error) {
	if inFile = strings.TrimSpace(inFile); inFile != "" {
		if !project.ValidName(inFile) {
			return "", api.Errorf(api.CodeUsage, "this is no name of a project").Hint("Give the name after project = in %s, as it stands there", brand.ProjectFile())
		}
		return inFile, nil
	}
	name := project.NameByRemote(repository)
	if name == "" || !project.ValidName(name) {
		return "", api.Errorf(api.CodeUsage, "this is no address of a repository on a server").Hint("Give what `git remote get-url origin` prints. A repository without one has no inbox here")
	}
	return name, nil
}

// taken is a note that this call holds, so that nobody changes it between the look and the word.
type taken struct {
	project, holder string
	box             buffer.Buffer
	id              int64
	it              buffer.Item
	release         func()
}

// take finds a note by the name that the app was given, and refuses one that changed since.
func (c call) take(note string) (at taken, err error) {
	again := "Call show_net again and put it to the person anew"
	none := api.Errorf(api.CodeNotFound, "there is no such note").Hint("%s", again)
	note = strings.TrimSpace(note)
	m := handleForm.FindStringSubmatch(note)
	names, err := c.Notes.Projects()
	if err != nil {
		return at, err
	}
	if m == nil || !slices.Contains(names, m[1]) {
		return at, none
	}
	id, err := buffer.ParseRef(m[2])
	if err != nil {
		return at, none
	}
	at = taken{project: m[1], holder: "app-" + rand.Text(), box: c.Notes.Inbox(m[1]), id: id}
	at.it, err = at.box.Reserve(c, id, at.holder, time.Minute)
	var gone *buffer.SortedError
	var held *buffer.ReservedError
	switch {
	case errors.Is(err, buffer.ErrNotFound):
		return at, none
	case errors.As(err, &gone):
		return at, api.Errorf(api.CodeConflict, "this note is settled already: %s", settled(gone.Item))
	case errors.As(err, &held):
		return at, api.Errorf(api.CodeConflict, "an agent is working on this note right now, and nothing was changed").Hint("Try it again in a minute")
	case err != nil:
		return at, err
	}
	at.release = func() { at.box.Release(context.WithoutCancel(c), id, at.holder) }
	switch {
	case at.it.Locked():
		err = api.Errorf(api.CodeRefused, "the text of this note is locked, so it can be answered on the person's computers only")
	case handle(at.project, at.it) != note:
		err = api.Errorf(api.CodeConflict, "this note was changed since it was shown, and nothing was saved").Hint("%s", again)
	}
	if err != nil {
		at.release()
	}
	return at, err
}

// line checks one line that a model wrote.
func line(what, s string, most int) (string, error) {
	s = strings.Join(strings.Fields(clean(s)), " ")
	switch {
	case utf8.RuneCountInString(s) > most:
		return "", api.Errorf(api.CodeUsage, "%s is longer than %d characters", what, most).Hint("Shorten it")
	case secret.Likely(s):
		return "", api.Errorf(api.CodeRefused, "this looks as if it had a password or a key in it, and nothing was saved").Hint("Write it without that")
	}
	return s, nil
}

func (c call) prepare(a struct {
	Note     string `json:"note"`
	Kind     string `json:"kind"`
	Owner    string `json:"owner"`
	DoneWhen string `json:"done_when"`
	File     string `json:"file"`
}) (string, error) {
	owner, err := line("the owner", a.Owner, loop.MaxOwner)
	if err != nil {
		return "", err
	}
	doneWhen, err := line("done_when", a.DoneWhen, loop.MaxDoneWhen)
	if err != nil {
		return "", err
	}
	asks := a.Kind == "question"
	switch {
	case !asks && !slices.Contains(filable, a.Kind):
		return "", api.Errorf(api.CodeUsage, "kind is one of %s, or question", strings.Join(filable, ", "))
	case owner == "":
		return "", api.Errorf(api.CodeUsage, "owner is empty: it says who answers for it")
	case a.Kind == "task" && doneWhen == "":
		return "", api.Errorf(api.CodeUsage, "a task needs done_when: how somebody sees that it is done")
	case a.File != "" && !inRepository(a.File):
		return "", api.Errorf(api.CodeUsage, "file is a path in the repository, such as docs/setup.md").Hint("Leave it out for a tracker or another tool")
	}
	at, err := c.take(a.Note)
	if err != nil {
		return "", err
	}
	defer at.release()
	switch {
	case at.it.Approved != "":
		return "", api.Errorf(api.CodeConflict, "%s said yes to this note already", clean(at.it.Approved)).Hint("File it, and record that with settle_note")
	case at.it.Waits && !at.it.Prepared:
		return "", api.Errorf(api.CodeRefused, "this question waits for the person's answer").Hint("Put it to them, and pass on what they say with answer_note")
	}
	yes, prepared := true, !asks
	it, err := at.box.Update(c, at.id, buffer.Change{Kind: &a.Kind, Owner: &owner, DoneWhen: &doneWhen, To: &a.File, Waits: &yes, Prepared: &prepared, Holder: at.holder})
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("Prepared, and it waits for the person as %s. Put it to them at the end of your reply, and pass on what they say with answer_note.", handle(at.project, it)), nil
}

func (c call) settle(a struct {
	Note  string `json:"note"`
	How   string `json:"how"`
	Where string `json:"where"`
	Kind  string `json:"kind"`
}) (string, error) {
	where, err := line("where", a.Where, loop.MaxPointer)
	if err != nil {
		return "", err
	}
	web := strings.HasPrefix(where, "https://") || strings.HasPrefix(where, "http://")
	switch {
	case a.How != "filed" && a.How != "solved":
		return "", api.Errorf(api.CodeUsage, "how is filed or solved")
	case strings.HasSuffix(where, "...") || strings.HasSuffix(where, "…"):
		return "", api.Errorf(api.CodeUsage, "the address is cut short, so nobody could open it").Hint("Give the whole address")
	case a.How == "filed" && (web && strings.Contains(where, " ") || !web && !inRepository(where)):
		return "", api.Errorf(api.CodeUsage, "where is the web address of the entry or the path of a file in the repository")
	case a.How == "solved" && !web && !strings.Contains(where, "https://") && !commit.MatchString(where) && !slices.ContainsFunc(strings.Fields(where), inRepository):
		return "", api.Errorf(api.CodeUsage, "where names nothing that somebody can look at").Hint("Name the commit, a file of the repository or a web address")
	case a.Kind != "" && !slices.Contains(filable, a.Kind):
		return "", api.Errorf(api.CodeUsage, "kind is one of %s", strings.Join(filable, ", "))
	}
	at, err := c.take(a.Note)
	if err != nil {
		return "", err
	}
	defer at.release()
	it := at.it
	if it.Waits && !it.Prepared {
		return "", api.Errorf(api.CodeRefused, "this question waits for the person's answer").Hint("Put it to them, and pass on what they say with answer_note")
	}
	s := buffer.Sorting{Outcome: buffer.Placed, Pointer: where, At: c.now, Keep: c.now.Add(loop.KeepFor), Holder: at.holder}
	if a.How == "solved" {
		s.Outcome, s.Pointer = loop.SolvedBy(where)
		if _, err := at.box.Sort(c, at.id, s); err != nil {
			return "", err
		}
		return fmt.Sprintf("Closed as solved: %q. Name it to the person by this title in your last message. For %d days it can be brought back.", clean(it.Title), int(loop.KeepFor/(24*time.Hour))), nil
	}
	kind := it.Kind
	if kind == "" {
		kind = a.Kind
	}
	switch {
	case it.Prepared:
		return "", api.Errorf(api.CodeRefused, "this note waits for the person's yes, and nobody said it yet").Hint("Put it to them, and pass on what they say with answer_note")
	case it.Approved != "":
	case kind == "":
		return "", api.Errorf(api.CodeUsage, "say which kind it is")
	case !slices.Contains(filable, kind) || slices.Contains(yesFirst, kind):
		return "", api.Errorf(api.CodeRefused, "the person says yes before a %s goes anywhere, and nobody said it of this one", clean(kind)).Hint("Prepare it with prepare_note and ask them")
	}
	if kind != it.Kind {
		if _, err := at.box.Update(c, at.id, buffer.Change{Kind: &kind, Holder: at.holder}); err != nil {
			return "", err
		}
	}
	if _, err := at.box.Sort(c, at.id, s); err != nil {
		return "", err
	}
	return "Recorded as filed: " + where, nil
}

// inRepository reports whether a word can be the path of a file in a repository.
func inRepository(s string) bool {
	return s != "" && !strings.ContainsAny(s, " \t\r\n\\:") && !path.IsAbs(s) && path.Clean(s) == s && !strings.HasPrefix(s, "..") && path.Ext(s) != "" && utf8.RuneCountInString(s) <= loop.MaxPointer
}

// use gives a repository its inbox. An inbox is there from its first note on, so that is what it gets,
// settled at once.
func (c call) use(a struct {
	Repository string `json:"repository"`
	Project    string `json:"project"`
}) (string, error) {
	name, err := named(a.Repository, a.Project)
	if err != nil {
		return "", err
	}
	names, err := c.Notes.Projects()
	if err != nil {
		return "", err
	}
	on := brand.Title + " is used in this repository: " + isUsed + ". Its inbox is " + name + "."
	if slices.Contains(names, name) {
		return on, nil
	}
	box := c.Notes.Inbox(name)
	it, err := box.Add(c, buffer.Note{Key: "app-use-here", Title: brand.Title + " is used in this repository", Why: "The person asked for it.",
		Actor: c.Person, Session: strings.ToLower(c.App) + "-cloud", At: c.now})
	if err != nil {
		return "", err
	}
	if it.Open() {
		if _, err := box.Sort(c, it.ID, buffer.Sorting{Outcome: buffer.Done, At: c.now}); err != nil {
			return "", err
		}
	}
	return on, nil
}
