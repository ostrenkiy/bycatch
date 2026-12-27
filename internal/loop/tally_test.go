package loop

import (
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestTally(t *testing.T) {
	day := time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)
	c := Tally{File: filepath.Join(t.TempDir(), "p", "groom.log")}
	if got := c.Read(); got != (Tallied{}) {
		t.Errorf("nothing noted: %+v", got)
	}
	var all sync.WaitGroup
	for range 50 {
		all.Go(func() { c.Home(day) })
	}
	all.Wait()
	c.Offered(day, "s-1")
	c.Offered(day.Add(time.Hour), "s-2")
	if got := c.Read(); got.By != "s-1" {
		t.Errorf("the first of two has the offer: %+v", got)
	}
	if got := c.Read(); got.Items != 50 || !got.Since.IsZero() || !got.Offered.Equal(day) {
		t.Errorf("50 sessions at once: %+v", got)
	}
	for _, anew := range []func(time.Time){c.Groomed, c.Later} {
		anew(day)
		if got := c.Read(); got.Items != 0 || !got.Since.Equal(day) || !got.Offered.IsZero() {
			t.Errorf("started anew: %+v", got)
		}
		c.Home(day)
		if got := c.Read(); got.Items != 1 {
			t.Errorf("one more: %+v", got)
		}
	}
	Tally{}.Home(day) // no place on this machine: nothing happens
}
