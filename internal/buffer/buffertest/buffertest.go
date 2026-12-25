// Package buffertest is the test suite of the buffer contract (see package buffer) and
// a buffer in memory for tests. The one implementation that ships passes Run, and a
// second one, should the buffer ever live elsewhere, is done when it does.
package buffertest

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/buffer"
)

// Start is the time of the suite's first write.
var Start = time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)

// Run holds a buffer to the contract. place makes a new, empty place for a buffer and
// returns the way to open it: every call of that function is another handle on the same
// buffer, as another process would have. The suite closes what it opens.
func Run(t *testing.T, place func(t *testing.T) func() buffer.Buffer) {
	t.Helper()
	ctx := context.Background()

	fresh := func(t *testing.T) buffer.Buffer {
		t.Helper()
		b := place(t)()
		t.Cleanup(func() { b.Close() })
		return b
	}
	note := func(title, session string, at time.Time) buffer.Note {
		return buffer.Note{Title: title, Why: "it came up while fixing the login test", Actor: "claude-code", Session: session, At: at}
	}
	add := func(t *testing.T, b buffer.Buffer, title, session string) buffer.Item {
		t.Helper()
		it, err := b.Add(ctx, note(title, session, Start))
		if err != nil {
			t.Fatalf("add %q: %v", title, err)
		}
		return it
	}
	list := func(t *testing.T, b buffer.Buffer) []buffer.Item {
		t.Helper()
		items, err := b.List(ctx)
		if err != nil {
			t.Fatalf("list: %v", err)
		}
		return items
	}
	titles := func(items []buffer.Item) []string {
		out := []string{}
		for _, it := range items {
			out = append(out, it.Title)
		}
		return out
	}
	str := func(s string) *string { return &s }

	t.Run("a buffer nobody added to is empty, for every call", func(t *testing.T) {
		b := fresh(t)
		if items := list(t, b); len(items) != 0 {
			t.Errorf("list: %v", items)
		}
		if _, err := b.Get(ctx, 1); !errors.Is(err, buffer.ErrNotFound) {
			t.Errorf("get: %v, want ErrNotFound", err)
		}
		if _, err := b.Update(ctx, 1, buffer.Change{Kind: str("task")}); !errors.Is(err, buffer.ErrNotFound) {
			t.Errorf("update: %v, want ErrNotFound", err)
		}
		if _, err := b.Sort(ctx, 1, buffer.Sorting{Outcome: buffer.Dropped, At: Start}); !errors.Is(err, buffer.ErrNotFound) {
			t.Errorf("sort: %v, want ErrNotFound", err)
		}
		if asked, err := b.Ask(ctx, "sess-a", 1, Start); err != nil || len(asked) != 0 {
			t.Errorf("ask: %v, %v", asked, err)
		}
		if e, err := b.EndSession(ctx, buffer.End{Session: "sess-a", Actor: "claude-code", At: Start}); err != nil || e.Left != 0 {
			t.Errorf("end session: %+v, %v", e, err)
		}
		if copies, err := b.Kept(ctx); err != nil || len(copies) != 0 {
			t.Errorf("kept: %v, %v", copies, err)
		}
		for what, err := range map[string]error{"missed": b.Missed(ctx, 1, Start), "erase": b.Erase(ctx, 1)} {
			if !errors.Is(err, buffer.ErrNotKept) {
				t.Errorf("%s: %v, want ErrNotKept", what, err)
			}
		}
		if _, err := b.Restore(ctx, 1, ""); !errors.Is(err, buffer.ErrNotKept) {
			t.Errorf("restore: %v, want ErrNotKept", err)
		}
		if ends, err := b.Ends(ctx); err != nil || len(ends) != 0 {
			t.Errorf("a session's end was recorded in a buffer that does not exist: %v, %v", ends, err)
		}
	})

	t.Run("an item that was added is in the buffer as it was noted", func(t *testing.T) {
		b := fresh(t)
		at := time.Date(2026, 12, 22, 10, 30, 15, 999, time.FixedZone("east", 3*3600))
		n := buffer.Note{
			Title: `Größe "max" of the cache — check`, Why: "p95 is over budget.\nSeen after the deploy.",
			Kind: "task", DoneWhen: "p95 under 200 ms for a day", Actor: "claude-code", Session: "sess-a", At: at,
		}
		it, err := b.Add(ctx, n)
		if err != nil {
			t.Fatal(err)
		}
		if it.ID < 1 || it.Ref != buffer.Ref(it.ID) {
			t.Errorf("id %d, ref %q", it.ID, it.Ref)
		}
		if it.Title != n.Title || it.Why != n.Why || it.Kind != n.Kind || it.DoneWhen != n.DoneWhen || it.Actor != n.Actor || it.Session != n.Session {
			t.Errorf("the item is not what was noted: %+v", it)
		}
		// Times are kept to the second and come back in UTC.
		if want := at.Truncate(time.Second).UTC(); !it.NotedAt.Equal(want) || it.NotedAt.Location() != time.UTC {
			t.Errorf("noted at %v, want %v in UTC", it.NotedAt, want)
		}
		if !it.Open() || !it.AskedAt.IsZero() || !it.SortedAt.IsZero() || it.Waits || it.Pointer != "" {
			t.Errorf("a new item is in the buffer, not asked about and not sorted: %+v", it)
		}
		got, err := b.Get(ctx, it.ID)
		if err != nil || got != it {
			t.Errorf("get returns %+v, %v; want what add returned, %+v", got, err, it)
		}
		if items := list(t, b); len(items) != 1 || items[0] != it {
			t.Errorf("list returns %+v", items)
		}
	})

	t.Run("ids grow, and the list is oldest first", func(t *testing.T) {
		b := fresh(t)
		var last int64
		for _, title := range []string{"one", "two", "three"} {
			it := add(t, b, title, "sess-a")
			if it.ID <= last {
				t.Fatalf("%q got id %d after %d", title, it.ID, last)
			}
			last = it.ID
		}
		if got := titles(list(t, b)); !slices.Equal(got, []string{"one", "two", "three"}) {
			t.Errorf("list: %v", got)
		}
	})

	t.Run("update changes what it is given and nothing else", func(t *testing.T) {
		b := fresh(t)
		it := add(t, b, "Tune the cache size", "sess-a")
		yes := true
		got, err := b.Update(ctx, it.ID, buffer.Change{Kind: str("task"), Owner: str("ana"), DoneWhen: str("p95 under 200 ms"), To: str("docs/cache.md"), Waits: &yes})
		if err != nil {
			t.Fatal(err)
		}
		want := it
		want.Kind, want.Owner, want.DoneWhen, want.To, want.Waits = "task", "ana", "p95 under 200 ms", "docs/cache.md", true
		if got != want {
			t.Errorf("after the update: %+v\nwant              %+v", got, want)
		}
		// A second update leaves what the first one set.
		got, err = b.Update(ctx, it.ID, buffer.Change{Answer: str("yes, go ahead")})
		want.Answer, want.AnsweredAt = "yes, go ahead", got.AnsweredAt // the buffer's own clock (runOrigin)
		if err != nil || got != want {
			t.Errorf("after the second update: %+v, %v\nwant %+v", got, err, want)
		}
		if again, _ := b.Get(ctx, it.ID); again != want {
			t.Errorf("get after the updates: %+v", again)
		}
	})

	t.Run("a send that failed is recorded and the item stays", func(t *testing.T) {
		b := fresh(t)
		it := add(t, b, "Tune the cache size", "sess-a")
		at := Start.Add(time.Hour)
		// A person's yes, and what it is about, and a yes that is taken back.
		on, off := true, false
		got, err := b.Update(ctx, it.ID, buffer.Change{Waits: &on, Prepared: &on, PartOf: str("#12")})
		if err != nil || !got.Proposed() || got.PartOf != "#12" || got.Approved != "" {
			t.Errorf("prepared: %+v, %v", got, err)
		}
		if got, err = b.Update(ctx, it.ID, buffer.Change{Waits: &off, Prepared: &off, Approved: str("ana")}); err != nil || got.Waits || got.Prepared || got.Approved != "ana" || got.PartOf != "#12" {
			t.Errorf("approved: %+v, %v", got, err)
		}
		if got, err = b.Update(ctx, it.ID, buffer.Change{Approved: str("")}); err != nil || got.Approved != "" {
			t.Errorf("taken back: %+v, %v", got, err)
		}
		// An older client knows of neither. The yes is to the item as it was, and an item that
		// is made to wait is not prepared by that.
		b.Update(ctx, it.ID, buffer.Change{Kind: str("task"), Owner: str("ana"), Approved: str("ana")})
		if got, err = b.Update(ctx, it.ID, buffer.Change{Kind: str("task"), Owner: str("ana"), Waits: &off}); err != nil || got.Approved != "ana" {
			t.Errorf("said again as it was: %+v, %v", got, err)
		}
		if got, err = b.Update(ctx, it.ID, buffer.Change{Owner: str("ben")}); err != nil || got.Approved != "" {
			t.Errorf("changed after the yes: %+v, %v", got, err)
		}
		b.Update(ctx, it.ID, buffer.Change{Waits: &on, Prepared: &on})
		if got, err = b.Update(ctx, it.ID, buffer.Change{Waits: &on, Kind: str("question")}); err != nil || got.Proposed() || !got.Waits {
			t.Errorf("made a question: %+v, %v", got, err)
		}
		b.Update(ctx, it.ID, buffer.Change{Waits: &off, Kind: str(""), Owner: str(""), PartOf: str("")})
		got, err = b.Update(ctx, it.ID, buffer.Change{Failure: str("the tracker did not answer"), FailedAt: at})
		if err != nil || got.Failure != "the tracker did not answer" || !got.FailedAt.Equal(at) || !got.Open() {
			t.Fatalf("after a failed send: %+v, %v", got, err)
		}
		if items := list(t, b); len(items) != 1 || items[0].Title != it.Title || items[0].Why != it.Why {
			t.Errorf("the item is not in the buffer as it was: %+v", items)
		}
	})

	t.Run("a later note of the same matter goes under the reason, and takes a yes back", func(t *testing.T) {
		b := fresh(t)
		it := add(t, b, "Tune the cache size", "sess-a")
		b.Update(ctx, it.ID, buffer.Change{Approved: str("ana")})
		at := Start.Add(48 * time.Hour)
		got, err := b.Update(ctx, it.ID, buffer.Change{Again: "slow again\nwith 100 rows", AgainAt: at})
		if err != nil || got.Why != it.Why+"\nslow again\nwith 100 rows" || !got.NotedAt.Equal(at) || got.Approved != "" || got.Title != it.Title {
			t.Errorf("%+v, %v", got, err)
		}
		if got, err = b.Update(ctx, it.ID, buffer.Change{Owner: str("ana")}); err != nil || !got.NotedAt.Equal(at) || !strings.HasSuffix(got.Why, "100 rows") {
			t.Errorf("another change: %+v, %v", got, err)
		}
	})

	t.Run("a sorted item leaves the list, and what is kept of it is where it went", func(t *testing.T) {
		b := fresh(t)
		keep := add(t, b, "Pin the clock in the auth tests", "sess-a")
		it := add(t, b, "Tune the cache size", "sess-a")
		if _, err := b.Update(ctx, it.ID, buffer.Change{Kind: str("task"), Owner: str("ana"), DoneWhen: str("p95 under 200 ms"), Failure: str("no answer"), FailedAt: Start}); err != nil {
			t.Fatal(err)
		}
		at := Start.Add(2 * time.Hour)
		got, err := b.Sort(ctx, it.ID, buffer.Sorting{Outcome: buffer.Sent, Pointer: "https://example.test/issues/7", At: at})
		if err != nil {
			t.Fatal(err)
		}
		if got.Open() || got.Outcome != buffer.Sent || got.Pointer != "https://example.test/issues/7" || !got.SortedAt.Equal(at) {
			t.Errorf("the sorted item: %+v", got)
		}
		if got.Kind != "task" || got.Owner != "ana" || got.Session != "sess-a" || got.Actor != "claude-code" || !got.NotedAt.Equal(it.NotedAt) || got.ID != it.ID || got.Ref != it.Ref {
			t.Errorf("the kind, the owner and who noted it when are kept: %+v", got)
		}
		if got.Title != "" || got.Why != "" || got.DoneWhen != "" || got.Failure != "" || got.Answer != "" || got.To != "" {
			t.Errorf("the text of a sorted item is gone from the buffer; its home has it: %+v", got)
		}
		if again, err := b.Get(ctx, it.ID); err != nil || again != got {
			t.Errorf("get after the sort: %+v, %v", again, err)
		}
		if items := list(t, b); len(items) != 1 || items[0].ID != keep.ID {
			t.Errorf("the list after the sort: %+v", items)
		}
	})

	t.Run("an item is sorted once", func(t *testing.T) {
		b := fresh(t)
		it := add(t, b, "Tune the cache size", "sess-a")
		first, err := b.Sort(ctx, it.ID, buffer.Sorting{Outcome: buffer.Placed, Pointer: "AGENTS.md", At: Start})
		if err != nil {
			t.Fatal(err)
		}
		var sorted *buffer.SortedError
		for what, again := range map[string]func() error{
			"sort": func() error {
				_, err := b.Sort(ctx, it.ID, buffer.Sorting{Outcome: buffer.Dropped, At: Start.Add(time.Hour)})
				return err
			},
			"update": func() error { _, err := b.Update(ctx, it.ID, buffer.Change{Kind: str("idea")}); return err },
		} {
			err := again()
			if !errors.As(err, &sorted) {
				t.Fatalf("%s after the sort: %v, want a *SortedError", what, err)
			}
			if sorted.Item != first {
				t.Errorf("%s after the sort: the error carries %+v, want the item as it was sorted, %+v", what, sorted.Item, first)
			}
		}
		if now, _ := b.Get(ctx, it.ID); now != first {
			t.Errorf("a second sort changed the item: %+v", now)
		}
	})

	t.Run("an outcome that is none is refused", func(t *testing.T) {
		b := fresh(t)
		it := add(t, b, "Tune the cache size", "sess-a")
		for _, outcome := range []string{"", "archived", "Sent"} {
			if _, err := b.Sort(ctx, it.ID, buffer.Sorting{Outcome: outcome, At: Start}); !errors.Is(err, buffer.ErrOutcome) {
				t.Errorf("sort as %q: %v, want ErrOutcome", outcome, err)
			}
		}
		if items := list(t, b); len(items) != 1 {
			t.Errorf("the item left the buffer: %v", items)
		}
		for _, outcome := range buffer.Outcomes {
			one := add(t, b, "as "+outcome, "sess-a")
			if got, err := b.Sort(ctx, one.ID, buffer.Sorting{Outcome: outcome, At: Start}); err != nil || got.Outcome != outcome {
				t.Errorf("sort as %q: %+v, %v", outcome, got, err)
			}
		}
	})

	runKept(t, fresh, add)
	runMove(t, fresh, add)
	runOrigin(t, fresh)
	runNight(t, fresh)
	runRepeats(t, place)
	runReserved(t, place, add)

	t.Run("a session is asked about each of its items once", func(t *testing.T) {
		b := fresh(t)
		add(t, b, "mine, first", "sess-a")
		add(t, b, "theirs", "sess-b")
		add(t, b, "mine, second", "sess-a")
		at := Start.Add(10 * time.Minute)
		asked, err := b.Ask(ctx, "sess-a", 1, at)
		if err != nil {
			t.Fatal(err)
		}
		if got := titles(asked); !slices.Equal(got, []string{"mine, first", "mine, second"}) {
			t.Fatalf("asked about %v", got)
		}
		for _, it := range asked {
			if !it.AskedAt.Equal(at) {
				t.Errorf("%q is returned as asked at %v, want %v", it.Title, it.AskedAt, at)
			}
		}
		if again, err := b.Ask(ctx, "sess-a", 1, at.Add(time.Minute)); err != nil || len(again) != 0 {
			t.Errorf("asked a second time about %v (%v)", titles(again), err)
		}
		// What the session notes afterwards is asked about, alone.
		add(t, b, "mine, third", "sess-a")
		if next, _ := b.Ask(ctx, "sess-a", 1, at.Add(time.Hour)); !slices.Equal(titles(next), []string{"mine, third"}) {
			t.Errorf("after a third item: asked about %v", titles(next))
		}
		// The other session's item is still its own to be asked about.
		if theirs, _ := b.Ask(ctx, "sess-b", 1, at); !slices.Equal(titles(theirs), []string{"theirs"}) {
			t.Errorf("the other session is asked about %v", titles(theirs))
		}
		for _, it := range list(t, b) {
			if it.AskedAt.IsZero() {
				t.Errorf("%q is in the list as not asked about", it.Title)
			}
		}
	})

	t.Run("below the threshold nobody is asked and nothing is marked", func(t *testing.T) {
		b := fresh(t)
		add(t, b, "one", "sess-a")
		if asked, err := b.Ask(ctx, "sess-a", 2, Start); err != nil || len(asked) != 0 {
			t.Fatalf("one item, a threshold of two: asked about %v (%v)", titles(asked), err)
		}
		add(t, b, "two", "sess-a")
		if asked, _ := b.Ask(ctx, "sess-a", 2, Start); !slices.Equal(titles(asked), []string{"one", "two"}) {
			t.Errorf("two items, a threshold of two: asked about %v", titles(asked))
		}
		// A threshold below one asks as one does.
		add(t, b, "three", "sess-a")
		if asked, _ := b.Ask(ctx, "sess-a", 0, Start); !slices.Equal(titles(asked), []string{"three"}) {
			t.Errorf("a threshold of zero: asked about %v", titles(asked))
		}
	})

	t.Run("nobody is asked about what is sorted, and an item can be made news again", func(t *testing.T) {
		b := fresh(t)
		gone := add(t, b, "done already", "sess-a")
		stays := add(t, b, "a question", "sess-a")
		if _, err := b.Sort(ctx, gone.ID, buffer.Sorting{Outcome: buffer.Done, At: Start}); err != nil {
			t.Fatal(err)
		}
		if asked, _ := b.Ask(ctx, "sess-a", 1, Start); !slices.Equal(titles(asked), []string{"a question"}) {
			t.Fatalf("asked about %v", titles(asked))
		}
		got, err := b.Update(ctx, stays.ID, buffer.Change{Answer: str("keep v1 until March"), Unask: true})
		if err != nil || !got.AskedAt.IsZero() {
			t.Fatalf("after Unask: %+v, %v", got, err)
		}
		if asked, _ := b.Ask(ctx, "sess-a", 1, Start.Add(time.Hour)); !slices.Equal(titles(asked), []string{"a question"}) {
			t.Errorf("after Unask: asked about %v", titles(asked))
		}
	})

	t.Run("a session's end is recorded with what it left", func(t *testing.T) {
		b := fresh(t)
		add(t, b, "one", "sess-a")
		two := add(t, b, "two", "sess-a")
		add(t, b, "theirs", "sess-b")
		if _, err := b.Sort(ctx, two.ID, buffer.Sorting{Outcome: buffer.Dropped, At: Start}); err != nil {
			t.Fatal(err)
		}
		at := Start.Add(time.Hour)
		e, err := b.EndSession(ctx, buffer.End{Session: "sess-a", Actor: "claude-code", Reason: "prompt_input_exit", At: at})
		if err != nil {
			t.Fatal(err)
		}
		want := buffer.End{Session: "sess-a", Actor: "claude-code", Reason: "prompt_input_exit", At: at, Left: 1}
		if e != want {
			t.Errorf("the record: %+v, want %+v", e, want)
		}
		if _, err := b.EndSession(ctx, buffer.End{Session: "sess-c", Actor: "codex", At: at.Add(time.Minute)}); err != nil {
			t.Fatal(err)
		}
		ends, err := b.Ends(ctx)
		if err != nil || len(ends) != 2 || ends[0] != want || ends[1].Session != "sess-c" || ends[1].Left != 0 {
			t.Errorf("the records: %+v, %v", ends, err)
		}
	})

	t.Run("what one handle wrote, another reads", func(t *testing.T) {
		open := place(t)
		a := open()
		it := add(t, a, "Tune the cache size", "sess-a")
		if err := a.Close(); err != nil {
			t.Fatalf("close: %v", err)
		}
		b := open()
		defer b.Close()
		if got, err := b.Get(ctx, it.ID); err != nil || got != it {
			t.Errorf("a second handle reads %+v, %v; want %+v", got, err, it)
		}
		next := add(t, b, "Pin the clock", "sess-b")
		if next.ID <= it.ID {
			t.Errorf("the id after %d is %d", it.ID, next.ID)
		}
	})

	t.Run("writers at the same moment lose nothing", func(t *testing.T) {
		open := place(t)
		const writers, each = 8, 25
		var wg sync.WaitGroup
		ids := make(chan int64, writers*each)
		errs := make(chan error, writers*each)
		for w := range writers {
			wg.Add(1)
			go func() {
				defer wg.Done()
				b := open()
				defer b.Close()
				for i := range each {
					it, err := b.Add(ctx, note(fmt.Sprintf("writer %d, item %d", w, i), fmt.Sprintf("sess-%d", w), Start))
					if err != nil {
						errs <- err
						return
					}
					ids <- it.ID
				}
			}()
		}
		wg.Wait()
		close(ids)
		close(errs)
		for err := range errs {
			t.Errorf("a writer failed: %v", err)
		}
		seen := map[int64]bool{}
		for id := range ids {
			if seen[id] {
				t.Errorf("the id %d was given out twice", id)
			}
			seen[id] = true
		}
		b := open()
		defer b.Close()
		items := list(t, b)
		if len(items) != writers*each || len(seen) != writers*each {
			t.Fatalf("%d writers added %d items each: %d ids, %d items in the list", writers, each, len(seen), len(items))
		}
		if !sort.SliceIsSorted(items, func(i, j int) bool { return items[i].ID < items[j].ID }) {
			t.Error("the list is not in the order of the ids")
		}
	})

	t.Run("two hooks of one session do not ask about the same item", func(t *testing.T) {
		open := place(t)
		first := open()
		const n = 40
		for i := range n {
			add(t, first, fmt.Sprintf("item %d", i), "sess-a")
		}
		first.Close()
		var wg sync.WaitGroup
		got := make(chan []buffer.Item, 4)
		for range 4 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				b := open()
				defer b.Close()
				asked, err := b.Ask(ctx, "sess-a", 1, Start)
				if err != nil {
					t.Errorf("ask: %v", err)
				}
				got <- asked
			}()
		}
		wg.Wait()
		close(got)
		count := map[int64]int{}
		for asked := range got {
			for _, it := range asked {
				count[it.ID]++
			}
		}
		if len(count) != n {
			t.Errorf("%d items, asked about %d of them", n, len(count))
		}
		for id, times := range count {
			if times != 1 {
				t.Errorf("asked about %s %d times", buffer.Ref(id), times)
			}
		}
	})
}

