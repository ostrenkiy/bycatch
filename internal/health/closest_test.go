package health

import (
	"reflect"
	"testing"
)

// Issue 267: the closest items are places to read. The made-up reports say one matter in other words,
// as people do.
func TestLookup(t *testing.T) {
	item := func(id, title, body string) Item { return Item{ID: id, Title: title, Body: body, Status: Open} }
	done := item("t-6", "Nightly mail is blank", "")
	done.Status = Done
	draft := item("t-7", "Nightly mail is blank", "")
	draft.Shelved = true
	l := NewLookup(&Backlog{Items: []Item{
		item("t-1", "Crash when saving a drawing", "Segfault in cairo_surface_write when the disk is full."),
		item("t-2", "Dark theme for the settings page", ""),
		item("t-3", "Program closes itself on a full disk", "The backtrace ends in cairo_surface_write."),
		item("t-4", "Settings page scrolls twice", "Seen in the dark theme."),
		item("t-5", "Translate the manual", ""),
		done, draft,
	}})
	closest := func(c Close) []string {
		ids := []string{}
		for _, n := range c.To {
			ids = append(ids, n.ID)
		}
		return ids
	}
	if c, ok := l.Of("t-1"); !ok || c.Title != "Crash when saving a drawing" || closest(c)[0] != "t-3" {
		t.Errorf("the text names one function: %+v", c)
	}
	if _, ok := l.Of("t-6"); ok {
		t.Error("a closed item is on the list")
	}
	if got := closest(l.New("Crash", "cairo_surface_write")); !reflect.DeepEqual(got, []string{"t-1", "t-3"}) {
		t.Errorf("a new one: %v", got)
	}
	if got := closest(l.New("Nightly mail is blank", "")); len(got) != 0 {
		t.Errorf("closed items and drafts are no places to read: %v", got)
	}
	all := l.All()
	if len(all) != 5 {
		t.Fatalf("%d items", len(all))
	}
	for _, c := range all {
		for _, n := range c.To {
			if n.ID == c.ID {
				t.Errorf("%s is close to itself", c.ID)
			}
		}
	}
	if got := NewLookup(&Backlog{}).New("Anything", "at all"); len(got.To) != 0 {
		t.Errorf("an empty list: %+v", got)
	}
}
