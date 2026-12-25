package github

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/home"
	"github.com/ostrenkiy/bycatch/internal/home/hometest"
)

// An issue with a type and a day (issue 29). It takes three calls of `gh`, and the
// stand-in answers each as the real one does. The texts are what gh 2.93.0 printed on
// 2026-12-24: for calls that read, what GitHub itself said, and for the call that makes
// the issue, what a server on the same machine said as GitHub's documentation has it.

// repository is what the stand-in's GitHub says about the repository the test is in.
type repository struct {
	Host       string            // the server it is on
	Name       string            // its owner and name
	Before     string            // what the remote still calls it, when it was renamed since
	Permission string            // what the person may do there
	Types      []string          // the types of its issues
	Off        []string          // types that are switched off
	Dates      map[string]string // the numbers of its date fields, by name
	Texts      []string          // fields that hold text and no date
	Labels     []string
	Closed     []int         // the issues that are closed
	Newer      int           // how many issues other people have made since
	Leaves     bool          // it leaves out a new issue's type, day and label, whatever the person may do
	NoGraphQL  bool          // it turns every question in GraphQL down, as Claude's cloud does
	Terse      bool          // its answer about a new issue does not mention fields
	Slow       time.Duration // how long it takes over each question and each issue
	Ahead      time.Duration // how far its clock is ahead of this machine's
}

// writes says whether the person has write access. GitHub's documentation: only then can they
// give a new issue a type or a label, and without it both are silently dropped.
func (r repository) writes() bool {
	return r.Permission == "WRITE" || r.Permission == "MAINTAIN" || r.Permission == "ADMIN"
}

// answer is what the stand-in says at one of the calls in place of its own answer.
type answer struct {
	At     string // the call: browse, graphql, rest or issues
	Stdout string
	Stderr string
	Exit   int
	Made   bool          // the call does its work all the same: only its answer goes wrong
	Wait   time.Duration // how long it takes to say anything
}

const standinAnswer = "GH_STANDIN_ANSWER" // an answer, as JSON

func newTypedWorld(t *testing.T, mode string) *world {
	t.Helper()
	w := newWorld(t, mode)
	w.home.Type, w.home.LookAgain = "Idea", 30
	return w
}

// set changes what the stand-in's GitHub says about the repository.
func (w *world) set(change func(*repository)) {
	w.t.Helper()
	r := repository{
		Host: "github.com", Name: "example/repo", Permission: "WRITE",
		Types: []string{"Task", "Bug", "Feature", "Idea"}, Off: []string{"Epic"},
		Dates: map[string]string{"Target date": "4711", "Look again on": "51875199"}, Texts: []string{"Customer"},
		Labels: []string{"bug", "triage", "triage later"},
	}
	change(&r)
	data, err := json.Marshal(r)
	if err != nil {
		w.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(w.state, "repository"), data, 0o644); err != nil {
		w.t.Fatal(err)
	}
}

// says makes the stand-in answer one of its calls that way; a nil answer ends that.
func (w *world) says(a *answer) {
	w.t.Helper()
	if a == nil {
		w.t.Setenv(standinAnswer, "")
		return
	}
	data, err := json.Marshal(a)
	if err != nil {
		w.t.Fatal(err)
	}
	w.t.Setenv(standinAnswer, string(data))
}

// standinTyped is the stand-in for the calls that make an issue with a type or a day.
func standinTyped(state string, args []string) int {
	step := args[0]
	if step == "api" {
		switch {
		case args[1] == "graphql":
			step = "graphql"
		case slices.Contains(args, "POST"):
			step = "issues"
		default:
			step = "rest"
		}
	}
	work := func() (string, string, int) {
		var r repository
		data, err := os.ReadFile(filepath.Join(state, "repository"))
		if err == nil {
			err = json.Unmarshal(data, &r)
		}
		if err != nil {
			return "", err.Error(), 1
		}
		switch step {
		case "browse":
			return r.browse(args)
		case "graphql":
			if r.NoGraphQL {
				// As gh 2.89.0 said it in a cloud session on 2026-12-24. The middle stands for a
				// few hundred characters about pull requests.
				said := "GitHub GraphQL is not available from Claude Code sessions; use the REST API (gh api repos/{owner}/{repo}/...). " + strings.Repeat("For a pull request, use another call. ", 12)
				return `{"message":"` + said + `"}`, "gh: " + said + " (HTTP 403)\n", 1
			}
			return r.graphql(state, args)
		case "rest":
			return r.rest(state, args)
		default:
			return r.make(state, args)
		}
	}

	var a answer
	if set := os.Getenv(standinAnswer); set != "" {
		if err := json.Unmarshal([]byte(set), &a); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
	}
	if a.At != step {
		stdout, stderr, code := work()
		if args[0] == "api" {
			stdout = printed(stdout)
		}
		fmt.Print(stdout)
		fmt.Fprint(os.Stderr, stderr)
		return code
	}
	if a.Made {
		if _, stderr, code := work(); code != 0 {
			fmt.Fprint(os.Stderr, "the stand-in was to make the issue: "+stderr)
			return code
		}
	}
	time.Sleep(a.Wait)
	fmt.Print(a.Stdout)
	fmt.Fprint(os.Stderr, a.Stderr)
	return a.Exit
}

