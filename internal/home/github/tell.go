package github

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ostrenkiy/bycatch/internal/home"
)

// How many open issues are read for a check, a page at a time, and how long that may take.
const (
	tellPage = 100
	tellMost = 10 // pages
	tellTime = time.Minute
)

// tellQuery keeps what is read of a page. A pull request is an issue to this part of GitHub, so
// the length of the page says whether there is another one, and not the issues in it. A status is
// read by its category, which GitHub sets and a repository cannot rename.
const tellQuery = `{n: length, items: [.[] | select(.pull_request | not) | {title, url: .html_url, body, created: .created_at, updated: .updated_at, type: .type.name, status: .status.category, labels: [.labels[]?.name], day: ([.issue_field_values[]? | select(.issue_field_name == "` + DayField + `") | .value] | first)}], ready: [.[] | select(.pull_request and (.draft | not)) | {title, url: .html_url}]}`

// The categories of the status of an open issue that say something here. "Todo" is planned.
const (
	statusPlanned = "planned"
	statusStarted = "started"
)

// waits reports whether the labels of an issue say that it waits for a person.
func (h *Home) waits(labels []string) bool {
	return h.WaitsLabel != "" && slices.ContainsFunc(labels, func(l string) bool { return strings.EqualFold(l, h.WaitsLabel) })
}

// Tell implements home.Teller: the open issues, newest first. It asks by REST alone, which also
// Claude's cloud sessions let through.
func (h *Home) Tell(ctx context.Context) ([]home.Told, []string, error) {
	items, _, notes, err := h.Desk(ctx)
	return items, notes, err
}

// Desk implements home.Desk: the open issues, and the pull requests that are no drafts. Both come
// with the same questions.
func (h *Home) Desk(ctx context.Context) ([]home.Told, []home.Entry, []string, error) {
	if err := home.Reachable(ctx); err != nil {
		return nil, nil, nil, err
	}
	gh, err := h.program()
	if err != nil {
		return nil, nil, nil, err
	}
	gh.timeout = tellTime
	ctx, cancel := context.WithTimeout(ctx, gh.timeout)
	defer cancel()
	items, ready := []home.Told{}, []home.Entry{}
	notes := []string{"comments, labels and bots renew the date of an issue, so more may be untouched than is listed"}
	for page := 1; ; page++ {
		out, err := gh.call(ctx, "", "api", "repos/{owner}/{repo}/issues?state=open&per_page="+strconv.Itoa(tellPage)+"&page="+strconv.Itoa(page), "--jq", tellQuery)
		if err != nil {
			return nil, nil, nil, err
		}
		var got struct {
			N     int
			Items []struct {
				Title, URL, Body, Type, Status, Day string
				Labels                              []string
				Created, Updated                    time.Time
			}
			Ready []struct{ Title, URL string }
		}
		if json.Unmarshal([]byte(out.stdout), &got) != nil {
			return nil, nil, nil, home.Unreached("the list of issues could not be read")
		}
		for _, is := range got.Items {
			text, kind := home.Tail(is.Body)
			day, _ := time.Parse(time.DateOnly, is.Day) // a day that cannot be read is none
			items = append(items, home.Told{
				Entry: home.Entry{Title: oneLine(is.Title), Pointer: home.Pointer(is.URL)},
				Text:  text, Kind: kind, Type: is.Type, Active: is.Status == statusStarted, Next: is.Status == statusPlanned,
				Waits: h.waits(is.Labels), LookOn: day,
				Created: is.Created, Updated: is.Updated,
			})
		}
		for _, pr := range got.Ready {
			ready = append(ready, home.Entry{Title: oneLine(pr.Title), Pointer: home.Pointer(pr.URL)})
		}
		if got.N < tellPage {
			return items, ready, notes, nil
		}
		if page == tellMost {
			return items, ready, append(notes, fmt.Sprintf("only the newest %d open issues and pull requests were read", tellPage*tellMost)), nil
		}
	}
}
