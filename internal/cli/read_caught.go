package cli

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/homes"
	"github.com/ostrenkiy/bycatch/internal/loop"
	"github.com/ostrenkiy/bycatch/internal/picture"
)

// What was caught in a stretch of time (issue 138). `prime --caught` counts it, and only reads, so a
// session may run it without asking. `digest` says the same where the repository is on the loop, and
// draws the picture as well: it writes a file, so it stays with the commands that need a yes.

// caughtSpan is the stretch of time when none is given.
const caughtSpan = 7 * 24 * time.Hour

// caught counts, for --since or a week.
func caught(c *Context) (*loop.Loop, loop.Caught, error) {
	length := caughtSpan
	if c.Has("since") {
		length = c.Duration("since")
		if c.Err() == nil && length < time.Minute {
			c.Fail(usagef("--since has to be a length of time of at least a minute, got %q", c.Str("since")).
				Hint("the time ends now and reaches that far back: --since 7d, --since 36h"))
		}
	}
	if err := c.Err(); err != nil {
		return nil, loop.Caught{}, err
	}
	l, err := c.Loop()
	if err != nil {
		return nil, loop.Caught{}, err
	}
	if l == nil {
		return nil, loop.Caught{}, loopOff(c)
	}
	n, err := l.Caught(c.Context(), c.Now().Add(-length), caughtPlace)
	var old *api.Error
	if errors.As(err, &old) && old.Code == api.CodeUsage && strings.Contains(old.Message, "no operation") {
		return nil, n, api.Errorf(api.CodeConflict, "the server of the inbox is older than this and cannot count yet").
			Hint("update the server first; notes and sorting go on as before")
	}
	if err == nil {
		n.Cleaned = groomCleaned(c, n.Since)
	}
	return l, n, err
}

func runCaught(c *Context) error {
	for _, other := range []string{"overview", "from", "limit", "max-tokens"} {
		if c.Has(other) {
			return usagef("--%s does not go with --caught, which takes --since", other)
		}
	}
	l, n, err := caught(c)
	if err != nil {
		return err
	}
	return printCaught(c, l, n)
}

// runCaughtDigest is digest in a repository on the loop.
func runCaughtDigest(c *Context) error {
	for _, other := range []string{"limit", "push"} {
		if c.Has(other) {
			return usagef("--%s is about the tracker of %s, and this repository keeps its tasks elsewhere", other, brand.Title)
		}
	}
	if !c.Has("picture") {
		if c.Has("caption") {
			return usagef("--caption is a line for the picture: it goes with --picture FILE")
		}
		l, n, err := caught(c)
		if err != nil {
			return err
		}
		return printCaught(c, l, n)
	}

	name, caption := c.Str("picture"), strings.TrimSpace(c.Str("caption"))
	switch {
	case !strings.EqualFold(path.Ext(name), ".png"):
		return usagef("--picture writes a PNG: give it a name that ends in .png")
	case strings.ContainsAny(caption, "\r\n\t"):
		return usagef("--caption is one line")
	case utf8.RuneCountInString(caption) > picture.CaptionMost:
		return usagef("--caption is longer than %d characters, and would be too small to read", picture.CaptionMost)
	case picture.Strange(caption) != "":
		return usagef("the typeface of the picture has no %q: leave it out of --caption", picture.Strange(caption))
	}
	_, n, err := caught(c)
	if err != nil {
		return err
	}
	if n.Noted == 0 {
		return api.Errorf(api.CodeNotFound, "nothing was caught %s, so there is no picture to draw", caughtTime(n)).
			Hint("a longer time may have something: %s", brand.Cmd("digest", "--since", "30d", "--picture", "FILE.png"))
	}
	things := "leftovers"
	if n.Noted == 1 {
		things = "leftover"
	}
	var png bytes.Buffer
	err = picture.Draw(&png, picture.Net{
		Caught:  n.Noted,
		Under:   things + " caught in " + caughtLength(n),
		Then:    strings.Join(caughtFate(n.Now, "in the net"), " · "),
		Caption: caption,
	})
	if err != nil {
		return err
	}
	// Never over a file that is there: the name may be a slip, and what it held would be gone.
	f, err := os.OpenFile(c.Path(name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, fs.ErrExist) {
		return api.Errorf(api.CodeConflict, "there is a file %s already, and it was left alone", name).Hint("give the picture another name")
	}
	if errors.Is(err, fs.ErrNotExist) {
		return api.Errorf(api.CodeNotFound, "there is no folder %s for the picture", filepath.Dir(c.Path(name))).Hint("name a folder that is there; none is made")
	}
	if err != nil {
		return err
	}
	_, err = f.Write(png.Bytes())
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}
	if c.JSON {
		return c.PrintJSON(struct {
			Picture string `json:"picture"`
			loop.Caught
		}{c.Path(name), n})
	}
	c.Printf("+ drew %s: %s caught %s\n", name, plural(n.Noted, things, things), caughtTime(n))
	holds := "It holds numbers only, no text of a note and no name of the project."
	if caption != "" {
		holds = "Besides the caption it holds numbers only, no text of a note."
	}
	c.Printf("%s Nothing was sent anywhere.\n", holds)
	return nil
}