// Memory is a buffer that lives in memory: for the tests of whatever uses a buffer, and
// the proof that the contract does not need a file. It is safe for concurrent use.
type Memory struct {
	mu    sync.Mutex
	items []buffer.Item // by id: items[i] has the id i+1
	kept  []buffer.Kept // the copies that are there, in no order
	last  int64         // the id of the last copy
	ends  []buffer.End
	keys  map[string]int64 // the item that each key made
	held  map[int64]hold   // the reservations, by item
}

// NewMemory returns an empty buffer.
func NewMemory() *Memory { return &Memory{keys: map[string]int64{}, held: map[int64]hold{}} }

func second(t time.Time) time.Time {
	if t.IsZero() {
		return time.Time{}
	}
	return t.Truncate(time.Second).UTC()
}

// Add implements buffer.Buffer.
func (m *Memory) Add(_ context.Context, n buffer.Note) (buffer.Item, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if id, ok := m.keys[n.Key]; ok {
		return m.items[id-1], nil
	}
	id := int64(len(m.items) + 1)
	if n.Key == "" {
		n.Key = rand.Text()
	}
	m.keys[n.Key] = id
	n.Origin.At = second(n.Origin.At)
	it := buffer.Item{
		ID: id, Ref: buffer.Ref(id), Title: n.Title, Why: n.Why, Kind: n.Kind, Waits: n.Waits,
		DoneWhen: n.DoneWhen, Actor: n.Actor, Session: n.Session, NotedAt: second(n.At), By: n.By,
		Origin: n.Origin, Key: n.Key, Former: n.Former, Sealed: n.Sealed,
	}
	m.items = append(m.items, it)
	return it, nil
}

