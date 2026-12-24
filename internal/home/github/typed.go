package github

import (
	"context"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/ostrenkiy/tq/internal/home"
)

// DayField is the name of the date field that says on which day somebody looks at an
// issue again. Fields and types belong to the account that owns the repository, so a
// person makes this one there, once.
const DayField = "Look again on"

// whereToAdd is where a type or a field is made.
const whereToAdd = "in the settings of the account that owns the repository, under Planning"

// createTyped makes an issue that has a type, a day or both. It takes three calls, and
// only the last of them makes something:
//
//  1. gh says which repository this directory belongs to, and on which server.
//  2. GitHub says whether the repository has the type, the field and the label, what the
//     person may do there, and what its newest issues are.
//  3. One call makes the issue with everything on it.
//
// So what is missing is refused before there is an issue. It can still happen that the issue
// is made and GitHub's answer gets lost. The item stays in the buffer then, and the next send
// finds the issue in the second call, by its words, and makes no other. Not found is an issue
// that somebody has reworded since, one behind a hundred newer ones, and one that GitHub was
// still making when it was looked for.
func (h *Home) createTyped(ctx context.Context, gh program, it home.Item) (home.Pointer, error) {
	asking, cancel := context.WithTimeout(ctx, gh.timeout)
	defer cancel()
	server, owner, name, err := where(asking, gh)
	if err != nil {
		return "", err
	}
	repo, err := h.ask(asking, gh, server, owner, name)
	if err != nil {
		return "", err
	}
	issue, err := h.fill(it, repo)
	if err != nil {
		return "", err
	}
	noted, line := apart(issue.Body)
	for _, old := range repo.Issues.Nodes {
		if was, wasLine := apart(old.Body); was == noted && words(old.Title) == words(issue.Title) {
			is := onGitHub{url: old.URL, kind: old.IssueType.Name, line: wasLine == line}
			for _, l := range old.Labels.Nodes {
				is.labels = append(is.labels, l.Name)
			}
			for _, v := range old.IssueFieldValues.Nodes {
				is.day = is.day || strings.EqualFold(v.Field.Name, DayField)
			}
			return issue.take(is)
		}
	}

	data, jsonErr := json.Marshal(issue)
	if jsonErr != nil {
		return "", home.Refuse("the issue cannot be written down for GitHub: %v", jsonErr)
	}
	// GitHub gives a call up after ten seconds. This one has the whole time for itself, so
	// when it is cut off here, what became of it is settled and the next send can see it.
	making, cancelMaking := context.WithTimeout(ctx, gh.timeout)
	defer cancelMaking()
	out, err := gh.call(making, string(data), "api", "--hostname", server, "--method", "POST",
		"repos/"+repo.NameWithOwner+"/issues", "--input", "-")
	if err == nil {
		if is := issue.answered(out.stdout); address.MatchString(is.url) {
			return issue.take(is)
		}
		err = noAddress()
	}
	if out.cut != nil || answerLost(out.stderr) {
		err.Hint("GitHub may have made the issue all the same: the next send looks for it before it makes one")
	}
	return "", err
}

// newIssue is an issue as GitHub's REST interface takes it.
type newIssue struct {
	Title  string       `json:"title"`
	Body   string       `json:"body"`
	Type   string       `json:"type,omitempty"`
	Labels []string     `json:"labels,omitempty"`
	Fields []fieldValue `json:"issue_field_values,omitempty"`
}

type fieldValue struct {
	ID    json.Number `json:"field_id"`
	Value string      `json:"value"`
}

// onGitHub is an issue that is there, as far as it matters here.
type onGitHub struct {
	url    string
	kind   string // its type
	labels []string
	day    bool // it has a day in DayField
	line   bool // its last line names the owner and the kind it is to have
}