func printCaught(c *Context, l *loop.Loop, n loop.Caught) error {
	if c.JSON {
		return c.PrintJSON(n)
	}
	if k := c.look(l.Who); k != nil {
		k.caught(n)
		c.show(k)
		return nil
	}
	c.Printf("%s", caughtText(n))
	return nil
}

// caughtLength is the stretch of time in words: "7 days".
func caughtLength(n loop.Caught) string {
	d := n.Until.Sub(n.Since).Truncate(time.Minute)
	if d%(24*time.Hour) == 0 {
		return plural(int(d/(24*time.Hour)), "day", "days")
	}
	return span(d)
}

func caughtTime(n loop.Caught) string {
	return fmt.Sprintf("in the last %s", strings.TrimPrefix(caughtLength(n), "1 "))
}

// caughtFate says what became of items, without the ways that none went. open is what one is
// that has not left.
func caughtFate(f loop.Fate, open string) []string {
	var out []string
	for _, part := range []struct {
		n    int
		what string
	}{{f.Home, "sent home"}, {f.Done, "done"}, {f.Dropped, "dropped"}, {f.Open, open}} {
		if part.n > 0 {
			out = append(out, fmt.Sprintf("%d %s", part.n, part.what))
		}
	}
	return out
}

// caughtText is the answer for an agent, which tells a person.
func caughtText(n loop.Caught) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s: what was caught %s, since %s\n", brand.Title, caughtTime(n), n.Since.Format(time.DateOnly))
	if n.Noted == 0 {
		b.WriteString("caught: nothing\n")
	} else {
		var kinds []string
		for _, k := range n.Kinds {
			name := "no kind yet"
			if k.Name != "" {
				name = loopKindName(k.Name)
			}
			kinds = append(kinds, fmt.Sprintf("%s %d", name, k.Items))
		}
		fmt.Fprintf(&b, "caught: %d (%s)\n", n.Noted, strings.Join(kinds, ", "))
		fmt.Fprintf(&b, "of these: %s\n", strings.Join(caughtFate(n.Now, "still in the net"), ", "))
	}
	if older := caughtFate(n.Older, ""); len(older) > 0 {
		fmt.Fprintf(&b, "noted earlier, and left in this time: %s\n", strings.Join(older, ", "))
	}
	if len(n.Places) > 0 {
		fmt.Fprintf(&b, "home was: %s\n", caughtPlaces(n))
	}
	fmt.Fprintf(&b, "in the net now, old ones included: %d", n.Open)
	if n.Waits > 0 {
		fmt.Fprintf(&b, ", %d of them for a person to settle", n.Waits)
	}
	b.WriteString("\n")
	if n.Unsent > 0 {
		fmt.Fprintf(&b, "not counted: %s on this computer that the server does not have yet\n", plural(n.Unsent, "note", "notes"))
	}
	fourth := ""
	for _, one := range n.Cleaned {
		about := "on " + one.At.Format(time.DateOnly)
		if len(one.Only) > 0 {
			about = "only " + readPlain(strings.Join(one.Only, ", ")) + ", " + about
		}
		fmt.Fprintf(&b, "cleaned up from this computer: %s before, %d after", plural(one.Before, "item", "items"), one.After)
		if one.Moved > 0 {
			fmt.Fprintf(&b, ", %d moved to another list", one.Moved)
		}
		fmt.Fprintf(&b, " (%s)\n", about)
		fourth = "\nA clean-up gets a fourth line: how long the list was, and how long it was afterwards."
	}
	fmt.Fprintf(&b, `
These are counts from this project's inbox, nothing is estimated. Whether an entry was finished at its home is not known here.
Tell the person in 3 short lines and no more: what was caught, what became of it, what is still in the net. Say so plainly when it was little.%s
Of what is still there give the number, and name only a question that waits for them. List the rest when they ask.
Only if they want a picture to share: %s draws one with the numbers and no text of a note. Put it beside the repository and not into it (../week.png), and say the whole path.
`, fourth, brand.Cmd("digest", "--picture", "FILE.png"))
	return b.String()
}

