// Package lookback prepares old conversations for an agent that looks for what was mentioned in
// them and never done. It sorts the records of this computer by project, says how much there is to
// read, takes out repeats and secrets, and hands the rest over in parts that fit into one answer
// of a command.
//
// It judges nothing. Searching the records for telling words was tried and found three of ten
// things that an agent found by reading (issue 128). So everything the two sides said is in the
// parts, and where something was shortened or left out the part says so.
//
// Nothing is written anywhere. Each call reads the records again and arrives at the same parts,
// because the time up to which it reads is given.
package lookback

import (
	"context"
	"errors"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/ostrenkiy/bycatch/internal/project"
	"github.com/ostrenkiy/bycatch/internal/record"
	"github.com/ostrenkiy/bycatch/internal/secret"
)

// Request says what to look at.
type Request struct {
	Places []record.Place
	// Since and Until bound the time of a message. Until makes a later call arrive at the same
	// parts although sessions go on meanwhile.
	Since, Until time.Time
	// Without is a session that is left out: the one that asks.
	Without string
	// Only, when set, is the one project to prepare, by its name or directory. What is certainly
	// about another one is then not read to the end.
	Only string
	// Zone is the time zone of the days and hours in the parts.
	Zone *time.Location
}

// Project is what the records hold about one project.
type Project struct {
	Name string    `json:"name"`
	Dir  string    `json:"dir"`
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
	// Sessions and Messages count what is in the parts.
	Sessions int `json:"sessions"`
	Messages int `json:"messages"`
	// Tokens is an estimate of what reading all parts takes.
	Tokens int `json:"tokens"`
	// Repeats are messages that stood in the records more than once, Hidden the places where
	// something looked like a secret, and Shortened the long pastes and code that were cut.
	Repeats   int `json:"repeats"`
	Hidden    int `json:"hidden"`
	Shortened int `json:"shortened"`

	Parts []Part `json:"-"`
}

// Survey is everything that was found.
type Survey struct {
	// Projects are sorted by how much there is to read, most first.
	Projects []*Project
	// Unread counts records and directories that could not be read.
	Unread int
}

type conversation struct {
	id, harness string
	messages    []record.Message
}

// Look reads the records.
func Look(ctx context.Context, req Request) (*Survey, error) {
	roots := &rootFinder{known: map[string]string{}}
	files, unread := record.Changed(req.Places, req.Since)
	read := make([][]record.Message, len(files))
	failed := make([]bool, len(files))
	var wg sync.WaitGroup
	work := make(chan int)
	for range min(runtime.GOMAXPROCS(0), 8) {
		wg.Go(func() {
			for i := range work {
				err := record.Read(files[i], func(m record.Message) error {
					if req.Only != "" && len(read[i]) == 0 && !maybe(roots.repository(m.Dir), req.Only) {
						return record.Stop
					}
					if ctx.Err() != nil {
						return ctx.Err()
					}
					// Every message says where it stood, also one that is too old to be shown.
					if m.At.Before(req.Since) || m.At.After(req.Until) || m.Session == req.Without && req.Without != "" {
						m.Text = ""
					}
					read[i] = append(read[i], m)
					return nil
				})
				failed[i] = err != nil && !errors.Is(err, context.Canceled)
			}
		})
	}
	for i := range files {
		work <- i
	}
	close(work)
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	byRoot := map[string][]*conversation{}
	for i, messages := range read {
		if failed[i] {
			unread++ // what could be read of it is still used
		}
		root := roots.of(messages)
		one := map[string]*conversation{}
		for _, m := range messages {
			if m.Text == "" {
				continue
			}
			c := one[m.Session]
			if c == nil {
				c = &conversation{id: m.Session, harness: files[i].Harness}
				one[m.Session] = c
				byRoot[root] = append(byRoot[root], c)
			}
			c.messages = append(c.messages, m)
		}
	}
	s := &Survey{Unread: unread}
	for root, conversations := range byRoot {
		if req.Only != "" && !maybe(root, req.Only) {
			continue
		}
		if p := prepare(root, conversations, req.Zone); p.Messages > 0 {
			s.Projects = append(s.Projects, p)
		}
	}
	sort.Slice(s.Projects, func(i, j int) bool {
		a, b := s.Projects[i], s.Projects[j]
		if a.Tokens != b.Tokens {
			return a.Tokens > b.Tokens
		}
		return a.Dir < b.Dir
	})
	name(s.Projects)
	return s, nil
}

// Find returns the projects that a name or a directory can mean: one, several when a name is short
// for more than one, or none.
func (s *Survey) Find(name string) []*Project {
	var out []*Project
	want := slashed(name)
	for _, p := range s.Projects {
		if strings.EqualFold(p.Name, name) || slashed(p.Dir) == want {
			return []*Project{p}
		}
		if strings.HasSuffix(slashed(p.Dir), "/"+want) {
			out = append(out, p)
		}
	}
	return out
}

