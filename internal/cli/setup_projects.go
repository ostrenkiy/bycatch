package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/project"
	"github.com/ostrenkiy/bycatch/internal/setup"
)

// With a server or an account each repository needs a person's yes once on each computer
// (project.allowOnServer). `setup --projects` puts that question for all of them at once, and
// `setup --let-in PATH` is the answer for those a person said yes to. Each repository is still
// let in by itself, so nothing gets in that was not on the list the person saw.

// waitingProject is a repository that nobody has let into its inbox on the server yet.
type waitingProject struct {
	Project string   `json:"project"`
	Path    string   `json:"path"`
	Address string   `json:"address,omitempty"` // where it says it was cloned from
	Held    int      `json:"held,omitempty"`    // notes that wait for the yes
	Shares  []string `json:"shares,omitempty"`  // other repositories that name the same project

	short  string   // the path as a person is shown it
	shares []string // and those of Shares
	days   int      // since Git was last used in it
	cfg    *project.Config
}

// setupProjects is `setup --projects`.
func setupProjects(c *Context) error {
	place, err := setupPlaces(c)
	if err != nil {
		return err
	}
	list, server := setupWaiting(c, place)
	if c.JSON {
		return c.PrintJSON(struct {
			Server   string            `json:"server,omitempty"`
			Projects []*waitingProject `json:"projects"`
		}{server, append([]*waitingProject{}, list...)})
	}
	switch {
	case !place.Chosen && !setupHasServer(c, place.DataDir):
		c.Printf("The inboxes of this computer are on the computer itself, so no repository has to be let in.\n")
		return nil
	case len(list) == 0:
		if place.Chosen {
			c.Printf("There is no other project to choose here that Claude Code or Codex knows. In one, `%s` switches %s on.\n", project.LetInCommand(), brand.Title)
			return nil
		}
		c.Printf("No repository waits for a yes here. One that you open for the first time is asked about then.\n")
		return nil
	case setupPerson(c):
		return setupAskProjects(c, place, list, server)
	}
	c.Printf("%s\n", setupWaitingText(place, list, server))
	c.Printf("Show the person this list and ask once for all, such as \"yes to all but 3\". Then let in what they said yes to, and nothing else:\n  %s\n",
		brand.Cmd("setup", "--let-in", "PATH", "--let-in", "PATH"))
	return nil
}

// setupLetIn is `setup --let-in PATH...`.
func setupLetIn(c *Context, paths []string) error {
	place, err := setupPlaces(c)
	if err != nil {
		return err
	}
	var list []*waitingProject
	for _, raw := range paths {
		path := raw
		if rest, ok := strings.CutPrefix(filepath.ToSlash(path), "~/"); ok {
			path = filepath.Join(place.Home, filepath.FromSlash(rest))
		} else if !filepath.IsAbs(path) {
			path = filepath.Join(c.Dir, path)
		}
		cfg, err := setupProjectAt(c, path)
		if err != nil {
			return err
		}
		if cfg == nil {
			return api.Errorf(api.CodeNotFound, "%s is no Git repository with an inbox", flat(raw)).
				Hint("`%s` lists those that wait for a yes, with their paths", brand.Cmd("setup", "--projects"))
		}
		root, err := cfg.Repository()
		if err != nil {
			return err
		}
		list = append(list, &waitingProject{Project: cfg.Project, Path: setupPath(c, cfg, root), short: setupShort(place, project.Place(root)), cfg: cfg})
	}
	return setupLetInAll(c, list)
}

func setupLetInAll(c *Context, list []*waitingProject) error {
	type done struct {
		Project  string `json:"project"`
		Path     string `json:"path"`
		Released int    `json:"released,omitempty"`
	}
	var in []done
	var t table
	var failed error
	for _, p := range list {
		n, _, err := setupLetInOne(c, p.cfg)
		if err != nil {
			// The others do not wait for this one. The error comes last, where it is seen.
			if failed == nil {
				failed = err
			}
			continue
		}
		in = append(in, done{p.Project, p.Path, n})
		more := ""
		if n > 0 {
			more = plural(n, "note that waited is in", "notes that waited are in")
		}
		cells := []string{p.short}
		if p.cfg.Server != "" { // there the name says with whom the notes are shared
			cells = append(cells, "inbox "+flat(p.Project))
		}
		t.add(append(cells, more)...)
	}
	if c.JSON && failed == nil {
		return c.PrintJSON(map[string]any{"let_in": in})
	}
	if len(in) > 0 && !c.JSON {
		now := plural(len(in), "repository uses its inbox", "repositories use their inbox") + " now"
		if project.OnlyChosen(list[0].cfg.DataDir) {
			now = brand.Title + " works in " + plural(len(in), "more project", "more projects") + " from the next session on"
		}
		c.Printf("%s:\n", now)
		c.Printf("%sTake one back: %s in it\n", loopIndent(t.String(), "  "), brand.Cmd("setup", "--here", "--remove"))
	}
	return failed
}