// take returns the address of an issue that is there, unless it lacks something it was to
// have. GitHub leaves a type out without a word when the sign-in may not set one, and an
// issue of an earlier send can have been sent with other rules. That is the one error that
// leaves an issue behind, so it says which one, and what is wrong with it.
func (i newIssue) take(is onGitHub) (home.Pointer, error) {
	var lacks []string
	if i.Type != "" && !strings.EqualFold(is.kind, i.Type) {
		lacks = append(lacks, `the type "`+i.Type+`"`)
	}
	if i.Fields != nil && !is.day {
		lacks = append(lacks, `a day in "`+DayField+`"`)
	}
	for _, want := range i.Labels {
		if !slices.ContainsFunc(is.labels, func(l string) bool { return strings.EqualFold(l, want) }) {
			lacks = append(lacks, `the label "`+want+`"`)
		}
	}
	if !is.line {
		lacks = append(lacks, "this owner and kind")
	}
	if len(lacks) == 0 {
		return home.Pointer(is.url), nil
	}
	return "", home.Refuse("the issue is there, %s, but without %s", is.url, strings.Join(lacks, " and ")).
		Hint("a person puts that right on GitHub; sending again then takes this issue. It never makes a second one of it")
}

// answered reads GitHub's answer to the call that made the issue. The address is read here
// and not with --jq: gh puts a page of HTML through that filter too, and then says nothing of
// the status that came with it.
func (i newIssue) answered(answer string) onGitHub {
	var made struct {
		URL    string `json:"html_url"`
		Type   named
		Labels []named
		Fields *[]struct {
			ID json.Number `json:"issue_field_id"`
		} `json:"issue_field_values"`
	}
	// What can be read of it is read. Without an address it is no answer.
	_ = json.Unmarshal([]byte(answer), &made)
	is := onGitHub{url: made.URL, kind: made.Type.Name, line: true}
	for _, l := range made.Labels {
		is.labels = append(is.labels, l.Name)
	}
	if made.Fields == nil {
		is.day = true // an answer that does not speak of fields is no sign that one is missing
		return is
	}
	for _, f := range *made.Fields {
		for _, want := range i.Fields {
			is.day = is.day || f.ID == want.ID
		}
	}
	return is
}

var repoAddress = regexp.MustCompile(`(?m)^https?://([^/\s]+)/([^/\s]+)/([^/\s]+)\s*$`)

// where asks gh which repository the directory belongs to. `gh api` can work out the owner
// and the name by itself, but not the server: it goes to the person's default one, and for
// somebody who is signed in to two that can be the wrong one. `gh browse --no-browser`
// prints the address, and chooses among several remotes as `gh issue create` does.
func where(ctx context.Context, gh program) (server, owner, name string, err *home.Error) {
	out, err := gh.call(ctx, "", "browse", "--no-browser")
	if err != nil {
		return "", "", "", err
	}
	m := repoAddress.FindStringSubmatch(out.stdout)
	if m == nil {
		return "", "", "", home.Unreached("gh did not say which repository this directory belongs to").
			Hint("`gh browse --no-browser` shows what it says")
	}
	return m[1], m[2], m[3], nil
}

type named struct{ Name string }

// known is what GitHub says about the repository: what it is called now, what the person may
// do there, and the parts that were asked for.
type known struct {
	NameWithOwner    string
	ViewerPermission string
	IssueTypes       struct {
		Nodes []struct {
			Name      string
			IsEnabled bool
		}
	}
	IssueFields struct {
		Nodes []struct {
			Name           string
			FullDatabaseID json.Number
		}
	}
	Label  named
	Labels struct{ Nodes []named }
	Issues struct {
		Nodes []struct {
			Title, Body, URL string
			IssueType        named
			Labels           struct{ Nodes []named }
			IssueFieldValues struct{ Nodes []struct{ Field named } }
		}
	}
}