// slashed is a path in the form in which two are compared.
func slashed(path string) string {
	return strings.TrimRight(strings.ToLower(strings.ReplaceAll(path, `\`, "/")), "/")
}

// name calls each project by its directory, with as many of those above it as it takes to tell it
// from the others.
func name(projects []*Project) {
	above := map[*Project]int{}
	for {
		count := map[string]int{}
		for _, p := range projects {
			p.Name = lastOf(p.Dir, above[p]+1)
			count[strings.ToLower(p.Name)]++
		}
		again := false
		for _, p := range projects {
			if count[strings.ToLower(p.Name)] > 1 && lastOf(p.Dir, above[p]+2) != p.Name {
				above[p]++
				again = true
			}
		}
		if !again {
			return
		}
	}
}

// lastOf is the last n names of a path.
func lastOf(dir string, n int) string {
	names := strings.FieldsFunc(dir, func(r rune) bool { return r == '/' || r == '\\' })
	if len(names) == 0 {
		return "no-directory"
	}
	return line(strings.Join(names[max(0, len(names)-n):], "/"))
}

// rootFinder remembers which project a directory belongs to.
type rootFinder struct {
	mu    sync.Mutex
	known map[string]string
}

// repository is the top of the repository that a directory lies in, or nothing.
func (r *rootFinder) repository(dir string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	root, known := r.known[dir]
	if !known {
		root = repository(dir)
		r.known[dir] = root
	}
	return root
}

// maybe reports whether a project in this directory can be the one that is asked for: its name is
// the end of its path. A directory in no repository says nothing yet.
func maybe(root, only string) bool {
	if root == "" {
		return true
	}
	return strings.HasSuffix(slashed(root), slashed(only))
}

// of is the project of a session: the first repository it worked in, or the directory it began in
// where there was none. A session often starts above its repository.
func (r *rootFinder) of(messages []record.Message) string {
	first := ""
	for _, m := range messages {
		if m.Dir == "" {
			continue
		}
		if root := r.repository(m.Dir); root != "" {
			return root
		}
		if first == "" {
			first = m.Dir
		}
	}
	return first
}

// repository is the top of the repository that a directory lies in, the same for all its
// worktrees, or nothing. A directory that is gone is looked for from the nearest one above it.
func repository(dir string) string {
	if !filepath.IsAbs(dir) {
		return ""
	}
	root, inside, err := project.RepoAbove(dir)
	if err != nil || !inside {
		return ""
	}
	if filepath.Base(root) == ".git" {
		root = filepath.Dir(root)
	}
	return root
}

// prepare makes the parts of one project.
func prepare(dir string, conversations []*conversation, zone *time.Location) *Project {
	p := &Project{Dir: dir}
	// Records are gone through from old to new, so that of a repeated message the first counts:
	// the day something was said is the day it was said first.
	var all []*record.Message
	for _, c := range conversations {
		for i := range c.messages {
			all = append(all, &c.messages[i])
		}
	}
	slices.SortStableFunc(all, func(a, b *record.Message) int { return a.At.Compare(b.At) })

	seen := map[string]bool{}
	var secrets []string
	for _, m := range all {
		m.Text = readable(m.Text)
		if copied(seen, m) {
			m.Text = ""
			p.Repeats++
			continue
		}
		text, found := secret.Mask(m.Text)
		secrets = append(secrets, found...)
		p.Hidden += len(found)
		var cuts int
		m.Text, cuts = shorten(text, m.Person)
		p.Shortened += cuts
	}
	slices.Sort(secrets)
	secrets = slices.Compact(secrets)
	// The longest first, so that no rest of one stays where a shorter one is part of it.
	slices.SortStableFunc(secrets, func(a, b string) int { return len(b) - len(a) })

	var kept []*conversation
	for _, c := range joined(conversations) {
		var messages []record.Message
		for _, m := range c.messages {
			if m.Text == "" {
				continue
			}
			var n int
			m.Text, n = secret.Elsewhere(m.Text, secrets)
			p.Hidden += n
			messages = append(messages, m)
			if p.From.IsZero() || m.At.Before(p.From) {
				p.From = m.At
			}
			if m.At.After(p.To) {
				p.To = m.At
			}
		}
		if len(messages) > 0 {
			c.messages = messages
			kept = append(kept, c)
			p.Messages += len(messages)
		}
	}
	p.Sessions = len(kept)
	// The newest first: whoever stops early has read what is freshest, and has seen what was done
	// before reading that somebody wanted it.
	slices.SortStableFunc(kept, func(a, b *conversation) int {
		if n := b.last().Compare(a.last()); n != 0 {
			return n
		}
		return strings.Compare(a.id, b.id)
	})
	p.Parts = split(kept, zone)
	for _, part := range p.Parts {
		p.Tokens += Tokens(part.Text)
	}
	return p
}

func (c *conversation) last() time.Time { return c.messages[len(c.messages)-1].At }

// joined puts the records of one session together: one that was resumed can have several files.
func joined(conversations []*conversation) []*conversation {
	byID := map[string]*conversation{}
	var out []*conversation
	for _, c := range conversations {
		if first := byID[c.id]; first != nil && c.id != "" {
			first.messages = append(first.messages, c.messages...)
			continue
		}
		byID[c.id] = c
		out = append(out, c)
	}
	for _, c := range out {
		slices.SortStableFunc(c.messages, func(a, b record.Message) int { return a.At.Compare(b.At) })
	}
	return out
}

// repeatLength is from how many characters on the same words count as a repeat at another time as
// well. "Yes, please" is an answer each time.
const repeatLength = 80

// copied reports whether a message stood in the records before. A session that was resumed or
// forked has the messages of the first one with their old times, and a scheduled task sends the
// same words each time.
func copied(seen map[string]bool, m *record.Message) bool {
	side := "agent "
	if m.Person {
		side = "person "
	}
	keys := []string{side + m.At.UTC().Format(time.RFC3339Nano) + " " + m.Text}
	if len(m.Text) >= repeatLength {
		keys = append(keys, side+m.Text)
	}
	was := false
	for _, k := range keys {
		was = was || seen[k]
		seen[k] = true
	}
	return was
}
