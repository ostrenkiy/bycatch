package github

import (
	"context"
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/ostrenkiy/bycatch/internal/home"
	"github.com/ostrenkiy/bycatch/internal/home/markdown"
)

// The quiet place of an issue is a section at the end of its description. A comment would be
// the other place, and it notifies everybody who follows the issue.

// detailsHeading is the heading of that section.
const detailsHeading = "Details"

// detailTries is how often a detail is written before the issue counts as too busy.
const detailTries = 8

var (
	issueRef = regexp.MustCompile(`^#?(\d{1,9})$`)
	issueAt  = regexp.MustCompile(`^https?://([^/\s]+)/([^/\s]+)/([^/\s]+)/issues/(\d{1,9})(?:[#?]\S*)?$`)

	// careted is a control character as gh shows it in an answer (shown).
	careted = regexp.MustCompile(`\^[@-_]`)
)

// Holds implements home.Quiet: 12, #12 or the address of an issue.
func (h *Home) Holds(under string) bool {
	return issueRef.MatchString(under) || issueAt.MatchString(under)
}

// AddDetail implements home.Quiet. GitHub takes the description of an issue only as a whole,
// and has no way to say "unless somebody changed it since". But it keeps every version, in
// the order they came. So after a write the version before it has to be the one that was
// read. If it is another one, somebody was faster, and what they changed is brought back.
func (h *Home) AddDetail(ctx context.Context, under string, d home.Detail) (home.Added, error) {
	if err := home.Reachable(ctx); err != nil {
		return home.Added{}, err
	}
	gh, err := h.program()
	if err != nil {
		return home.Added{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 2*gh.timeout)
	defer cancel()
	server, owner, name, err := where(ctx, gh)
	if err != nil {
		return home.Added{}, err
	}
	number := ""
	if m := issueRef.FindStringSubmatch(under); m != nil {
		number = m[1]
	}
	at := issueAt.FindStringSubmatch(under)
	if at != nil {
		number = at[4]
	}
	is, err := readIssue(ctx, gh, server, owner, name, number)
	if err != nil {
		return home.Added{}, err
	}
	if at != nil && !strings.EqualFold(at[1], server) ||
		at != nil && !strings.EqualFold(at[2]+"/"+at[3], owner+"/"+name) && !strings.EqualFold(at[2]+"/"+at[3], is.repository) {
		return home.Added{}, home.Refuse("%s is an issue of another repository, and only issues of %s are changed from here", under, is.repository).
			Hint("add the line there with your own tools, and record its address with --placed ADDRESS --detail")
	}
	switch {
	case !is.CanUpdate:
		return home.Added{}, home.Refuse("gh is signed in as somebody who may not change %s", is.URL).
			Hint("somebody who may change it can add the detail; or give it an entry of its own")
	case careted.MatchString(is.Body):
		// It cannot be told whether the issue has the character or the two signs that gh
		// shows for it, and the whole description is written back.
		return home.Added{}, home.Refuse("the description of %s has a sign in it that gh does not show as it is, and writing it back could change it", is.URL).
			Hint("add the line there with your own tools, and record its address with --placed ADDRESS --detail")
	}

	var (
		done   = home.Added{Pointer: home.Pointer(is.URL + "#details"), Under: oneLine(is.Title)}
		want   = []home.Detail{d} // what has to be there in the end: also what others added and this wrote over
		from   = is.Body          // what it is added to
		before = is.Body          // the version that the next one is to follow
		owed   = false            // a change of somebody else was written over, and is not back yet
	)
	fail := func(err *home.Error) (home.Added, error) {
		if owed {
			return home.Added{}, err.Hint("look at the versions of the description of %s on GitHub: a change of somebody else is missing in the latest", is.URL)
		}
		return home.Added{}, err.Hint("the detail may be there all the same: the next try looks for it first")
	}
	for try := 0; ; try++ {
		text := from
		for _, w := range want {
			text, _, _ = markdown.AddDetail(text, detailsHeading, w)
		}
		if same(text, is.Body) {
			return done, nil
		}
		if try == detailTries {
			return fail(home.Unreached("%s is being changed by others all the time", is.URL))
		}
		data, jsonErr := json.Marshal(map[string]string{"body": text})
		if jsonErr != nil {
			return home.Added{}, home.Refuse("the detail cannot be written down for GitHub: %v", jsonErr)
		}
		if _, err := gh.call(ctx, string(data), "api", "--hostname", server, "--method", "PATCH",
			"repos/"+is.repository+"/issues/"+number, "--input", "-"); err != nil {
			return fail(err)
		}
		now, err := readIssue(ctx, gh, server, owner, name, number)
		if err != nil {
			return fail(err)
		}
		is = now
		lost, latest := is.overwritten(text, before)
		read := before
		from, before = is.Body, is.Body
		if lost == nil {
			// Nothing of anybody was written over. Somebody who wrote since may have written
			// over this: the next round sees that.
			owed = false
			continue
		}
		owed = true
		if theirs, all := addedDetails(read, *lost); all {
			want = append(want, theirs...)
		} else if latest {
			from = *lost
		} else {
			return fail(home.Unreached("%s was changed by several people at the same moment", is.URL))
		}
	}
}

// issueNow is an issue as it is, with the latest versions of its description, newest first.
type issueNow struct {
	URL       string
	Title     string
	Body      string
	CanUpdate bool `json:"viewerCanUpdate"`
	Edits     struct {
		Nodes []struct {
			Diff *string // the whole text of that version, whatever the name says
		}
	} `json:"userContentEdits"`

	repository string // what it is called now
}

// overwritten returns the version that a write of text took the place of, where that is not
// the one it was made from, before: somebody's change that nobody has seen. latest says that
// text is the description now. Where GitHub does not say, nothing is taken for overwritten.
func (i issueNow) overwritten(text, before string) (lost *string, latest bool) {
	for n, edit := range i.Edits.Nodes {
		if edit.Diff == nil || !same(*edit.Diff, text) {
			continue
		}
		if n+1 < len(i.Edits.Nodes) {
			if was := i.Edits.Nodes[n+1].Diff; was != nil && !same(*was, before) {
				return was, n == 0
			}
		}
		return nil, n == 0
	}
	return nil, false
}

var detailLine = regexp.MustCompile(`^- (\d{4}-\d{2}-\d{2}) · (.+)$`)

// addedDetails returns the details that a later version of a description has and an earlier one
// has not. all says that the two differ in details alone. One that only the earlier version has
// is no loss here: it is in what was written from that version.
func addedDetails(earlier, later string) (added []home.Detail, all bool) {
	lines := func(s string) []string { return strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") }
	had := map[string]int{}
	for _, l := range lines(earlier) {
		had[strings.TrimSpace(l)]++
	}
	all = true
	for _, l := range lines(later) {
		l = strings.TrimSpace(l)
		if had[l] > 0 {
			had[l]--
			continue
		}
		if m := detailLine.FindStringSubmatch(l); m != nil {
			if day, err := time.Parse(time.DateOnly, m[1]); err == nil {
				added = append(added, home.Detail{Text: m[2], Date: day})
				continue
			}
		}
		all = all && (l == "" || l == "## "+detailsHeading)
	}
	for l, n := range had {
		all = all && (n == 0 || l == "" || l == "## "+detailsHeading || detailLine.MatchString(l))
	}
	return added, all
}

// same says whether two texts are one to GitHub, which may change line endings and the blank
// space at the end.
func same(a, b string) bool {
	return strings.TrimSpace(strings.ReplaceAll(a, "\r\n", "\n")) == strings.TrimSpace(strings.ReplaceAll(b, "\r\n", "\n"))
}

func readIssue(ctx context.Context, gh program, server, owner, name, number string) (issueNow, *home.Error) {
	out, err := gh.call(ctx, "", "api", "graphql", "--hostname", server, "-f", "owner="+owner, "-f", "name="+name, "-F", "number="+number,
		"-f", "query=query($owner: String!, $name: String!, $number: Int!) { repository(owner: $owner, name: $name) { nameWithOwner"+
			" issue(number: $number) { url title body viewerCanUpdate userContentEdits(first: 30) { nodes { diff } } } } }")
	if err != nil {
		if strings.Contains(out.stderr, "Could not resolve to an Issue") {
			return issueNow{}, home.Refuse("%s/%s has no issue %s", owner, name, number).
				Hint("the larger item is an issue, and no pull request: name it by its number or its address")
		}
		if noGraphQL(err) {
			// REST has the description and not its versions. Without them a change that somebody
			// else makes in the same moment would be lost and nobody would know.
			return issueNow{}, home.Refuse("GraphQL is refused here, as in the cloud sessions of Claude, and without it nobody can tell whether a change of somebody else would be written over").
				Hint("add the line to the issue with your own tools, and record its address with --placed ADDRESS --detail")
		}
		return issueNow{}, err
	}
	var answer struct {
		Data struct {
			Repository struct {
				NameWithOwner string
				Issue         *issueNow
			}
		}
	}
	if e := json.Unmarshal([]byte(out.stdout), &answer); e != nil || answer.Data.Repository.Issue == nil || answer.Data.Repository.Issue.URL == "" {
		return issueNow{}, home.Unreached("GitHub's answer about issue %s could not be read", number)
	}
	is := *answer.Data.Repository.Issue
	is.repository = answer.Data.Repository.NameWithOwner
	return is, nil
}

// How many open issues are looked through for one that is similar, and how long that may take.
const (
	entriesMost = 300
	entriesTime = 10 * time.Second
)

// Most is where Entries stops. Whoever counts what is there has to know.
func (h *Home) Most() int { return entriesMost }

// Entries implements home.Reader: the open issues, newest first.
func (h *Home) Entries(ctx context.Context) ([]home.Entry, error) {
	if err := home.Reachable(ctx); err != nil {
		return nil, err
	}
	gh, err := h.program()
	if err != nil {
		return nil, err
	}
	gh.timeout = min(gh.timeout, entriesTime)
	ctx, cancel := context.WithTimeout(ctx, gh.timeout)
	defer cancel()
	out, err := gh.call(ctx, "", "issue", "list", "--state=open", "--limit="+strconv.Itoa(entriesMost), "--json=title,url")
	if err != nil {
		return nil, err
	}
	var issues []struct{ Title, URL string }
	if json.Unmarshal([]byte(out.stdout), &issues) != nil {
		return nil, home.Unreached("the list of issues could not be read")
	}
	entries := make([]home.Entry, len(issues))
	for i, is := range issues {
		entries[i] = home.Entry{Title: oneLine(is.Title), Pointer: home.Pointer(is.URL)}
	}
	return entries, nil
}

// program finds `gh`.
func (h *Home) program() (program, *home.Error) {
	bin := h.bin
	if bin == "" {
		bin = Program
	}
	if h.Run == nil || !h.Run.Has(bin) {
		return program{}, home.Unreached("the GitHub command-line program (%s) is not installed, or not on PATH", bin).
			Hint("install it from https://cli.github.com, sign in with `gh auth login`, then try again")
	}
	gh := program{runner: h.Run, name: bin, dir: h.Dir, timeout: h.Timeout}
	if gh.timeout <= 0 {
		gh.timeout = DefaultTimeout
	}
	return gh, nil
}