// List implements buffer.Buffer.
func (m *Memory) List(context.Context) ([]buffer.Item, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []buffer.Item
	for _, it := range m.items {
		if it.Open() {
			out = append(out, it)
		}
	}
	return out, nil
}

// Find implements buffer.Buffer.
func (m *Memory) Find(_ context.Context, f buffer.Filter) ([]buffer.Item, error) {
	if f.Branch == "" && f.Since.IsZero() {
		return nil, buffer.ErrFilter
	}
	if f.Limit < 1 || f.Limit > buffer.FindMost {
		f.Limit = buffer.FindMost
	}
	since := second(f.Since)
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []buffer.Item
	for _, it := range m.items {
		if len(out) == f.Limit {
			break
		}
		if it.ID > f.After && (f.Branch == "" || it.Origin.Branch == f.Branch) && (!it.NotedAt.Before(since) || !it.SortedAt.Before(since)) {
			out = append(out, it)
		}
	}
	return out, nil
}

func (m *Memory) at(id int64) (*buffer.Item, error) {
	if id < 1 || id > int64(len(m.items)) {
		return nil, buffer.ErrNotFound
	}
	return &m.items[id-1], nil
}

// Get implements buffer.Buffer.
func (m *Memory) Get(_ context.Context, id int64) (buffer.Item, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	it, err := m.at(id)
	if err != nil {
		return buffer.Item{}, err
	}
	return *it, nil
}

