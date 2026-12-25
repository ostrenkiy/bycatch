package github

import (
	"context"
	"encoding/json"
	"strconv"

	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/home"
)

// Test implements home.Tester with an issue. GitHub lets only an administrator delete one, so for
// everybody else it is closed and stays in the list of closed issues.
func (h *Home) Test(ctx context.Context, title string) (home.Tested, error) {
	var done home.Tested
	gh, err := h.program()
	if err != nil {
		return done, err
	}
	ctx, cancel := context.WithTimeout(ctx, 3*gh.timeout)
	defer cancel()
	server, owner, name, err := where(ctx, gh)
	if err != nil {
		return done, err
	}
	at := "repos/" + owner + "/" + name
	call := func(stdin string, args ...string) (string, *home.Error) {
		out, err := gh.call(ctx, stdin, append([]string{"api", "--hostname", server}, args...)...)
		return out.stdout, err
	}
	ask := func(into any, stdin string, args ...string) *home.Error {
		text, err := call(stdin, args...)
		if err == nil && json.Unmarshal([]byte(text), into) != nil {
			err = home.Unreached("GitHub's answer could not be read")
		}
		return err
	}

	var repo struct {
		FullName    string `json:"full_name"`
		HasIssues   bool   `json:"has_issues"`
		Permissions struct{ Push, Maintain, Admin bool }
	}
	if err := ask(&repo, "", at); err != nil {
		return done, err
	}
	done.Site = repo.FullName
	may := repo.Permissions
	switch {
	case !repo.HasIssues:
		return done, home.Refuse("the repository %s does not take issues", oneLine(repo.FullName)).
			Hint("a person switches them on in its settings on GitHub, or chooses another home")
	case h.OwnOnly && !(may.Push || may.Maintain || may.Admin):
		return done, home.Refuse("%s is not a repository you can change, so nothing is sent there", oneLine(repo.FullName)).
			Hint("choose another home for this project: `%s`", brand.Cmd("setup", "--here", "--tasks", "HOME"))
	}
	at = "repos/" + repo.FullName + "/issues"

	type issue struct {
		Number int
		Title  string
		Node   string `json:"node_id"`
		URL    string `json:"html_url"`
	}
	text, _ := json.Marshal(map[string]string{"title": title, "body": "A test by " + brand.Title + ", to see whether issues arrive here. Nothing is to be done."})
	var made, read issue
	if err := ask(&made, string(text), "--method=POST", at, "--input=-"); err != nil {
		return done, err
	}
	if made.Number == 0 {
		return done, noAddress()
	}
	done.At = home.Pointer(made.URL)
	at += "/" + strconv.Itoa(made.Number)
	unread := ask(&read, "", at)
	if unread == nil && read.Title != title {
		unread = home.Unreached("the issue %s is there, and its title is not the one that was sent", made.URL)
	}

	// Whatever came of reading it, the note goes.
	if made.Node != "" {
		_, err = call("", "graphql", "-f", "query=mutation($id:ID!){deleteIssue(input:{issueId:$id}){clientMutationId}}", "-f", "id="+made.Node)
	}
	if made.Node == "" || err != nil {
		done.Left = "it is closed, because only an administrator of the repository can delete an issue"
		if _, err := call("", "--method=PATCH", at, "-f", "state=closed", "-f", "state_reason=not_planned"); err != nil {
			done.Left = "it is still open, because it could not be closed: a person closes " + made.URL
		}
	}
	if unread != nil {
		if done.Left != "" {
			unread = unread.Hint("of the test note: %s", done.Left)
		}
		return done, unread
	}
	return done, nil
}
