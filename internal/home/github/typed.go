package github

import (
	"context"
	"encoding/json"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/home"
)

// DayField is the name of the date field that says on which day somebody looks at an
// issue again. Fields and types belong to the account that owns the repository, so a
// person makes this one there, once.
const DayField = "Look again on"

// clocks is how far the clock of this machine and GitHub's may be apart.
const clocks = time.Hour

// whereToAdd is where a type or a field is made.
const whereToAdd = "in the settings of the account that owns the repository, under Planning"

// create makes an issue, with its label, its type and its day where it is to have them. It
// takes three calls, and only the last of them makes something:
//
//  1. gh says which repository this directory belongs to, and on which server.
//  2. GitHub says whether the repository has the type, the field and the label, what the
//     person may do there, and what its newest issues are.
//  3. One call makes the issue with everything on it.
//
// So what is missing is refused before there is an issue. It can still happen that the issue
// is made and GitHub's answer gets lost. The item stays in the buffer then, and the next send
// finds the issue in the second call and makes no other: it has the item's title and reason,
// and it was made after the item was noted. Not found is an issue whose title or reason
// somebody has changed since, one behind a hundred newer ones, and one that GitHub was still
// making when it was looked for.
func (h *Home) create(ctx context.Context, gh program, it home.Item) (home.Pointer, error) {
	server, repo, err := h.learn(ctx, gh)
	if err != nil {
		return "", err
	}
	issue, err := h.fill(it, repo)
	if err != nil {
		return "", err
	}
	why, told := apart(issue.Body)
	for _, old := range repo.Issues.Nodes {
		if old.CreatedAt.Before(it.Noted.Add(-clocks)) {
			continue // made before the item was noted, so not by an earlier send of it
		}
		if oldWhy, oldTold := apart(old.Body); oldWhy == why && shown(old.Title) == shown(issue.Title) {
			is := onGitHub{url: old.URL, kind: old.IssueType.Name, told: oldTold == told}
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

// learn finds out which repository the directory belongs to, on which server, and what GitHub says
// about it. It makes nothing.
func (h *Home) learn(ctx context.Context, gh program) (server string, repo known, err *home.Error) {
	ctx, cancel := context.WithTimeout(ctx, gh.timeout)
	defer cancel()
	server, owner, name, err := where(ctx, gh)
	if err != nil {
		return "", known{}, err
	}
	repo, err = h.ask(ctx, gh, server, owner, name)
	if err != nil && noGraphQL(err) {
		repo, err = h.askREST(ctx, gh, server, owner, name)
	}
	if err != nil {
		return "", known{}, err
	}
	if h.OwnOnly && !mayChange(repo.ViewerPermission) {
		return "", known{}, home.Refuse("%s is not a repository you can change, and nobody chose it for this project, so no issue was made there", oneLine(repo.NameWithOwner)).
			Hint("the item stays in the inbox. To keep this project's items somewhere else: `%s`", brand.Cmd("setup", "--here", "--tasks", "HOME"))
	}
	return server, repo, nil
}

// Probe implements home.Prober: everything that Send does before it makes the issue.
func (h *Home) Probe(ctx context.Context) (string, error) {
	gh, err := h.program()
	if err != nil {
		return "", err
	}
	_, repo, lacks := h.learn(ctx, gh)
	if lacks == nil {
		_, lacks = h.fill(home.Item{Date: time.Now()}, repo)
	}
	if lacks != nil {
		return "", lacks
	}
	return oneLine(repo.NameWithOwner), nil
}

// mayChange reports whether a permission on GitHub is one of somebody who works on the
// repository. One that GitHub did not name is none.
func mayChange(permission string) bool {
	return slices.Contains([]string{"WRITE", "MAINTAIN", "ADMIN"}, permission)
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
	told   bool // it names the owner, the kind and the done-when it is to have
}

// take returns the address of an issue that is there, unless it lacks something it is to
// have. GitHub leaves a type out without a word when the sign-in may not set one, and an
// issue of an earlier send can have been sent with other rules, or changed since. This error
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
	if !is.told {
		lacks = append(lacks, "this owner, kind and done-when")
	}
	if len(lacks) == 0 {
		return home.Pointer(is.url), nil
	}
	return "", home.Refuse("the issue is there, %s, but without %s", is.url, strings.Join(lacks, " and ")).
		Hint("if it is right as it is, record its address with --placed; if not, a person puts it right on GitHub, and sending again takes this issue and makes no other")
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
	is := onGitHub{url: made.URL, kind: made.Type.Name, told: true}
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
// prints the address, and chooses among several remotes as every command of gh does.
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

type issueType struct {
	Name      string
	IsEnabled bool
}

type dateField struct {
	Name           string
	FullDatabaseID json.Number
}

type fieldOf struct{ Field named }

// oldIssue is an issue that is there already.
type oldIssue struct {
	Title, Body, URL string
	CreatedAt        time.Time
	IssueType        named
	Labels           struct{ Nodes []named }
	IssueFieldValues struct{ Nodes []fieldOf }
}

// known is what GitHub says about the repository: what it is called now, what the person may
// do there, and the parts that were asked for.
type known struct {
	NameWithOwner    string
	ViewerPermission string
	IssueTypes       struct {
		Nodes []issueType
	}
	IssueFields struct {
		Nodes []dateField
	}
	// FieldsInUse says that IssueFields holds only the fields that the newest issues use.
	FieldsInUse bool

	Label  named
	Labels struct{ Nodes []named }
	Issues struct {
		Nodes []oldIssue
	}
}

// ask asks GitHub, in one question, for all that has to be known before the issue is made.
// It only reads. GraphQL is the way to ask: it is one call, and it gives the number of a
// field to whoever may see the field, while REST wants a right for that which a sign-in in gh
// does not have.
func (h *Home) ask(ctx context.Context, gh program, server, owner, name string) (known, *home.Error) {
	args := []string{"api", "graphql", "--hostname", server, "-f", "owner=" + owner, "-f", "name=" + name}
	takes := "$owner: String!, $name: String!"
	of, ofIssues := "nameWithOwner viewerPermission", "title body url createdAt"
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

// noGraphQL reports whether an error is the refusal of whoever stands between gh and GitHub
// to pass GraphQL on. The proxy of Claude's cloud sessions does that, and lets REST through.
func noGraphQL(e *home.Error) bool {
	return strings.Contains(e.Message, "GraphQL is not available")
}

// askREST is ask where GraphQL is refused. It takes a call for each part. What it cannot find
// out is the number of a field that none of the newest issues uses.
func (h *Home) askREST(ctx context.Context, gh program, server, owner, name string) (known, *home.Error) {
	at := "repos/" + owner + "/" + name
	// get reads one part. found is false where GitHub says that there is none.
	get := func(path string, into any) (found bool, err *home.Error) {
		out, err := gh.call(ctx, "", "api", "--hostname", server, at+path)
		if err != nil {
			if out.cut == nil && contains(out.stderr, "HTTP 404") {
				return false, nil
			}
			return false, err
		}
		if json.Unmarshal([]byte(out.stdout), into) != nil {
			return false, home.Unreached("GitHub's answer about the repository could not be read")
		}
		return true, nil
	}

	var about struct {
		FullName    string `json:"full_name"`
		Permissions *struct{ Push, Maintain, Admin bool }
	}
	found, err := get("", &about)
	if err != nil {
		return known{}, err
	}
	if !found || about.FullName == "" {
		return known{}, home.Unreached("GitHub does not show the repository %s/%s to this sign-in", owner, name).
			Hint("a cloud session reaches only the repositories that were added to it")
	}
	repo := known{NameWithOwner: about.FullName, FieldsInUse: true}
	at = "repos/" + about.FullName
	if p := about.Permissions; p != nil {
		repo.ViewerPermission = "READ"
		if p.Push || p.Maintain || p.Admin {
			repo.ViewerPermission = "WRITE"
		}
	}
	if h.Label != "" {
		if _, err := get("/labels/"+url.PathEscape(h.Label), &repo.Label); err != nil {
			return known{}, err
		}
	}
	if h.Type != "" {
		var types []struct {
			Name    string
			Enabled bool `json:"is_enabled"`
		}
		if _, err := get("/issue-types", &types); err != nil {
			return known{}, err
		}
		for _, t := range types {
			repo.IssueTypes.Nodes = append(repo.IssueTypes.Nodes, issueType{t.Name, t.Enabled})
		}
	}
	// Pull requests are among them, and are no issues.
	var newest []struct {
		Title, Body string
		URL         string    `json:"html_url"`
		Created     time.Time `json:"created_at"`
		Type        named
		Labels      []named
		Fields      []struct {
			ID   json.Number `json:"issue_field_id"`
			Name string      `json:"issue_field_name"`
			Data string      `json:"data_type"`
		} `json:"issue_field_values"`
		PullRequest *struct{} `json:"pull_request"`
	}
	if _, err := get("/issues?state=all&sort=created&direction=desc&per_page=100", &newest); err != nil {
		return known{}, err
	}
	for _, is := range newest {
		if is.PullRequest != nil {
			continue
		}
		old := oldIssue{Title: is.Title, Body: is.Body, URL: is.URL, CreatedAt: is.Created, IssueType: is.Type}
		old.Labels.Nodes = is.Labels
		for _, f := range is.Fields {
			if f.Data != "date" {
				continue
			}
			old.IssueFieldValues.Nodes = append(old.IssueFieldValues.Nodes, fieldOf{named{f.Name}})
			repo.IssueFields.Nodes = append(repo.IssueFields.Nodes, dateField{f.Name, f.ID})
		}
		repo.Issues.Nodes = append(repo.Issues.Nodes, old)
	}
	return repo, nil
}

// fill makes the issue of an item, with its label, its type and its day, each as the
// repository knows it. What the repository does not have is refused, all of it at once.
func (h *Home) fill(it home.Item, repo known) (newIssue, *home.Error) {
	extras := h.Type != "" || h.LookAgain > 0 || h.Label != ""
	switch repo.ViewerPermission {
	case "WRITE", "MAINTAIN", "ADMIN":
	case "": // GitHub does not say. Its answer to the last call shows what it left out.
	default:
		if !extras {
			break // whoever may read can make a plain issue
		}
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
		if issue.Fields == nil && repo.FieldsInUse && len(lacks) == 0 {
			return newIssue{}, home.Unreached("GitHub does not say here which number the date field %q has, because none of the repository's 100 newest issues uses it", DayField).
				Hint("send the item from a computer outside the cloud, or have a person give one issue a day in that field; then it can be sent from here too")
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

var sortedOn = regexp.MustCompile(` · sorted \d{4}-\d{2}-\d{2} · `)

// apart takes the text of an issue (body) apart, to compare it: the reason, which a leftover
// has from the start, and what a send was told, the done-when, the owner and the kind. The
// day stays out of it, because it is another one when the item is sent again later.
func apart(text string) (why, told string) {
	i := strings.LastIndex(text, "\nOwner: ")
	if i < 0 {
		return shown(text), ""
	}
	line, _, _ := strings.Cut(text[i+1:], "\n")
	why = text[:i]
	if j := strings.Index(why, "\n**Done when**"); j >= 0 { // the first: a reason can have one of its own
		why, told = why[:j], why[j:]
	}
	return shown(why), shown(told + "\n" + sortedOn.ReplaceAllString(line, " · "))
}

var (
	control = regexp.MustCompile(`[\x00-\x08\x0c\x0e-\x1f\x{80}-\x{9f}]`)
	spelled = regexp.MustCompile(`\\u00[0189][0-9a-fA-F]`)
)

// shown is a text on one line and as gh prints it in an answer. So that none reaches a
// terminal, gh writes a control character as ^[ or the like, also where the text only spells
// one out, as in \u001b. A text that went to GitHub and one that came back are the same when
// they are shown the same.
func shown(text string) string {
	text = spelled.ReplaceAllStringFunc(text, func(s string) string {
		n, _ := strconv.ParseUint(s[4:], 16, 8)
		return `\` + caret(rune(n))
	})
	return oneLine(control.ReplaceAllStringFunc(text, func(s string) string {
		r, _ := utf8.DecodeRuneInString(s)
		return caret(r)
	}))
}

func caret(r rune) string { return "^" + string(r&0x1f+'@') }

// call runs `gh` once and says what a failure means. `gh api` tells the status of GitHub's
// answer, as in "gh: Validation Failed (HTTP 422)", and the answer itself, which says what
// was wrong with which part.
func (p program) call(ctx context.Context, stdin string, args ...string) (output, *home.Error) {
	out := p.run(ctx, stdin, args...)
	if !out.failed() {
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
	return out, failure(out, stderr)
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