// ask asks GitHub, in one question, for all that has to be known before the issue is made.
// It only reads. GraphQL is the way to ask: it gives the number of a field to whoever may
// see the field, while REST wants a right for that which a sign-in in gh does not have.
func (h *Home) ask(ctx context.Context, gh program, server, owner, name string) (known, *home.Error) {
	args := []string{"api", "graphql", "--hostname", server, "-f", "owner=" + owner, "-f", "name=" + name}
	takes := "$owner: String!, $name: String!"
	of, ofIssues := "nameWithOwner viewerPermission", "title body url"
	// Only what is needed: a server that knows types and no fields can still give a type. An
	// account has at most 25 of each.
	if h.Type != "" {
		of += " issueTypes(first: 100) { nodes { name isEnabled } }"
		ofIssues += " issueType { name }"
	}
	if h.LookAgain > 0 {
		of += " issueFields(first: 100) { nodes { ... on IssueFieldDate { name fullDatabaseId } } }"
		ofIssues += " issueFieldValues(first: 100) { nodes { ... on IssueFieldDateValue { field { ... on IssueFieldDate { name } } } } }"
	}
	if h.Label != "" {
		// The first tells upper and lower case apart. The second does not, and finds what
		// looks alike as well.
		of += " label(name: $label) { name } labels(first: 100, query: $label) { nodes { name } }"
		ofIssues += " labels(first: 100) { nodes { name } }"
		takes += ", $label: String!"
		args = append(args, "-f", "label="+h.Label)
	}
	args = append(args, "-f", "query=query("+takes+") { repository(owner: $owner, name: $name) { "+of+
		" issues(first: 100, orderBy: {field: CREATED_AT, direction: DESC}) { nodes { "+ofIssues+" } } } }")

	out, err := gh.call(ctx, "", args...)
	if err != nil {
		return known{}, err
	}
	var answer struct{ Data struct{ Repository known } }
	if e := json.Unmarshal([]byte(out.stdout), &answer); e != nil || answer.Data.Repository.NameWithOwner == "" {
		return known{}, home.Unreached("GitHub's answer about the repository could not be read")
	}
	return answer.Data.Repository, nil
}

// fill makes the issue of an item, with its label, its type and its day, each as the
// repository knows it. What the repository does not have is refused, all of it at once.
func (h *Home) fill(it home.Item, repo known) (newIssue, *home.Error) {
	switch repo.ViewerPermission {
	case "WRITE", "MAINTAIN", "ADMIN":
	case "": // GitHub does not say. Its answer to the last call shows what it left out.
	default:
		return newIssue{}, home.Refuse("gh is signed in as somebody without write access to %s, and GitHub would leave out the issue's type, day and label without a word", repo.NameWithOwner).
			Hint("somebody with write access can send it; or make the issue by hand and record its address with --placed")
	}
	issue := newIssue{Title: oneLine(it.Title), Body: body(it)}
	var lacks, hints []string
	if h.Label != "" {
		for _, l := range append(repo.Labels.Nodes, repo.Label) {
			if strings.EqualFold(l.Name, h.Label) {
				issue.Labels = []string{l.Name}
			}
		}
		if issue.Labels == nil {
			lacks = append(lacks, `no label "`+h.Label+`"`)
			hints = append(hints, "make the label in the repository, or take `label` out of the rules file")
		}
	}
	if h.Type != "" {
		var types []string
		for _, t := range repo.IssueTypes.Nodes {
			if !t.IsEnabled {
				continue
			}
			types = append(types, oneLine(t.Name))
			if strings.EqualFold(t.Name, h.Type) {
				issue.Type = t.Name
			}
		}
		if issue.Type == "" {
			lacks = append(lacks, `no issue type "`+h.Type+`"`)
			hint := "take `type` out of the rules file, or have a person add it " + whereToAdd
			if len(types) > 0 {
				hint = "its issue types are " + strings.Join(types, ", ") + ": change `type` in the rules file, or have a person add it " + whereToAdd
			}
			hints = append(hints, hint)
		}
	}
	if h.LookAgain > 0 {
		for _, f := range repo.IssueFields.Nodes {
			if strings.EqualFold(f.Name, DayField) && f.FullDatabaseID != "" {
				day := it.Date.UTC().AddDate(0, 0, h.LookAgain).Format(time.DateOnly)
				issue.Fields = []fieldValue{{ID: f.FullDatabaseID, Value: day}}
			}
		}
		if issue.Fields == nil {
			lacks = append(lacks, `no date field "`+DayField+`"`)
			hints = append(hints, "take `look_again` out of the rules file, or have a person add a field of that name that holds a date "+whereToAdd)
		}
	}
	if len(lacks) > 0 {
		e := home.Refuse("the repository has %s", strings.Join(lacks, " and "))
		e.Hints = hints
		return newIssue{}, e
	}
	return issue, nil
}

