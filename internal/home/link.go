package home

import (
	"net/url"
	"regexp"
	"strings"
)

// Link says how an item and the change that settles it name each other. Trackers make the way
// back themselves when the change names the item in the form they look for, so what is needed is
// that form. It is read off the address, because an item can be in a tool that has no adapter.
type Link struct {
	// Change is what the change says: "Closes #12", or the address where no form is known.
	Change string `json:"change"`

	// Where is where it says so, beside the commit message.
	Where string `json:"where"`

	// Itself says that the tracker shows the change on the item without more ado, once it is
	// connected to the place of the code. Otherwise somebody writes the address of the change
	// into the item.
	Itself bool `json:"itself,omitempty"`
}

const (
	inDescription = "the description of the pull or merge request"
	inTitle       = "the title of the pull or merge request"
)

var (
	issuePath = regexp.MustCompile(`^/([^/]+/[^/]+)/issues/(\d+)/?$`)
	// GitLab parts the project, which can lie in groups of groups, from the rest with a dash.
	dashPath = regexp.MustCompile(`^/(.+)/-/(?:issues|work_items)/(\d+)/?$`)
	keyPath  = regexp.MustCompile(`/([A-Z][A-Z0-9_]*-\d+)(?:/|$)`)
)

// LinkTo returns the link for an item at an address. own says that a tracker holds the item
// that belongs to the same repository as the code. ok is false for what is no address of the
// web: a file is committed with the change, and nothing has to name anything.
func LinkTo(p Pointer, own bool) (l Link, ok bool) {
	u, err := url.Parse(string(p))
	if err != nil || u.Host == "" || u.Scheme != "http" && u.Scheme != "https" {
		return Link{}, false
	}
	if m := dashPath.FindStringSubmatch(u.Path); m != nil {
		return Link{Change: "Closes " + m[1] + "#" + m[2], Where: inDescription, Itself: true}, true
	}
	if m := issuePath.FindStringSubmatch(u.Path); m != nil {
		project := m[1]
		if own {
			project = ""
		}
		return Link{Change: "Closes " + project + "#" + m[2], Where: inDescription, Itself: true}, true
	}
	if m := keyPath.FindStringSubmatch(u.Path); m != nil {
		if strings.Contains(u.Path, "/browse/") {
			// Jira looks for the key alone, and its documentation shows it in front.
			return Link{Change: m[1], Where: inTitle, Itself: true}, true
		}
		return Link{Change: "Fixes " + m[1], Where: inTitle, Itself: true}, true
	}
	return Link{Change: string(p), Where: inDescription}, true
}