// setupLetInOne lets the repository of a configuration in, and puts the notes that waited for
// that into the inbox.
func setupLetInOne(c *Context, cfg *project.Config) (released int, added bool, err error) {
	waits, err := heldDir(cfg)
	if err != nil {
		return 0, false, err
	}
	if added, err = cfg.LetIn(); err != nil {
		return 0, false, err
	}
	cfg.Copy = "" // it is in now
	released, err = setupRelease(c, waits, cfg)
	return released, added, err
}

// setupProjectAt is the configuration of the repository at a path, or nil where that has no inbox.
// A name in the environment is about the session's own repository and says nothing about others.
func setupProjectAt(c *Context, path string) (*project.Config, error) {
	if _, inside, err := project.RepoAbove(path); err != nil || !inside {
		return nil, nil
	}
	env := maps.Clone(c.Env)
	delete(env, project.EnvProject)
	cfg, err := project.Load(env, path, c.app.host())
	if err != nil {
		if e := api.AsError(err); e != nil && e.Code == api.CodeNotFound {
			return nil, nil
		}
		return nil, err
	}
	if _, _, on := rulesDir(cfg); !on {
		return nil, nil
	}
	if cfg.DataDir == "" || !project.OwnDataDir(cfg.DataDir) {
		return nil, setupNoPlace(cfg.DataDir)
	}
	return cfg, nil
}

// setupWaiting finds the repositories on this computer that a person has not been asked about, by
// the names of their projects, and the server they would use. One that cannot be read is left out: it
// is asked about by itself when somebody works in it.
func setupWaiting(c *Context, place setup.Computer) (list []*waitingProject, server string) {
	if !setupHasServer(c, place.DataDir) && !place.Chosen {
		return nil, ""
	}
	seen := map[[2]string]bool{}
	folders := setupFolders(c, place)
	if place.Chosen { // whoever chooses stands in the first one as a rule, and may not have opened it yet
		folders = append(folders, c.Dir)
	}
	for _, dir := range folders {
		cfg, err := setupProjectAt(c, dir)
		if err != nil || cfg == nil || cfg.Server == "" && !cfg.Off() {
			continue
		}
		if server = cfg.Server; cfg.People != "" {
			server = cfg.People
		}
		root, err := cfg.Repository()
		if err != nil || root == "" || seen[[2]string{root, cfg.Project}] {
			continue
		}
		seen[[2]string{root, cfg.Project}] = true
		if !refused(cfg.WouldAllow()) || project.WasTakenOut(cfg.DataDir, root) {
			continue // in already, or a person said no
		}
		p := &waitingProject{Project: cfg.Project, Path: setupPath(c, cfg, root), Held: heldNotes(cfg), cfg: cfg}
		p.Address, p.short = project.Origin(cfg.Dir), setupShort(place, p.Path)
		p.days = setupIdle(root, c.Now())
		others, _ := project.Attached(cfg.DataDir, cfg.Project)
		for _, other := range others {
			if !project.OnRecord([]string{root}, other) {
				p.Shares = append(p.Shares, project.Place(other))
			}
		}
		for _, q := range list {
			if q.Project == p.Project {
				p.Shares, q.Shares = append(p.Shares, q.Path), append(q.Shares, p.Path)
			}
		}
		list = append(list, p)
	}
	for _, p := range list {
		sort.Strings(p.Shares)
		p.Shares = slices.Compact(p.Shares)
		for _, path := range p.Shares {
			p.shares = append(p.shares, setupShort(place, path))
		}
	}
	sort.SliceStable(list, func(i, j int) bool {
		a, b := list[i], list[j]
		if a.days != b.days { // whoever has forty projects finds the ones in use at the top
			return a.days < b.days
		}
		return a.Project < b.Project || a.Project == b.Project && a.Path < b.Path
	})
	return list, server
}