var (
	sortedOn = regexp.MustCompile(` · sorted \d{4}-\d{2}-\d{2} · `)
	altered  = regexp.MustCompile(`\\?(?:\^.|\p{Cc})|\\u00[0-9a-fA-F]{2}`)
)

// apart takes the text of an issue (body) apart, to compare it: what was noted, and the last
// line with the owner and the kind. The day stays out of it, because it is another one when
// the same item is sent again later.
func apart(text string) (noted, line string) {
	i := strings.LastIndex(text, "\nOwner: ")
	if i < 0 {
		return words(text), ""
	}
	line, _, _ = strings.Cut(text[i+1:], "\n")
	return words(text[:i]), words(sortedOn.ReplaceAllString(line, " · "))
}

// words is a text without what can change on its way to GitHub and back. gh prints a control
// character of an answer as ^[ or the like, also where the text only spells one out, as in
// \u001b.
func words(text string) string { return oneLine(altered.ReplaceAllString(text, " ")) }

// call runs `gh` once for an issue with a type or a day and says what a failure means. `gh
// api` tells more than `gh issue create`: the status of GitHub's answer, as in "gh: Validation
// Failed (HTTP 422)", and the answer itself, which says what was wrong with which part.
func (p program) call(ctx context.Context, stdin string, args ...string) (output, *home.Error) {
	out := p.run(ctx, stdin, args...)
	if out.failed == nil {
		return out, out.cut
	}
	stderr := strings.TrimPrefix(out.stderr, "gh: ")
	said := firstLine(stderr)
	if why := details(out.stdout); why != "" && !strings.Contains(said, why) {
		said += ": " + why
	}
	switch {
	case contains(stderr, "HTTP 410"):
		return out, home.Refuse("the repository does not take issues: %s", said)
	case contains(stderr, "HTTP 403") && contains(stderr, "archived"):
		return out, home.Refuse("the repository is archived: %s", said)
	case contains(stderr, "HTTP 400", "HTTP 422"):
		return out, home.Refuse("GitHub did not take the issue: %s", said)
	case contains(stderr, "doesn't exist on type"):
		return out, home.Refuse("this GitHub server knows no types or no fields of an issue: %s", said).
			Hint("take `type` and `look_again` out of the rules file")
	}
	return out, failure(out.failed, stderr, "")
}

// details is what GitHub's answer to a failed call says beyond its one-line message: what was
// wrong with which part, such as "title is too long (maximum is 256 characters)".
func details(answer string) string {
	var said struct {
		Errors []struct{ Message, Field, Code string }
	}
	if json.Unmarshal([]byte(answer), &said) != nil {
		return ""
	}
	var parts []string
	for _, e := range said.Errors {
		part := oneLine(e.Message)
		if part == "" {
			part = oneLine(e.Field + " " + e.Code)
		}
		if part != "" {
			parts = append(parts, part)
		}
	}
	return firstLine(strings.Join(parts, "; "))
}

var status = regexp.MustCompile(`HTTP (\d)\d\d\b`)

// answerLost says whether a call that failed may have made the issue all the same. It did
// not when GitHub answered that it turned the issue down, or when gh found no way to
// GitHub. Everything else leaves it open: a server in trouble, or a line that was cut.
func answerLost(stderr string) bool {
	if m := status.FindStringSubmatch(stderr); m != nil {
		return m[1] == "5"
	}
	return !contains(strings.ToLower(stderr), "error connecting to", "dial tcp", "gh auth login")
}