// caughtPlaces lists where things went, the first few by name.
func caughtPlaces(n loop.Caught) string {
	const most = 4
	var out []string
	rest := 0
	for i, p := range n.Places {
		if i < most {
			out = append(out, fmt.Sprintf("%s %d", cut(readPlain(p.Name), 60), p.Items))
		} else {
			rest += p.Items
		}
	}
	if rest > 0 {
		out = append(out, fmt.Sprintf("elsewhere %d", rest))
	}
	return strings.Join(out, ", ")
}

var caughtLine = regexp.MustCompile(`:\d+$`)

// caughtPlace names where a pointer leads: the tool of a web address, and of a file its folder, or
// the file where it holds many entries.
func caughtPlace(pointer string) string {
	if u, err := url.Parse(pointer); err == nil && u.Host != "" {
		host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
		for _, h := range homes.All() {
			if h.On(host) {
				return h.Name
			}
		}
		return host
	}
	file, part, _ := strings.Cut(strings.ReplaceAll(pointer, `\`, "/"), "#")
	if short := caughtLine.ReplaceAllString(file, ""); part != "" || short != file {
		return short
	}
	if dir := path.Dir(file); dir != "." {
		return dir
	}
	return file
}

// caught is the answer for a person at a terminal.
func (k *look) caught(n loop.Caught) {
	if n.Noted == 0 {
		k.mark(markEmpty)
		k.put(styleBold, "Nothing caught "+caughtTime(n)+".")
		k.put("", "\n")
	} else {
		k.mark(markCaught)
		k.put(styleBold, fmt.Sprintf("%d caught", n.Noted))
		k.put(styleQuiet, "   "+caughtTime(n))
		k.put("", "\n\n")
		for _, row := range []struct {
			m    mark
			n    int
			what string
		}{
			{markHome, n.Now.Home, "went home"},
			{markHome, n.Now.Done, "done on the spot"},
			{markEmpty, n.Now.Dropped, "dropped"},
			{markCaught, n.Now.Open, "still in the net"},
		} {
			if row.n > 0 {
				k.put("", "  ")
				k.mark(row.m)
				k.put("", fmt.Sprintf("%4d  %s\n", row.n, row.what))
			}
		}
	}
	k.put("", "\n")
	quiet := func(text string) { k.put(styleQuiet, k.fit(text, 0)+"\n") }
	if older := caughtFate(n.Older, ""); len(older) > 0 {
		quiet("Older ones  " + strings.Join(older, " · "))
	}
	if len(n.Places) > 0 {
		quiet("Home        " + caughtPlaces(n))
	}
	if n.Open > n.Now.Open || n.Waits > 0 {
		now := fmt.Sprintf("Net now     %d", n.Open)
		if n.Waits > 0 {
			now += fmt.Sprintf(", %s for you", plural(n.Waits, "waits", "wait"))
		}
		quiet(now)
	}
	for _, one := range n.Cleaned {
		quiet(fmt.Sprintf("Cleaned up  %s, then %d", plural(one.Before, "item", "items"), one.After))
	}
	if n.Unsent > 0 {
		quiet(plural(n.Unsent, "note", "notes") + " on this computer not counted: the server does not have it yet")
	}
	if n.Noted > 0 {
		quiet("Picture     " + brand.Cmd("digest", "--picture", "FILE.png"))
	}
}