// Update implements buffer.Buffer.
func (m *Memory) Update(_ context.Context, id int64, ch buffer.Change) (buffer.Item, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if ch.Night != nil && !buffer.ValidNight(ch.Night.State) {
		return buffer.Item{}, buffer.ErrNight
	}
	it, err := m.open(id, ch.Holder)
	if err != nil {
		return buffer.Item{}, err
	}
	set := func(dst *string, src *string) {
		if src != nil {
			*dst = *src
		}
	}
	was := *it
	set(&it.Kind, ch.Kind)
	set(&it.Owner, ch.Owner)
	set(&it.DoneWhen, ch.DoneWhen)
	set(&it.To, ch.To)
	set(&it.Answer, ch.Answer)
	set(&it.PartOf, ch.PartOf)
	if it.Kind != was.Kind || it.Owner != was.Owner || it.DoneWhen != was.DoneWhen || it.To != was.To || it.PartOf != was.PartOf || ch.Again != "" {
		it.Approved = ""
	}
	set(&it.Approved, ch.Approved)
	if ch.Night != nil {
		it.Night = *ch.Night
		it.Night.At = second(it.Night.At)
	} else if it.Night.State == buffer.NightLet && (ch.Says() || ch.Again != "" || it.DoneWhen != was.DoneWhen) {
		it.Night = buffer.Night{}
	}
	if ch.Says() {
		it.AnswerBy, it.AnsweredAt = ch.AnswerBy, second(time.Now())
	}
	if ch.Waits != nil {
		it.Prepared = false
	}
	if ch.Prepared != nil {
		it.Prepared = *ch.Prepared
	}
	if ch.Waits != nil {
		it.Waits = *ch.Waits
	}
	if ch.Failure != nil {
		it.Failure, it.FailedAt = *ch.Failure, second(ch.FailedAt)
	}
	if ch.Again != "" {
		it.Why += "\n" + ch.Again
	}
	if !ch.AgainAt.IsZero() {
		it.NotedAt = second(ch.AgainAt)
	}
	if ch.Unask {
		it.AskedAt = time.Time{}
	}
	return *it, nil
}

