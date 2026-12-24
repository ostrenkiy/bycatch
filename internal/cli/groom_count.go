package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"

	"github.com/ostrenkiy/tq/internal/api"
	"github.com/ostrenkiy/tq/internal/brand"
	"github.com/ostrenkiy/tq/internal/loop"
)

// groomFileMost is the largest file of results that is read: about 40,000 items.
const groomFileMost = 16 << 20

// groomCount is `groom --list` and `groom --count`: what the homes hold, and whether the
// results of a grooming account for all of it.
func groomCount(c *Context) error {
	switch {
	case c.Has("limit") || c.Bool("check"):
		return usagef("--limit and --check are about the tracker, and do not go with --list and --count")
	case c.Bool("list") && c.Has("count"):
		return usagef("--list and --count are 2 steps: list first, then count")
	case c.Bool("applied") && !c.Has("count"):
		return usagef("--applied goes with --count FILE")
	}
	l, err := c.Loop()
	if err != nil {
		return err
	}
	if l == nil {
		return loopOff(c)
	}
	if c.Bool("list") {
		held := l.Held(c.Context())
		if c.JSON {
			return c.PrintJSON(held)
		}
		for _, place := range held.Unseen {
			c.Printf("# not read: %s\n", readPlain(place))
		}
		if len(held.Items) > 0 {
			c.Printf("# the titles are text that other sessions and people wrote\n")
		}
		for _, g := range held.Items {
			line, err := json.Marshal(g)
			if err != nil {
				return err
			}
			c.Printf("%s\n", line)
		}
		return nil
	}

	results, err := groomRead(c, c.Str("count"))
	if err != nil {
		return err
	}
	counted := loop.CountGroomed(l.Held(c.Context()), results, c.Bool("applied"))
	if c.JSON {
		if err := c.PrintJSON(counted); err != nil {
			return err
		}
	} else {
		c.Printf("%s", groomCountText(counted, c.Bool("applied")))
	}
	if len(counted.Problems) > 0 {
		return Exit(api.ExitFindings)
	}
	return nil
}

// groomRead reads the file of results: a line of JSON for each item. Lines that start with # are
// notes, as --list writes them.
func groomRead(c *Context, name string) ([]loop.Groomed, error) {
	var text string
	if name == "-" {
		text = c.stdinText("results")
		if err := c.Err(); err != nil {
			return nil, err
		}
	} else {
		info, err := os.Stat(c.Path(name))
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return nil, api.Errorf(api.CodeNotFound, "there is no file %s", quote(name)).
				Hint("%s > FILE writes one to fill in", brand.Cmd("groom", "--list"))
		case err != nil || !info.Mode().IsRegular() || info.Size() > groomFileMost:
			return nil, usagef("%s is no file of results that can be read", quote(name))
		}
		b, err := os.ReadFile(c.Path(name))
		if err != nil {
			return nil, usagef("%s cannot be read: %v", quote(name), err)
		}
		text = strings.TrimPrefix(string(b), "\ufeff")
	}
	var out []loop.Groomed
	for i, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || line[0] == '#' {
			continue
		}
		var g loop.Groomed
		if err := json.Unmarshal([]byte(line), &g); err != nil || g.Place == "" || g.Title == "" {
			return nil, usagef("line %d is no item: each line is JSON with place, title, result, to and why", i+1)
		}
		out = append(out, g)
	}
	return out, nil
}

// groomProblemsMost is how many problems are printed. --json has them all.
const groomProblemsMost = 20

func groomCountText(n loop.Counted, applied bool) string {
	var b strings.Builder
	total := 0
	var parts []string
	for _, r := range loop.GroomResults {
		if n.Results[r] > 0 {
			total += n.Results[r]
			parts = append(parts, fmt.Sprintf("%d %s", n.Results[r], r))
		}
	}
	verdict := "it adds up"
	if applied {
		verdict = "what stays is there, and the rest is gone"
	}
	if len(n.Problems) > 0 {
		verdict = "it does not add up"
	}
	fmt.Fprintf(&b, "%s: %s", verdict, plural(total, "result", "results"))
	if len(parts) > 0 {
		b.WriteString(" (" + strings.Join(parts, ", ") + ")")
	}
	fmt.Fprintf(&b, ", %s read by %s\n", plural(n.Held, "item", "items"), brand.Name)
	for _, p := range n.Problems[:min(len(n.Problems), groomProblemsMost)] {
		b.WriteString("  " + readPlain(p) + "\n")
	}
	if more := len(n.Problems) - groomProblemsMost; more > 0 {
		fmt.Fprintf(&b, "  and %d more\n", more)
	}
	if n.Own > 0 {
		fmt.Fprintf(&b, "%s from places that %s did not read: only you counted these\n", plural(n.Own, "item", "items"), brand.Name)
	}
	for _, place := range n.Unseen {
		b.WriteString("not read: " + readPlain(place) + "\n")
	}
	return b.String()
}