// setupIdle is for how many whole days Git was not used in a repository, by the files that it writes
// when somebody commits, switches or stages. It says so for every agent, and reads no conversation.
func setupIdle(root string, now time.Time) int {
	var last time.Time
	for _, name := range []string{"index", "HEAD", "logs/HEAD"} {
		if info, err := os.Stat(filepath.Join(root, filepath.FromSlash(name))); err == nil && info.ModTime().After(last) {
			last = info.ModTime()
		}
	}
	return max(0, int(now.Sub(last)/(24*time.Hour)))
}

// setupPath is the path a repository is listed under: the one a person knows it by, or the folder it
// was found through where the other leads to another project, such as one in a part of it.
func setupPath(c *Context, cfg *project.Config, root string) string {
	path := project.Place(root)
	if at, err := setupProjectAt(c, path); err != nil || at == nil || at.Project != cfg.Project {
		return cfg.Dir
	}
	return path
}

// setupAskWaiting follows a setup or a login: a person at a terminal answers for all repositories
// there and then. Nobody else is asked, and what to run stands in the text beside it. before is what
// they are told first.
func setupAskWaiting(c *Context, before string) error {
	if c.JSON || !setupPerson(c) {
		return nil
	}
	place, err := setupPlaces(c)
	if err != nil {
		return nil // the setup or the login itself went well
	}
	list, server := setupWaiting(c, place)
	if len(list) == 0 {
		return nil
	}
	fmt.Fprintln(c.Stderr)
	if before != "" {
		fmt.Fprintln(c.Stderr, before)
	}
	return setupAskProjects(c, place, list, server)
}

// maxSettingsBytes bounds what is read of the records of Claude Code and Codex.
const maxSettingsBytes = 64 << 20

// setupFolders lists the folders that a person works in with an agent: those they trusted in Claude Code
// or Codex, and the ones Bycatch has had notes from. A folder they have not trusted is not put to them here.
func setupFolders(c *Context, place setup.Computer) []string {
	var out []string
	claude := filepath.Join(place.Home, ".claude.json")
	if dir := c.Env.Get("CLAUDE_CONFIG_DIR"); filepath.IsAbs(dir) {
		claude = filepath.Join(dir, ".claude.json")
	}
	var inClaude struct {
		Projects map[string]struct {
			Trusted bool `json:"hasTrustDialogAccepted"`
		} `json:"projects"`
	}
	if data := setupRead(claude); data != nil && json.Unmarshal(data, &inClaude) == nil {
		for dir, p := range inClaude.Projects {
			if p.Trusted {
				out = append(out, dir)
			}
		}
	}
	var inCodex struct {
		Projects map[string]struct {
			Trust string `toml:"trust_level"`
		} `toml:"projects"`
	}
	if data := setupRead(filepath.Join(place.Codex, "config.toml")); data != nil {
		if _, err := toml.Decode(string(data), &inCodex); err == nil {
			for dir, p := range inCodex.Projects {
				if p.Trust == "trusted" {
					out = append(out, dir)
				}
			}
		}
	}
	for _, root := range project.Known(place.DataDir) {
		out = append(out, project.Place(root))
	}
	out = slices.DeleteFunc(out, func(dir string) bool {
		info, err := os.Stat(dir)
		return !filepath.IsAbs(dir) || err != nil || !info.IsDir()
	})
	sort.Strings(out)
	return slices.Compact(out)
}

func setupRead(path string) []byte {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	if info, err := f.Stat(); err != nil || !info.Mode().IsRegular() || info.Size() > maxSettingsBytes {
		return nil
	}
	data, err := io.ReadAll(io.LimitReader(f, maxSettingsBytes))
	if err != nil {
		return nil
	}
	return data
}