// Sort implements buffer.Buffer.
func (m *Memory) Sort(_ context.Context, id int64, s buffer.Sorting) (buffer.Item, error) {
	if !buffer.ValidOutcome(s.Outcome) {
		return buffer.Item{}, buffer.ErrOutcome
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	it, err := m.open(id, s.Holder)
	if err != nil {
		return buffer.Item{}, err
	}
	if s.NotWaiting && it.Waits {
		return buffer.Item{}, buffer.ErrWaits
	}
	delete(m.held, id)
	m.kept = slices.DeleteFunc(m.kept, func(k buffer.Kept) bool { return k.Item.ID == id })
	if !s.Keep.IsZero() {
		m.last++
		k := buffer.Kept{ID: m.last, Item: *it, Trace: s.Trace, Until: second(s.Keep)}
		k.Item.Failure, k.Item.FailedAt, k.Item.Back, k.Item.Night = "", time.Time{}, "", buffer.Night{}
		k.Item.Outcome, k.Item.Pointer, k.Item.SortedAt = s.Outcome, s.Pointer, second(s.At)
		m.kept = append(m.kept, k)
	}
	*it = buffer.Item{
		ID: it.ID, Ref: it.Ref, Kind: it.Kind, Waits: it.Waits, Owner: it.Owner,
		Actor: it.Actor, Session: it.Session, NotedAt: it.NotedAt, AskedAt: it.AskedAt, FailedAt: it.FailedAt,
		Outcome: s.Outcome, Pointer: s.Pointer, SortedAt: second(s.At), KeptUntil: second(s.Keep),
		By: it.By, AnswerBy: it.AnswerBy, Prepared: it.Prepared, Approved: it.Approved, PartOf: it.PartOf,
		AnsweredAt: it.AnsweredAt, Origin: it.Origin, Key: it.Key, Former: it.Former,
	}
	it.Origin.Lines = ""
	return *it, nil
}

// Ask implements buffer.Buffer.
func (m *Memory) Ask(_ context.Context, session string, min int, at time.Time) ([]buffer.Item, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var found []int
	for i, it := range m.items {
		if it.Open() && it.Session == session && it.AskedAt.IsZero() {
			found = append(found, i)
		}
	}
	if len(found) == 0 || len(found) < min {
		return nil, nil
	}
	out := make([]buffer.Item, len(found))
	for n, i := range found {
		m.items[i].AskedAt = second(at)
		out[n] = m.items[i]
	}
	return out, nil
}

// EndSession implements buffer.Buffer.
func (m *Memory) EndSession(_ context.Context, e buffer.End) (buffer.End, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.items) == 0 {
		// Nobody added anything: there is no buffer to write a record into.
		return buffer.End{}, nil
	}
	e.At, e.Left = second(e.At), 0
	for _, it := range m.items {
		if it.Open() && it.Session == e.Session {
			e.Left++
		}
	}
	m.ends = append(m.ends, e)
	return e, nil
}

// Ends implements buffer.Buffer.
func (m *Memory) Ends(context.Context) ([]buffer.End, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.ends), nil
}

// Close implements buffer.Buffer.
func (m *Memory) Close() error { return nil }
