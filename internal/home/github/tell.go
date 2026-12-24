package github

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/ostrenkiy/tq/internal/home"
)

// How many open issues are read for a check, a page at a time, and how long that may take.
const (
	tellPage = 100
	tellMost = 10 // pages
	tellTime = time.Minute
)

// tellQuery keeps what a check reads of a page. A pull request is an issue to this part of
// GitHub, so the length of the page says whether there is another one, and not the issues in it.
const tellQuery = `{n: length, items: [.[] | select(.pull_request | not) | {title, url: .html_url, body, created: .created_at, updated: .updated_at, type: .type.name, status: .status.category}]}`

// Tell implements home.Teller: the open issues, newest first. It asks by REST alone, which also
// Claude's cloud sessions let through.
func (h *Home) Tell(ctx context.Context) ([]home.Told, []string, error) {
	if err := home.Reachable(ctx); err != nil {
		return nil, nil, err
	}
	gh, err := h.program()
	if err != nil {
		return nil, nil, err
	}
	gh.timeout = tellTime
	ctx, cancel := context.WithTimeout(ctx, gh.timeout)
	defer cancel()
	items := []home.Told{}
	notes := []string{"comments, labels and bots renew the date of an issue, so more may be untouched than is listed"}
	for page := 1; ; page++ {
		out, err := gh.call(ctx, "", "api", "repos/{owner}/{repo}/issues?state=open&per_page="+strconv.Itoa(tellPage)+"&page="+strconv.Itoa(page), "--jq", tellQuery)
		if err != nil {
			return nil, nil, err
		}
		var got struct {
			N     int
			Items []struct {
				Title, URL, Body, Type, Status string
				Created, Updated               time.Time
			}
		}
		if json.Unmarshal([]byte(out.stdout), &got) != nil {
			return nil, nil, home.Unreached("the list of issues could not be read")
		}
		for _, is := range got.Items {
			text, kind := home.Tail(is.Body)
			items = append(items, home.Told{
				Entry: home.Entry{Title: oneLine(is.Title), Pointer: home.Pointer(is.URL)},
				Text:  text, Kind: kind, Type: is.Type, Active: is.Status == "started",
				Created: is.Created, Updated: is.Updated,
			})
		}
		if got.N < tellPage {
			return items, notes, nil
		}
		if page == tellMost {
			return items, append(notes, fmt.Sprintf("only the newest %d open issues and pull requests were read", tellPage*tellMost)), nil
		}
	}
}