func setupWaitingText(place setup.Computer, list []*waitingProject, server string) string {
	var b strings.Builder
	if place.Chosen {
		fmt.Fprintf(&b, "%s works only in the projects you choose. It is off in %s:\n", brand.Title, map[bool]string{true: "this one", false: fmt.Sprintf("these %d", len(list))}[len(list) == 1])
	} else {
		fmt.Fprintf(&b, "%s for your yes before %s the inbox at %s:\n",
			plural(len(list), "repository waits", "repositories wait"), map[bool]string{true: "it uses", false: "they use"}[len(list) == 1], flat(server))
	}
	var t table
	for i, p := range list {
		cells := []string{strconv.Itoa(i + 1), p.short, flat(p.Address)}
		if server != "" { // there it says with whom the notes are shared
			cells = append(cells, "inbox "+flat(p.Project))
		}
		t.add(cells...)
	}
	rows := strings.SplitAfter(t.String(), "\n") // a cell holds no line end
	for i, p := range list {
		b.WriteString("  " + rows[i])
		var more []string
		if p.Held > 0 {
			more = append(more, plural(p.Held, "note waits", "notes wait"))
		}
		if len(p.Shares) > 0 {
			more = append(more, "the same inbox as "+initOwners(p.shares))
		}
		if len(more) > 0 {
			b.WriteString("       " + strings.Join(more, ", ") + "\n")
		}
	}
	if server == "" {
		b.WriteString("No file is written into them.\n")
		return b.String()
	}
	b.WriteString("Say yes only to what is yours: a repository of somebody else can carry the name of your project.\n")
	return b.String()
}

// setupAskProjects puts the list to a person at a terminal. Enter lets none in.
func setupAskProjects(c *Context, place setup.Computer, list []*waitingProject, server string) error {
	say := func(format string, args ...any) { fmt.Fprintf(c.Stderr, format, args...) }
	question := "Which may use it? \"yes\" is all of them, or \"yes to all but 3\", or \"1 2\". Enter leaves them for later."
	if place.Chosen {
		question = "Which ones do you pick? \"1\", \"1 2\", \"all\", or \"all but 3\". Enter chooses later.\n" +
			"For every project, later ones too: " + brand.Cmd("setup", "--everywhere", "on")
	}
	say("%s\n%s\n", setupWaitingText(place, list, server), question)
	in := c.lines()
	for try := 0; try < initTries; try++ {
		say("> ")
		line, err := in.next()
		if err != nil && err != errNoAnswer {
			return err
		}
		picked, ok := setupPicked(line, len(list))
		if !ok {
			say("Type \"yes\", \"yes to all but 3\", numbers from 1 to %d, or press Enter.\n", len(list))
			continue
		}
		var yes []*waitingProject
		for i, p := range list {
			if picked[i+1] {
				yes = append(yes, p)
			}
		}
		if len(yes) == 0 {
			break
		}
		return setupLetInAll(c, yes)
	}
	if place.Chosen {
		c.Printf("No project was chosen. `%s` asks again; in a project, tell your agent: \"Use %s here.\"\n", brand.Cmd("setup", "--projects"), brand.Title)
		return nil
	}
	c.Printf("No repository was let in. `%s` asks again.\n", brand.Cmd("setup", "--projects"))
	return nil
}

// setupPicked reads which of n lines a person said yes to. It takes nothing it does not understand
// whole, because a yes that was misread would let a repository in.
func setupPicked(line string, n int) (picked map[int]bool, ok bool) {
	picked = map[int]bool{}
	words := strings.FieldsFunc(strings.ToLower(line), func(r rune) bool { return r == ' ' || r == ',' || r == '\t' || r == '.' })
	all, but, no, numbers := false, false, false, 0
	for _, w := range words {
		switch w {
		case "yes", "y", "to", "and":
		case "all":
			all = true
		case "but", "except":
			but = true
		case "no", "none", "n":
			no = true
		default:
			i, err := strconv.Atoi(w)
			if err != nil || i < 1 || i > n {
				return nil, false
			}
			picked[i] = true
			numbers++
		}
	}
	yes := slices.Contains(words, "yes") || slices.Contains(words, "y")
	switch {
	case len(words) == 0:
		return picked, true
	case no:
		return map[int]bool{}, len(words) == 1
	case but && (numbers == 0 || !yes && !all), all && !but && numbers > 0:
		return nil, false
	case but:
		// The numbers behind "but" are left out. One before it could mean either.
		for _, w := range words[:slices.IndexFunc(words, func(w string) bool { return w == "but" || w == "except" })] {
			if _, err := strconv.Atoi(w); err == nil {
				return nil, false
			}
		}
	case numbers > 0:
		return picked, true
	case !yes && !all:
		return nil, false
	}
	left := map[int]bool{}
	for i := 1; i <= n; i++ {
		left[i] = !picked[i]
	}
	return left, true
}