// printed is an answer of GitHub as gh prints it. It writes a control character as ^[ and the
// like, also where the text only spells one out as \u001b, so that none reaches a terminal
// (the table is that of package asciisanitizer of go-gh 2.13.0). And it colours JSON where
// that is forced, whatever NO_COLOR says.
func printed(answer string) string {
	answer = escaped.ReplaceAllStringFunc(answer, func(found string) string {
		slashes, code := found[:len(found)-5], found[len(found)-2:]
		n, _ := strconv.ParseUint(code, 16, 8)
		if len(slashes)%2 == 1 {
			slashes = slashes[1:] // the last one belongs to the character; in a text that spells it out it stays
		}
		caret := "^" + string(rune(n%32+'@'))
		return slashes + strings.ReplaceAll(caret, `\`, `\\`)
	})
	if force := os.Getenv("CLICOLOR_FORCE"); force != "" && force != "0" {
		answer = "\x1b[1;38m" + answer + "\x1b[m"
	}
	return answer
}

var escaped = regexp.MustCompile(`\\+u00(?:0[0-8cCeEfF]|1[0-9a-fA-F]|[89][0-9a-fA-F])`)

// What gh 2.93.0 made of a text in an answer, tried on 2026-12-24: on the left what was sent,
// on the right what came back. The stand-in does the same, and to shown the two are one text.
func TestATextComesBackAsGhShowsIt(t *testing.T) {
	for sent, back := range map[string]string{
		`a \u001b[31m b`: `a \^[[31m b`,
		`a \u001B[0m b`:  `a \^[[0m b`,
		`a \\u001b b`:    `a \\^[ b`,
		`a \u001c, b`:    `a \^\, b`,
		`a \u000a b`:     `a \u000a b`,
		"raw \x1b b":     "raw ^[ b",
		"raw \x1c b":     `raw ^\ b`,
		"raw \x7f b":     "raw \x7f b",
		"raw \u009b b":   "raw ^[ b",
		"raw \u0085 b":   "raw ^E b",
	} {
		// The stand-in works on the answer, where GitHub writes these characters as escapes.
		answer, err := json.Marshal(sent)
		if err != nil {
			t.Fatal(err)
		}
		answer = []byte(strings.NewReplacer("\u009b", `\u009b`, "\u0085", `\u0085`).Replace(string(answer)))
		var got string
		if err := json.Unmarshal([]byte(printed(string(answer))), &got); err != nil || got != back {
			t.Errorf("the stand-in makes %q of %q (%v), and gh made %q", got, sent, err, back)
		}
		if shown(sent) != shown(back) {
			t.Errorf("%q went out and %q came back: they are shown as %q and %q", sent, back, shown(sent), shown(back))
		}
	}
	// GitHub writes these two in a short form that gh leaves alone.
	for _, text := range []string{"raw \b b", "raw \f b"} {
		if shown(text) == shown("raw b") {
			t.Errorf("%q is shown without its odd character: %q", text, shown(text))
		}
	}
}

// browse is `gh browse --no-browser`: the address of the repository gh takes this
// directory for.
func (r repository) browse(args []string) (stdout, stderr string, code int) {
	if !slices.Equal(args, []string{"browse", "--no-browser"}) {
		return "", "the stand-in would open a browser: " + strings.Join(args, " "), 1
	}
	return "https://" + r.Host + "/" + r.remote() + "\n", "", 0
}

func (r repository) remote() string {
	if r.Before != "" {
		return r.Before
	}
	return r.Name
}

// flags reads the arguments of `gh api` after the first n: the flags the stand-in knows,
// and what is no flag.
func flags(args []string, n int) (values map[string]string, rest []string, err error) {
	values = map[string]string{"--hostname": "github.com"} // where the real one goes when nobody says
	for i := n; i < len(args); i++ {
		switch a := args[i]; a {
		case "--hostname", "--method", "--input", "-f":
			if i++; i == len(args) {
				return nil, nil, fmt.Errorf("%s has no value", a)
			}
			if a != "-f" {
				values[a] = args[i]
				continue
			}
			key, value, ok := strings.Cut(args[i], "=")
			if !ok {
				return nil, nil, fmt.Errorf("field %q has no value", args[i])
			}
			values[key] = value
		default:
			if strings.HasPrefix(a, "-") {
				return nil, nil, fmt.Errorf("unknown flag: %s", a)
			}
			rest = append(rest, a)
		}
	}
	return values, rest, nil
}

// graphql is `gh api graphql` for the one question the adapter has. It answers the parts
// that are asked for and no others, so an adapter that forgets to ask finds nothing.
func (r repository) graphql(state string, args []string) (stdout, stderr string, code int) {
	in, rest, err := flags(args, 2)
	if err != nil || len(rest) > 0 {
		return "", fmt.Sprintf("graphql: %v, %q", err, rest), 1
	}
	asked := in["owner"] + "/" + in["name"]
	if in["--hostname"] != r.Host || (asked != r.Name && asked != r.remote()) {
		said := "Could not resolve to a Repository with the name '" + asked + "'."
		return `{"data":{"repository":null},"errors":[{"type":"NOT_FOUND","path":["repository"],"message":"` + said + `"}]}`, "gh: " + said + "\n", 1
	}
	time.Sleep(r.Slow)
	type object = map[string]any
	nodes := func(list []object) object { return object{"nodes": list} }
	named := func(names []string) object {
		list := []object{}
		for _, name := range names {
			list = append(list, object{"name": name})
		}
		return nodes(list)
	}
	parts := object{}
	aboutTheRepository, aboutItsIssues, _ := strings.Cut(in["query"], " issues(")
	for part, value := range map[string]func() any{
		"nameWithOwner": func() any { return r.Name },
		"viewerPermission": func() any {
			if r.Permission == "" {
				return nil // GitHub does not say
			}
			return r.Permission
		},
		"issueTypes(": func() any {
			list := []object{}
			for _, name := range r.Types {
				list = append(list, object{"name": name, "isEnabled": true})
			}
			for _, name := range r.Off {
				list = append(list, object{"name": name, "isEnabled": false})
			}
			return nodes(list)
		},
		"issueFields(": func() any {
			list := []object{}
			for name, number := range r.Dates {
				field := object{"name": name, "fullDatabaseId": number}
				if number == "" {
					field["fullDatabaseId"] = nil // the schema of GitHub allows that
				}
				list = append(list, field)
			}
			for range r.Texts {
				list = append(list, object{}) // a field that is no date has nothing the question asks for
			}
			return nodes(list)
		},
		// Of the two ways to ask for a label the first tells upper and lower case apart, and
		// the second finds whatever looks like it.
		"label(": func() any {
			if slices.Contains(r.Labels, in["label"]) {
				return object{"name": in["label"]}
			}
			return nil
		},
		"labels(": func() any {
			list := []object{}
			for _, name := range r.Labels {
				if strings.Contains(strings.ToLower(name), strings.ToLower(in["label"])) {
					list = append([]object{{"name": name}}, list...)
				}
			}
			return nodes(list)
		},
	} {
		if regexp.MustCompile(`\b` + regexp.QuoteMeta(part)).MatchString(aboutTheRepository) {
			parts[strings.TrimSuffix(part, "(")] = value()
		}
	}
	if aboutItsIssues != "" {
		var most int
		if _, err := fmt.Sscanf(aboutItsIssues, "first: %d, orderBy: {field: CREATED_AT, direction: DESC}", &most); err != nil {
			return "", "the stand-in lists the newest issues only: " + aboutItsIssues, 1
		}
		all, err := standinIssues(state)
		if err != nil {
			return "", err.Error(), 1
		}
		list := []object{}
		for n := range r.Newer {
			list = append(list, object{
				"title": "Something else", "body": "Nothing to do with it.\n", "createdAt": time.Now().UTC().Format(time.RFC3339),
				"url": fmt.Sprintf("https://%s/%s/issues/%d", r.Host, r.Name, 1000+n),
			})
		}
		for n := len(all); n > 0; n-- {
			if slices.Contains(r.Closed, n) && strings.Contains(aboutItsIssues, "states: OPEN") {
				continue
			}
			made, err := os.Stat(filepath.Join(state, strconv.Itoa(n)))
			if err != nil {
				return "", err.Error(), 1
			}
			is := object{
				"title": all[n-1].title, "body": all[n-1].body, "createdAt": made.ModTime().Add(r.Ahead).UTC().Format(time.RFC3339),
				"url": fmt.Sprintf("https://%s/%s/issues/%d", r.Host, r.Name, n),
			}
			var has typed
			if all[n-1].typed != "" {
				if err := json.Unmarshal([]byte(all[n-1].typed), &has); err != nil {
					return "", err.Error(), 1
				}
			}
			if strings.Contains(aboutItsIssues, "issueType {") {
				is["issueType"] = nil
				if has.Type != "" {
					is["issueType"] = object{"name": has.Type}
				}
			}
			if strings.Contains(aboutItsIssues, "labels(") {
				is["labels"] = named(strings.FieldsFunc(all[n-1].label, func(c rune) bool { return c == ',' }))
			}
			if strings.Contains(aboutItsIssues, "issueFieldValues(") {
				values := []object{{}} // a value that is no date
				for _, f := range has.Fields {
					for name, number := range r.Dates {
						if number == fmt.Sprint(f.ID) {
							values = append(values, object{"field": object{"name": name}})
						}
					}
				}
				is["issueFieldValues"] = nodes(values)
			}
			list = append(list, is)
		}
		parts["issues"] = nodes(list[:min(len(list), most)])
	}
	out, err := json.Marshal(object{"data": object{"repository": parts}})
	if err != nil {
		return "", err.Error(), 1
	}
	return string(out), "", 0
}

// rest is `gh api PATH` for the questions that GraphQL is not there for.
func (r repository) rest(state string, args []string) (stdout, stderr string, code int) {
	in, rest, err := flags(args, 1)
	if err != nil || len(rest) != 1 {
		return "", fmt.Sprintf("the stand-in does not know this call of gh api (%v): %q", err, args), 1
	}
	type object = map[string]any
	missing := func() (string, string, int) {
		return `{"message":"Not Found","documentation_url":"https://docs.github.com/rest","status":"404"}`, "gh: Not Found (HTTP 404)\n", 1
	}
	say := func(v any) (string, string, int) {
		out, err := json.Marshal(v)
		if err != nil {
			return "", err.Error(), 1
		}
		return string(out), "", 0
	}
	path, ok := strings.CutPrefix(rest[0], "repos/"+r.remote())
	if !ok {
		path, ok = strings.CutPrefix(rest[0], "repos/"+r.Name)
	}
	if !ok || in["--hostname"] != r.Host {
		return missing()
	}
	time.Sleep(r.Slow)
	switch {
	case path == "":
		about := object{"full_name": r.Name}
		if r.Permission != "" {
			about["permissions"] = object{"admin": r.Permission == "ADMIN", "maintain": r.Permission == "MAINTAIN" || r.Permission == "ADMIN", "push": r.writes(), "pull": true}
		}
		return say(about)
	case path == "/issue-types":
		if r.Types == nil {
			return missing()
		}
		list := []object{}
		for _, name := range r.Types {
			list = append(list, object{"name": name, "is_enabled": true})
		}
		for _, name := range r.Off {
			list = append(list, object{"name": name, "is_enabled": false})
		}
		return say(list)
	case strings.HasPrefix(path, "/labels/"):
		want, err := url.PathUnescape(strings.TrimPrefix(path, "/labels/"))
		for _, name := range r.Labels {
			if err == nil && strings.EqualFold(name, want) {
				return say(object{"name": name})
			}
		}
		return missing()
	case path == "/issues?state=all&sort=created&direction=desc&per_page=100":
		all, err := standinIssues(state)
		if err != nil {
			return "", err.Error(), 1
		}
		list := []object{}
		for n := range r.Newer {
			list = append(list, object{"title": "Something else", "body": nil, "created_at": time.Now().UTC().Format(time.RFC3339),
				"html_url": fmt.Sprintf("https://%s/%s/pull/%d", r.Host, r.Name, 1000+n), "pull_request": object{}, "type": nil, "labels": []object{}, "issue_field_values": []object{}})
		}
		for n := len(all); n > 0; n-- {
			made, err := os.Stat(filepath.Join(state, strconv.Itoa(n)))
			if err != nil {
				return "", err.Error(), 1
			}
			var has typed
			if all[n-1].typed != "" {
				if err := json.Unmarshal([]byte(all[n-1].typed), &has); err != nil {
					return "", err.Error(), 1
				}
			}
			labels, values := []object{}, []object{{"issue_field_id": 9, "issue_field_name": "Customer", "data_type": "text", "value": "x"}}
			for _, l := range strings.FieldsFunc(all[n-1].label, func(c rune) bool { return c == ',' }) {
				labels = append(labels, object{"name": l})
			}
			for _, f := range has.Fields {
				for name, number := range r.Dates {
					if number == fmt.Sprint(f.ID) {
						values = append(values, object{"issue_field_id": f.ID, "issue_field_name": name, "data_type": "date", "value": f.Value})
					}
				}
			}
			is := object{"title": all[n-1].title, "body": all[n-1].body, "created_at": made.ModTime().Add(r.Ahead).UTC().Format(time.RFC3339),
				"html_url": fmt.Sprintf("https://%s/%s/issues/%d", r.Host, r.Name, n), "type": nil, "labels": labels, "issue_field_values": values}
			if has.Type != "" {
				is["type"] = object{"name": has.Type}
			}
			list = append(list, is)
		}
		return say(list[:min(len(list), 100)])
	}
	return missing()
}

// typed is what an issue has besides its text and its label.
type typed struct {
	Type   string `json:"type,omitempty"`
	Fields []struct {
		ID    int64  `json:"field_id"`
		Value string `json:"value"`
	} `json:"issue_field_values,omitempty"`
}

// make is `gh api --method POST repos/OWNER/NAME/issues`, with the issue on stdin.
func (r repository) make(state string, args []string) (stdout, stderr string, code int) {
	in, rest, err := flags(args, 1)
	if err != nil || len(rest) != 1 || in["--method"] != "POST" || in["--input"] != "-" {
		return "", fmt.Sprintf("the stand-in does not know this call of gh api (%v): %q", err, args), 1
	}
	if in["--hostname"] != r.Host || rest[0] != "repos/"+r.Name+"/issues" {
		return `{"message":"Not Found","documentation_url":"https://docs.github.com/rest","status":"404"}`, "gh: Not Found (HTTP 404)\n", 1
	}
	var issue struct {
		Title  string   `json:"title"`
		Body   string   `json:"body"`
		Labels []string `json:"labels"`
		typed
	}
	dec := json.NewDecoder(os.Stdin)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&issue); err != nil {
		return "", "gh: Problems parsing JSON (HTTP 400): " + err.Error() + "\n", 1
	}
	if _, err := io.Copy(io.Discard, os.Stdin); err != nil || issue.Title == "" {
		return "", "gh: Invalid request (HTTP 422)\n", 1
	}
	time.Sleep(r.Slow)
	if !r.writes() || r.Leaves {
		issue.typed, issue.Labels = typed{}, nil
	}
	extra, err := json.Marshal(issue.typed)
	if err != nil {
		return "", err.Error(), 1
	}
	n, err := standinMake(state, issue.Title, issue.Body, strings.Join(issue.Labels, ","), string(extra))
	if err != nil {
		return "", err.Error(), 1
	}
	type object = map[string]any
	labels, values := []object{}, []object{}
	for _, name := range issue.Labels {
		labels = append(labels, object{"name": name, "color": "ededed"})
	}
	for _, f := range issue.Fields {
		values = append(values, object{"issue_field_id": f.ID, "data_type": "date", "value": f.Value})
	}
	is := object{
		"url": fmt.Sprintf("https://api.%s/repos/%s/issues/%d", r.Host, r.Name, n), "html_url": fmt.Sprintf("https://%s/%s/issues/%d", r.Host, r.Name, n),
		"number": n, "title": issue.Title, "body": issue.Body, "type": nil, "labels": labels, "issue_field_values": values,
	}
	if issue.Type != "" {
		is["type"] = object{"name": issue.Type, "is_enabled": true}
	}
	if r.Terse {
		delete(is, "issue_field_values")
	}
	out, err := json.Marshal(is)
	if err != nil {
		return "", err.Error(), 1
	}
	return string(out), "", 0
}

func idea() home.Item {
	return home.Item{
		Kind: "idea", Title: "Show the buffer in the status line", Why: "Nobody looks at it between two briefs.\nA number would do.",
		Owner: "ana", Noted: time.Now().Add(-time.Minute), Date: hometest.Day,
	}
}

// made says which of the calls so far was to make an issue.
func (w *world) made() int {
	n := 0
	for _, args := range w.calls() {
		if slices.Contains(args, "POST") || slices.Contains(args, "create") {
			n++
		}
	}
	return n
}

func hints(err error) string {
	if err == nil {
		return ""
	}
	return strings.Join(home.AsError(err).Hints, "\n")
}

// mayBeMade is how a hint says that GitHub may have made the issue although the send failed.
const mayBeMade = "may have made the issue"

func TestATypedIssueHoldsToTheContract(t *testing.T) {
	worlds := map[home.Home]*world{}
	start := func(mode string) func(t *testing.T) home.Home {
		return func(t *testing.T) home.Home {
			w := newTypedWorld(t, mode)
			worlds[w.home] = w
			return w.home
		}
	}
	hometest.Run(t, hometest.Subject{
		Together: Adapter.Together,
		New:      start("ok"),
		Item:     idea,
		Read: func(t *testing.T, h home.Home, p home.Pointer) string {
			is := worlds[h].at(p)
			return is.title + "\n" + is.body
		},
		Entries:     func(t *testing.T, h home.Home) int { return len(worlds[h].issues()) },
		Unreachable: start("offline"),
	})
}

// "With `type = "Idea"` in the rules file, a sent idea is an issue of that type", and it
// "has a day in `Look again on`".
func TestAnIssueWithATypeAndADay(t *testing.T) {
	w := newTypedWorld(t, "ok")
	w.home.Label = "triage"
	p, err := w.home.Send(ctx, idea())
	if err != nil {
		t.Fatal(err)
	}
	got := w.at(p)
	// 30 days after the day of the item, which is 2026-12-22.
	if want := `{"type":"Idea","issue_field_values":[{"field_id":51875199,"value":"2027-01-21"}]}`; got.typed != want || got.label != "triage" {
		t.Errorf("the issue has %s and the label %q, want %s and triage", got.typed, got.label, want)
	}
	if a, b := got.cwd, w.home.Dir; !sameDir(a, b) {
		t.Errorf("gh ran in %s, want the repository %s", a, b)
	}

	// Its title and its text are those of an issue without a type.
	plain := newWorld(t, "ok")
	if p, err = plain.home.Send(ctx, idea()); err != nil {
		t.Fatal(err)
	}
	if other := plain.at(p); got.title != other.title || got.body != other.body {
		t.Errorf("with a type the issue says\n%q\n%q\nand without\n%q\n%q", got.title, got.body, other.title, other.body)
	}
}

// Each of the two works without the other.
func TestATypeAloneAndADayAlone(t *testing.T) {
	w := newTypedWorld(t, "ok")
	w.home.LookAgain = 0
	p, err := w.home.Send(ctx, idea())
	if err != nil {
		t.Fatal(err)
	}
	if got := w.at(p); got.typed != `{"type":"Idea"}` || got.label != "" {
		t.Errorf("a type alone: %+v", got)
	}
	w = newTypedWorld(t, "ok")
	w.home.Type = ""
	if p, err = w.home.Send(ctx, idea()); err != nil {
		t.Fatal(err)
	}
	if got := w.at(p); got.typed != `{"issue_field_values":[{"field_id":51875199,"value":"2027-01-21"}]}` {
		t.Errorf("a day alone: %+v", got)
	}
}

// An issue without a type and a day goes the same way as one with them, so that a lost answer
// makes no second one either, and somebody without write access can still make it.
func TestAPlainIssueGoesTheSameWay(t *testing.T) {
	w := newWorld(t, "ok")
	w.set(func(r *repository) { r.Permission = "READ" })
	p, err := w.home.Send(ctx, idea())
	if err != nil {
		t.Fatal(err)
	}
	if got := w.at(p); got.title != "Show the buffer in the status line" || got.label != "" || got.typed != "{}" {
		t.Errorf("the issue: %+v", got)
	}
	if n := len(w.calls()); n != 3 {
		t.Errorf("gh ran %d times, want 3", n)
	}
	// A label is left out without a word there, so it is refused first.
	w.home.Label = "triage"
	if _, err := w.home.Send(ctx, task()); !home.IsRefused(err) || !strings.Contains(err.Error(), "without write access") {
		t.Errorf("a label without the right to give one: %v", err)
	}

	for name, how := range lost {
		w := newWorld(t, "ok")
		w.sendLosing(task(), how)
		if p, err := w.home.Send(ctx, task()); err != nil || w.made() != 1 {
			t.Errorf("%s: the next send came to %q, %v, and there are %d issues", name, p, err, w.made())
		}
	}
}

// Claude's cloud lets nobody ask GitHub in GraphQL. The same questions go out over REST then,
// and everything holds as before.
func TestWhereGraphQLIsRefused(t *testing.T) {
	cloud := func(t *testing.T) *world {
		w := newTypedWorld(t, "ok")
		w.set(func(r *repository) { r.NoGraphQL = true })
		return w
	}
	t.Run("a plain issue", func(t *testing.T) {
		w := cloud(t)
		w.home.Type, w.home.LookAgain = "", 0
		if _, err := w.home.Send(ctx, task()); err != nil || w.made() != 1 {
			t.Errorf("%v, %d issues", err, w.made())
		}
	})
	t.Run("a type and a label, in any case", func(t *testing.T) {
		w := cloud(t)
		w.home.Type, w.home.Label, w.home.LookAgain = "idea", "TRIAGE later", 0
		p, err := w.home.Send(ctx, idea())
		if err != nil {
			t.Fatal(err)
		}
		if got := w.at(p); got.label != "triage later" || got.typed != `{"type":"Idea"}` {
			t.Errorf("the issue: %+v", got)
		}
	})
	t.Run("what is missing is refused first", func(t *testing.T) {
		w := cloud(t)
		w.home.Type, w.home.Label, w.home.LookAgain = "Epic", "nope", 0
		_, err := w.home.Send(ctx, idea())
		if !home.IsRefused(err) || !strings.Contains(err.Error(), `no label "nope" and no issue type "Epic"`) || w.made() != 0 {
			t.Errorf("%v, %d issues", err, w.made())
		}
	})
	t.Run("without write access", func(t *testing.T) {
		w := cloud(t)
		w.set(func(r *repository) { r.NoGraphQL, r.Permission = true, "READ" })
		if _, err := w.home.Send(ctx, idea()); !home.IsRefused(err) || !strings.Contains(err.Error(), "without write access") {
			t.Errorf("%v", err)
		}
	})
	// Rules that a person has for every repository name none of them, so somebody else's gets no issue.
	t.Run("a repository of somebody else, by one's own rules", func(t *testing.T) {
		for _, graphQL := range []bool{true, false} {
			w := cloud(t)
			w.home.Type, w.home.LookAgain, w.home.OwnOnly = "", 0, true
			w.set(func(r *repository) { r.NoGraphQL, r.Permission = !graphQL, "READ" })
			if _, err := w.home.Send(ctx, idea()); !home.IsRefused(err) || !strings.Contains(hints(err), "stays in the inbox") || w.made() != 0 {
				t.Errorf("GraphQL %v: %v, %d issues", graphQL, err, w.made())
			}
			w.set(func(r *repository) { r.NoGraphQL = !graphQL })
			if _, err := w.home.Send(ctx, idea()); err != nil || w.made() != 1 {
				t.Errorf("GraphQL %v, in one's own: %v, %d issues", graphQL, err, w.made())
			}
		}
	})
	// The number of a field is told only by an issue that uses it.
	t.Run("a day", func(t *testing.T) {
		w := cloud(t)
		_, err := w.home.Send(ctx, idea())
		if !home.IsUnreachable(err) || !strings.Contains(err.Error(), `"Look again on"`) || !strings.Contains(hints(err), "outside the cloud") || w.made() != 0 {
			t.Fatalf("with no issue that has a day: %v\n%s", err, hints(err))
		}
		w.set(func(*repository) {})
		first := idea()
		first.Title = "Another idea"
		if _, err := w.home.Send(ctx, first); err != nil {
			t.Fatal(err)
		}
		w.set(func(r *repository) { r.NoGraphQL = true })
		p, err := w.home.Send(ctx, idea())
		if err != nil {
			t.Fatal(err)
		}
		if got := w.at(p); !strings.Contains(got.typed, "51875199") {
			t.Errorf("the issue has no day: %+v", got)
		}
	})
	t.Run("a lost answer makes no second issue", func(t *testing.T) {
		for name, how := range lost {
			w := cloud(t)
			w.home.LookAgain = 0
			w.sendLosing(idea(), how)
			if p, err := w.home.Send(ctx, idea()); err != nil || w.made() != 1 {
				t.Errorf("%s: the next send came to %q, %v, and there are %d issues", name, p, err, w.made())
			}
		}
	})
	t.Run("a question that fails", func(t *testing.T) {
		w := cloud(t)
		w.says(&answer{At: "rest", Stderr: "gh: HTTP 502\n", Exit: 1})
		if _, err := w.home.Send(ctx, idea()); !home.IsUnreachable(err) || strings.Contains(hints(err), mayBeMade) {
			t.Errorf("%v\n%s", err, hints(err))
		}
	})
}

// A name is taken in any case and goes out as the
// repository writes it: GitHub does not say what it does with another spelling.
func TestATypeAndALabelAreTakenInAnyCase(t *testing.T) {
	w := newTypedWorld(t, "ok")
	w.home.Type, w.home.Label, w.home.LookAgain = "idea", "TRIAGE", 0
	p, err := w.home.Send(ctx, idea())
	if err != nil {
		t.Fatal(err)
	}
	if got := w.at(p); got.typed != `{"type":"Idea"}` || got.label != "triage" {
		t.Errorf("the issue: %+v", got)
	}
}

// "A type that the repository does not have is refused before an issue is made. Sending
// again never makes a second one."
func TestWhatTheRepositoryLacksIsRefusedFirst(t *testing.T) {
	none := func(*Home) {}
	for name, tc := range map[string]struct {
		home func(*Home)
		repo func(*repository)
		says string
		hint string
	}{
		"a type that is not there": {
			func(h *Home) { h.Type = "Idee" }, func(*repository) {},
			`the repository has no issue type "Idee"`, "its issue types are Task, Bug, Feature, Idea",
		},
		"a type that is switched off": {
			func(h *Home) { h.Type = "Epic" }, func(*repository) {},
			`the repository has no issue type "Epic"`, "under Planning",
		},
		"no types at all": {
			none, func(r *repository) { r.Types, r.Off = nil, nil },
			`the repository has no issue type "Idea"`, "under Planning",
		},
		"no field for the day": {
			none, func(r *repository) { delete(r.Dates, "Look again on") },
			`the repository has no date field "Look again on"`, "under Planning",
		},
		"a field of that name that holds text": {
			none, func(r *repository) { r.Dates, r.Texts = nil, []string{"Look again on"} },
			`the repository has no date field "Look again on"`, "under Planning",
		},
		"a field without a number": {
			none, func(r *repository) { r.Dates["Look again on"] = "" },
			`the repository has no date field "Look again on"`, "under Planning",
		},
		"a label that is not there": {
			func(h *Home) { h.Label = "tria" }, func(*repository) {},
			`the repository has no label "tria"`, "make the label",
		},
		"nothing of what is asked for": {
			func(h *Home) { h.Label = "idea" }, func(r *repository) { r.Types, r.Dates = nil, nil },
			`the repository has no label "idea" and no issue type "Idea" and no date field "Look again on"`, "make the label",
		},
		// GitHub would make the issue, leave all of it out and not say so.
		"a person who may only read": {
			none, func(r *repository) { r.Permission = "READ" },
			"gh is signed in as somebody without write access to example/repo", "somebody with write access",
		},
		"a person who may only sort issues": {
			none, func(r *repository) { r.Permission = "TRIAGE" },
			"gh is signed in as somebody without write access to example/repo", "somebody with write access",
		},
		"a person who may only moderate": {
			none, func(r *repository) { r.Permission = "MODERATE" },
			"gh is signed in as somebody without write access to example/repo", "somebody with write access",
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newTypedWorld(t, "ok")
			tc.home(w.home)
			w.set(tc.repo)
			for range 2 {
				p, err := w.home.Send(ctx, idea())
				if p != "" || !home.IsRefused(err) || !strings.HasPrefix(home.AsError(err).Message, tc.says) {
					t.Fatalf("the send came to %q, %v\nwant it refused: %s", p, err, tc.says)
				}
				if !strings.Contains(hints(err), tc.hint) {
					t.Errorf("no hint says %q:\n%s", tc.hint, hints(err))
				}
			}
			if n := w.made(); n != 0 {
				t.Errorf("gh was told %d times to make the issue", n)
			}
			// Once the repository has it, the same item becomes one issue.
			*w.home = Home{Dir: w.home.Dir, Run: w.home.Run, bin: w.home.bin, Type: "Idea", LookAgain: 30}
			w.set(func(*repository) {})
			if _, err := w.home.Send(ctx, idea()); err != nil {
				t.Fatal(err)
			}
			if n := len(w.issues()); n != 1 {
				t.Errorf("%d issues at the end, want 1", n)
			}
		})
	}
}

// Whoever has write access can send, and so can somebody of whom GitHub does not say.
func TestWhoCanSendAnIssueWithAType(t *testing.T) {
	for _, may := range []string{"WRITE", "MAINTAIN", "ADMIN"} {
		w := newTypedWorld(t, "ok")
		w.set(func(r *repository) { r.Permission = may })
		if _, err := w.home.Send(ctx, idea()); err != nil {
			t.Errorf("%s: %v", may, err)
		}
	}
	// Then GitHub's answer shows what became of it.
	w := newTypedWorld(t, "ok")
	w.set(func(r *repository) { r.Permission = "" })
	if _, err := w.home.Send(ctx, idea()); !home.IsRefused(err) || !strings.Contains(err.Error(), "but without") {
		t.Errorf("a permission nobody told, of somebody without write access: %v", err)
	}
}

// lost are the ways in which GitHub makes the issue and its answer does not arrive.
var lost = map[string]answer{
	"a gateway that gives up":   {Stdout: "<html><body>Bad Gateway</body></html>", Stderr: "gh: HTTP 502\n", Exit: 1},
	"a line that is cut":        {Stderr: "Post \"https://api.github.com/repos/example/repo/issues\": EOF\n", Exit: 1},
	"no answer":                 {},
	"an answer without address": {Stdout: `{"number":1,"html_url":null}`},
	"a send that is called off": {Wait: 20 * time.Second},
}

// sendLosing sends an item, loses GitHub's answer in one of those ways, and checks that the
// send failed and that the issue is there.
func (w *world) sendLosing(it home.Item, how answer) {
	w.t.Helper()
	how.At, how.Made = "issues", true
	w.says(&how)
	defer w.says(nil)
	short, cancel := context.WithCancel(ctx)
	defer cancel()
	if how.Wait > 0 {
		go func() { // called off once the issue is there and gh has still said nothing
			for short.Err() == nil && len(w.issues()) == 0 {
				time.Sleep(20 * time.Millisecond)
			}
			cancel()
		}()
	}
	p, err := w.home.Send(short, it)
	if p != "" || !home.IsUnreachable(err) || !strings.Contains(hints(err), mayBeMade) {
		w.t.Fatalf("the send came to %q, %v\n%s\nwant an error that says that the issue may be there", p, err, hints(err))
	}
	if n := len(w.issues()); n != 1 {
		w.t.Fatalf("the stand-in made %d issues, want 1", n)
	}
}

// GitHub can make the issue and its answer can still get lost. Nobody can know then, so the
// next send looks for the issue before it makes one, whatever the way in which it was lost.
func TestALostAnswerMakesNoSecondIssue(t *testing.T) {
	for name, how := range lost {
		t.Run(name, func(t *testing.T) {
			w := newTypedWorld(t, "ok")
			w.sendLosing(idea(), how)
			for range 2 {
				if p, err := w.home.Send(ctx, idea()); err != nil || p != "https://github.com/example/repo/issues/1" {
					t.Errorf("sent again, it came to %q, %v; want the issue that is there", p, err)
				}
			}
			if n := len(w.issues()); n != 1 {
				t.Errorf("%d issues after sending again, want 1", n)
			}
		})
	}
}

// And whatever has happened since.
func TestTheIssueIsFoundAgain(t *testing.T) {
	for name, tc := range map[string]struct {
		item func(*home.Item) // the item, both times
		then func(*home.Item) // the item, when it is sent again
		repo func(*repository)
	}{
		"some days later":             {then: func(it *home.Item) { it.Date = it.Date.AddDate(0, 0, 3) }},
		"noted long before":           {item: func(it *home.Item) { it.Noted = it.Noted.AddDate(0, 0, -20) }},
		"with a clock that is behind": {repo: func(r *repository) { r.Ahead = -30 * time.Minute }},
		"after somebody closed it":    {repo: func(r *repository) { r.Closed = []int{1} }},
		"behind 99 newer ones":        {repo: func(r *repository) { r.Newer = 99 }},
		"with odd characters":         {item: func(it *home.Item) { it.Why = "Größe <b> & \"max\" of 2^10, C:\\temp\\x, 100\u00a0%\ttab — ok" }},
		"with a colour in the text":   {item: func(it *home.Item) { it.Why = "It printed \x1b[31mred\x1b[0m, and a \\\x1b[0m after a slash." }},
		"with a colour spelled out":   {item: func(it *home.Item) { it.Why = `It printed \u001b[31mred\u001B[0m and \\u001b.` }},
		"with an owner line in it": {item: func(it *home.Item) {
			it.Why = "The file says:\nOwner: ben · sorted 2026-01-01 · kind: task\nThat is wrong."
		}},
		"with a way to tell it's done": {item: func(it *home.Item) { it.DoneWhen = "the number is there" }},
	} {
		t.Run(name, func(t *testing.T) {
			w := newTypedWorld(t, "ok")
			it := idea()
			if tc.item != nil {
				tc.item(&it)
			}
			w.sendLosing(it, lost["a line that is cut"])
			if tc.then != nil {
				tc.then(&it)
			}
			if tc.repo != nil {
				w.set(tc.repo)
			}
			if p, err := w.home.Send(ctx, it); err != nil || p != "https://github.com/example/repo/issues/1" {
				t.Errorf("sent again, it came to %q, %v; want the issue that is there", p, err)
			}
			if n := len(w.issues()); n != 1 {
				t.Errorf("%d issues after sending again, want 1", n)
			}
		})
	}
}

// The issue that is there can lack something it is to have now. Then it is not passed off as the
// one that was asked for, and there is still no second one.
func TestAnIssueThatIsThereAndLacksSomething(t *testing.T) {
	const at = "the issue is there, https://github.com/example/repo/issues/1, but without "
	for name, tc := range map[string]struct {
		item  func(*home.Item) // the item, both times
		first func(*Home)      // how it was sent the first time
		then  func(*Home, *home.Item)
		says  string
	}{
		"sent before the keys were switched on": {
			first: func(h *Home) { h.Type, h.LookAgain = "", 0 },
			says:  at + `the type "Idea" and a day in "Look again on"`,
		},
		"sent with another type": {
			first: func(h *Home) { h.Type = "Task" },
			says:  at + `the type "Idea"`,
		},
		"sent without the label": {
			then: func(h *Home, _ *home.Item) { h.Label = "triage" },
			says: at + `the label "triage"`,
		},
		"sent with another owner": {
			then: func(_ *Home, it *home.Item) { it.Owner = "ben" },
			says: at + "this owner, kind and done-when",
		},
		"sent as another kind": {
			then: func(_ *Home, it *home.Item) { it.Kind = "wish" },
			says: at + "this owner, kind and done-when",
		},
		"sent with a way to tell that it is done": {
			then: func(_ *Home, it *home.Item) { it.DoneWhen = "the number is there" },
			says: at + "this owner, kind and done-when",
		},
		"sent with a way to tell that it is done, and a reason that has one": {
			item: func(it *home.Item) { it.Why = "The issue said:\n\n**Done when**\n\nit works\n\nThat was too little." },
			then: func(_ *Home, it *home.Item) { it.DoneWhen = "the number is there" },
			says: at + "this owner, kind and done-when",
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newTypedWorld(t, "ok")
			it, now := idea(), *w.home
			if tc.item != nil {
				tc.item(&it)
			}
			if tc.first != nil {
				tc.first(w.home)
			}
			if _, err := w.home.Send(ctx, it); err != nil {
				t.Fatal(err)
			}
			*w.home = now
			if tc.then != nil {
				tc.then(w.home, &it)
			}
			for range 2 {
				p, err := w.home.Send(ctx, it)
				if p != "" || !home.IsRefused(err) || home.AsError(err).Message != tc.says || !strings.Contains(hints(err), "with --placed") || !strings.Contains(hints(err), "takes this issue and makes no other") {
					t.Errorf("sent again, it came to %q, %v\n%s\nwant it refused: %s", p, err, hints(err), tc.says)
				}
			}
			if n := len(w.issues()); n != 1 {
				t.Errorf("%d issues after sending again, want 1", n)
			}
		})
	}
}

// Two leftovers get an issue each, however alike they are: taking one for the other would lose it.
func TestAnotherLeftoverGetsAnIssueOfItsOwn(t *testing.T) {
	for name, tc := range map[string]struct {
		first, second func(*home.Item)
		repo          func(*repository) // in between
	}{
		"another reason": {second: func(it *home.Item) { it.Why = "It came up again." }},
		"another title":  {second: func(it *home.Item) { it.Title += "?" }},
		"another key": {
			first:  func(it *home.Item) { it.Title = "Handle ^C in the prompt" },
			second: func(it *home.Item) { it.Title = "Handle ^D in the prompt" },
		},
		"another power": {
			first:  func(it *home.Item) { it.Why = "It fails from 2^10 entries on." },
			second: func(it *home.Item) { it.Why = "It fails from 2^20 entries on." },
		},
		"another character spelled out": {
			first:  func(it *home.Item) { it.Why = `It stops at \u001b.` },
			second: func(it *home.Item) { it.Why = `It stops at \u0007.` },
		},
		"the same words, noted again later": {
			second: func(it *home.Item) { it.Noted = time.Now().Add(2 * time.Hour) },
		},
		"the same words, noted again after the first was closed": {
			second: func(it *home.Item) { it.Noted = time.Now().Add(2 * time.Hour) },
			repo:   func(r *repository) { r.Closed = []int{1} },
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newTypedWorld(t, "ok")
			one, two := idea(), idea()
			if tc.first != nil {
				tc.first(&one)
			}
			if _, err := w.home.Send(ctx, one); err != nil {
				t.Fatal(err)
			}
			if tc.repo != nil {
				w.set(tc.repo)
			}
			tc.second(&two)
			if p, err := w.home.Send(ctx, two); err != nil || p != "https://github.com/example/repo/issues/2" {
				t.Errorf("the second item came to %q, %v; want an issue of its own", p, err)
			}
		})
	}
}

// GitHub can leave the type and the day out of a new issue and not say so, for instance when a
// token has fewer rights than its person. Its answer shows it, and nobody is told that all is well.
func TestWhatGitHubLeavesOutIsSaid(t *testing.T) {
	w := newTypedWorld(t, "ok")
	w.home.Label = "triage"
	w.set(func(r *repository) { r.Leaves = true })
	want := `the issue is there, https://github.com/example/repo/issues/1, but without the type "Idea" and a day in "Look again on" and the label "triage"`
	for range 2 { // the second time the issue is found and nothing is made
		p, err := w.home.Send(ctx, idea())
		if p != "" || !home.IsRefused(err) || home.AsError(err).Message != want || !strings.Contains(hints(err), "with --placed") || !strings.Contains(hints(err), "takes this issue and makes no other") {
			t.Errorf("the send came to %q, %v\n%s\nwant it refused: %s", p, err, hints(err), want)
		}
	}
	if n := len(w.issues()); n != 1 {
		t.Errorf("%d issues, want 1", n)
	}

	// Somebody puts it right on GitHub, and the next send takes the issue.
	file := filepath.Join(w.state, "1")
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	right := strings.Replace(string(data), "\n{}\n", `
{"type":"Idea","issue_field_values":[{"field_id":51875199,"value":"2027-02-01"}]}
`, 1)
	if err := os.WriteFile(file, []byte(strings.Replace(right, "\n-----\n\n-----\n", "\n-----\ntriage\n-----\n", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if p, err := w.home.Send(ctx, idea()); err != nil || p != "https://github.com/example/repo/issues/1" {
		t.Errorf("after it was put right, the send came to %q, %v", p, err)
	}

	// An answer that does not mention fields at all is no sign that one is missing.
	w = newTypedWorld(t, "ok")
	w.set(func(r *repository) { r.Terse = true })
	if _, err := w.home.Send(ctx, idea()); err != nil {
		t.Errorf("an answer without a word of fields: %v", err)
	}
}

// Colours that are forced on everything the person runs do not get into what is read here.
func TestForcedColoursDoNotMatter(t *testing.T) {
	w := newTypedWorld(t, "ok")
	t.Setenv("CLICOLOR_FORCE", "1")
	if _, err := w.home.Send(ctx, idea()); err != nil {
		t.Error(err)
	}
}

// The call that makes the issue has the whole time for itself. If it had only what the questions
// left over, it could be cut off while GitHub is still at work, and a send right after that
// would look for the issue too early.
func TestTheLastCallHasATimeOfItsOwn(t *testing.T) {
	w := newTypedWorld(t, "ok")
	w.home.Timeout = 6 * time.Second
	w.set(func(r *repository) { r.Slow = 3500 * time.Millisecond })
	if _, err := w.home.Send(ctx, idea()); err != nil {
		t.Errorf("a question and an issue of 3.5 s each, with 6 s for either: %v", err)
	}
}

// What a failed call means, for each of the three. Only after the last one can there be an
// issue, and only when GitHub's answer does not say that there is none.
func TestWhatAFailedCallMeans(t *testing.T) {
	rest := func(status int, message, errors string) (stdout, stderr string) {
		return fmt.Sprintf(`{"message":%q,"errors":[%s],"documentation_url":"https://docs.github.com/rest","status":"%d"}`, message, errors, status),
			fmt.Sprintf("gh: %s (HTTP %d)\n", message, status)
	}
	at := func(call, stdout, stderr string) answer {
		return answer{At: call, Stdout: stdout, Stderr: stderr, Exit: 1}
	}
	api := func(call string, status int, message, errors string) answer {
		stdout, stderr := rest(status, message, errors)
		return at(call, stdout, stderr)
	}
	for name, tc := range map[string]struct {
		answer answer
		cause  home.Cause
		says   string
		hint   string
		maybe  bool // the issue may have been made
	}{
		"no remote": {
			at("browse", "", "unable to determine base repository: no git remotes found\n"),
			home.Unreachable, "gh finds no GitHub repository for this directory: unable to determine base repository: no git remotes found", "gh repo view", false,
		},
		"no repository there": {
			at("browse", "", "https://github.com/example/repo doesn't exist\n"),
			home.Unreachable, "gh failed (exit 1): https://github.com/example/repo doesn't exist", "", false,
		},
		"no address of the repository": {
			answer{At: "browse", Stdout: "\n"},
			home.Unreachable, "gh did not say which repository this directory belongs to", "gh browse --no-browser", false,
		},
		"a server of before the types": {
			at("graphql", `{"errors":[{"message":"Field 'issueTypes' doesn't exist on type 'Repository'"}]}`, "gh: Field 'issueTypes' doesn't exist on type 'Repository'\n"),
			home.Refused, "this GitHub server knows no types or no fields of an issue: Field 'issueTypes' doesn't exist on type 'Repository'", "out of the rules file", false,
		},
		"an answer nobody can read": {
			answer{At: "graphql", Stdout: "<html>"},
			home.Unreachable, "GitHub's answer about the repository could not be read", "", false,
		},
		"a bad sign-in": {
			api("graphql", 401, "Bad credentials", ""),
			home.Unreachable, "gh is not signed in to GitHub: Bad credentials (HTTP 401)", "gh auth login", false,
		},
		"a gateway that gives up on the question": {
			at("graphql", "", "gh: HTTP 502\n"),
			home.Unreachable, "gh failed (exit 1): HTTP 502", "", false,
		},
		"an issue GitHub turns down": {
			api("issues", 422, "Validation Failed", `{"resource":"Issue","field":"title","code":"custom","message":"title is too long (maximum is 256 characters)"},{"resource":"Issue","field":"type","code":"invalid"}`),
			home.Refused, "GitHub did not take the issue: Validation Failed (HTTP 422): title is too long (maximum is 256 characters); type invalid", "", false,
		},
		"issues switched off": {
			api("issues", 410, "Issues are disabled for this repo", ""),
			home.Refused, "the repository does not take issues: Issues are disabled for this repo (HTTP 410)", "", false,
		},
		"an archived repository": {
			api("issues", 403, "Repository was archived so is read-only.", ""),
			home.Refused, "the repository is archived: Repository was archived so is read-only. (HTTP 403)", "", false,
		},
		"a sign-in without the right": {
			api("issues", 403, "Resource not accessible by personal access token", ""),
			home.Unreachable, "gh failed (exit 1): Resource not accessible by personal access token (HTTP 403)", "", false,
		},
		"too many at once": {
			api("issues", 429, "You have exceeded a secondary rate limit", ""),
			home.Unreachable, "gh failed (exit 1): You have exceeded a secondary rate limit (HTTP 429)", "", false,
		},
		"no way to GitHub": {
			at("issues", "", "error connecting to api.github.com\ncheck your internet connection or https://githubstatus.com\n"),
			home.Unreachable, "gh failed (exit 1): error connecting to api.github.com", "", false,
		},
		"a proxy that refuses": {
			at("issues", "", "Post \"https://api.github.com/repos/example/repo/issues\": proxyconnect tcp: dial tcp 127.0.0.1:9: connection refused\n"),
			home.Unreachable, "gh failed (exit 1): Post", "", false,
		},
		"a repository that was renamed just now": {
			at("issues", `{"message":"Temporary Redirect"}`, "gh: HTTP 307\n"),
			home.Unreachable, "gh failed (exit 1): HTTP 307", "", false,
		},
		"a server in trouble": {
			api("issues", 503, "Service unavailable", ""),
			home.Unreachable, "gh failed (exit 1): Service unavailable (HTTP 503)", "", true,
		},
		"something nobody foresaw": {
			at("issues", "", "something nobody foresaw\n"),
			home.Unreachable, "gh failed (exit 1): something nobody foresaw", "", true,
		},
	} {
		w := newTypedWorld(t, "ok")
		w.says(&tc.answer)
		p, err := w.home.Send(ctx, idea())
		if err == nil || p != "" {
			t.Errorf("%s: the send returned %q, %v", name, p, err)
			continue
		}
		if e := home.AsError(err); e.Cause != tc.cause || !strings.HasPrefix(e.Message, tc.says) {
			t.Errorf("%s: %s: %q\nwant %s: %q…", name, e.Cause, e.Message, tc.cause, tc.says)
		}
		if tc.hint != "" && !strings.Contains(hints(err), tc.hint) {
			t.Errorf("%s: no hint says %q:\n%s", name, tc.hint, hints(err))
		}
		if maybe := strings.Contains(hints(err), mayBeMade); maybe != tc.maybe {
			t.Errorf("%s: the hints say that the issue may be there: %v, want %v:\n%s", name, maybe, tc.maybe, hints(err))
		}
		if n := len(w.issues()); n != 0 {
			t.Errorf("%s: %d issues were made", name, n)
		}
	}
}

// Time that runs out before the last call leaves nothing behind, and nothing says otherwise.
func TestATypedSendThatRunsOutOfTimeEarly(t *testing.T) {
	w := newTypedWorld(t, "slow")
	w.home.Timeout = 300 * time.Millisecond
	_, err := w.home.Send(ctx, idea())
	if !home.IsUnreachable(err) || !strings.Contains(err.Error(), "gh did not answer within 300ms") || strings.Contains(hints(err), mayBeMade) {
		t.Errorf("a gh that hangs at the first call: %v\n%s", err, hints(err))
	}
}

// `gh api` goes to the person's default server unless it is told another. Somebody signed in
// to two would have the leftovers of a company's repository sent to the public one.
func TestTheIssueGoesToTheServerOfTheRepository(t *testing.T) {
	w := newTypedWorld(t, "ok")
	w.set(func(r *repository) { r.Host = "ghe.example.test" })
	p, err := w.home.Send(ctx, idea())
	if err != nil || p != "https://ghe.example.test/example/repo/issues/1" {
		t.Errorf("the send came to %q, %v", p, err)
	}
	for _, args := range w.calls() {
		if args[0] == "api" && !strings.Contains(strings.Join(args, " "), "--hostname ghe.example.test") {
			t.Errorf("a call that does not say which server: %q", args)
		}
	}
}

// A remote can carry the name a repository had before it was renamed. GitHub answers questions
// under the old name. It answers a call that makes something with a redirect, and gh does not
// follow one with what it read from stdin: it says "HTTP 307" and nothing is made.
func TestARepositoryThatWasRenamed(t *testing.T) {
	w := newTypedWorld(t, "ok")
	w.set(func(r *repository) { r.Before = "example/old" })
	p, err := w.home.Send(ctx, idea())
	if err != nil {
		t.Fatal(err)
	}
	if got := w.at(p); got.title != idea().Title {
		t.Errorf("the issue: %+v", got)
	}
}
