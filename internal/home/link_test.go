package home

import "testing"

// The forms are those of the documentation, read on 2026-12-24 (issue 38 has the addresses for
// GitHub, Linear and Jira; for GitLab "Closing issues automatically").
func TestLinkTo(t *testing.T) {
	for address, want := range map[string]Link{
		"https://gitlab.example.com/group/sub/web/-/issues/12": {"Closes group/sub/web#12", inDescription, true},
		"https://gitlab.com/acme/web/-/work_items/12":          {"Closes acme/web#12", inDescription, true},
		"https://codeberg.org/acme/web/issues/12":              {"Closes acme/web#12", inDescription, true},
		"https://linear.app/acme/issue/ENG-123/fix-the-login":  {"Fixes ENG-123", inTitle, true},
		"https://acme.atlassian.net/browse/JRA-123":            {"JRA-123", inTitle, true},
		"https://www.notion.so/acme/Login-0123456789abcdef":    {"https://www.notion.so/acme/Login-0123456789abcdef", inDescription, false},
	} {
		if got, ok := LinkTo(Pointer(address), false); !ok || got != want {
			t.Errorf("%s: %+v, %v, want %+v", address, got, ok, want)
		}
	}
	if got, ok := LinkTo("https://github.com/acme/web/issues/12", true); !ok || got.Change != "Closes #12" {
		t.Errorf("an issue of the repository itself: %+v, %v", got, ok)
	}
	for _, file := range []Pointer{"docs/tasks.md:12", "AGENTS.md", "", "page 4 of the binder"} {
		if got, ok := LinkTo(file, false); ok {
			t.Errorf("%q has a link: %+v", file, got)
		}
	}
}
