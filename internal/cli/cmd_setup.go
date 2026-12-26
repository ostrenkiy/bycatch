package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/pflag"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/client"
	"github.com/ostrenkiy/bycatch/internal/homes"
	"github.com/ostrenkiy/bycatch/internal/project"
	"github.com/ostrenkiy/bycatch/internal/rules"
	"github.com/ostrenkiy/bycatch/internal/setup"
)

func init() {
	register(&Command{
		Name:    "setup",
		Summary: "set this computer up, without a file in any repository",
		Help:    setupHelp,
		Flags: func(f *pflag.FlagSet) {
			f.StringArray("home", nil, "")
			f.String("tasks", "", "")
			f.String("decisions", "", "")
			f.String("ask-first", "", "")
			f.String("only", "", "")
			f.Bool("no-allow", false, "")
			f.Bool("here", false, "")
			f.Bool("apart", false, "")
			f.String("login", "", "")
			f.String("everywhere", "", "")
			f.Bool("projects", false, "")
			f.StringArray("let-in", nil, "")
			f.StringArray("trust", nil, "")
			f.Bool("remove", false, "")
			f.Bool("keep-program", false, "")
		},
		Run: runSetup,
	})
}

const setupHelp = `usage: {cmd} setup [--tasks HOME] [--decisions HOME] [--home KIND=HOME]...
       [--ask-first KINDS] [--only claude|codex] [--no-allow] [--login ADDRESS]
       {cmd} setup --here [--apart] [the same choices]
       {cmd} setup --projects, or --let-in PATH..., or --trust ADDRESS...

Sets this computer up. It works in the projects you choose and is silent in all
others. No file goes into a repository; one with a {file} keeps its own.

  --tasks HOME      where tasks and ideas go; --decisions: decisions and facts
  --home KIND=HOME  {homes}
  --ask-first KINDS you say yes before these are filed: task,idea; all; none
  --only WHAT       claude or codex alone; --no-allow: no permission entries
  --login ADDRESS   sign in there as well: one inbox for all your computers
  --here            switch it on in this repository, or give it its own homes;
                    --apart: a second copy gets its own inbox
  --projects        lists projects to choose, and lets none in without your yes
  --everywhere on   all repositories, later ones too; off: only those you choose
  --trust ADDRESS   for a new machine in a cloud: what is cloned from there may
                    use its inbox. HOST/ann/site=PROJECT, or HOST/ann/* for all
  --remove          with --here or --trust: that one. Alone: all but your notes,
                    the installed program too, unless --keep-program is there
`

func runSetup(c *Context) error {
	if err := c.Err(); err != nil {
		return err
	}
	choices, err := initChoices(c)
	if err != nil {
		return err
	}
	if err := c.Err(); err != nil {
		return err
	}
	here, remove, trust := c.Bool("here"), c.Bool("remove"), c.Has("trust")
	list, letIn := c.Bool("projects"), c.Has("let-in")
	others := []string{"login", "home", "tasks", "decisions", "ask-first", "only", "no-allow", "everywhere", "here", "apart", "trust", "remove", "keep-program"}
	not := func(why string, names ...string) error {
		for _, name := range names {
			if c.Has(name) {
				return usagef("--%s means nothing %s", name, why).Hint("leave it out; %s says what goes together", brand.Cmd("setup", "--help"))
			}
		}
		return nil
	}
	switch {
	case list:
		err = not("with --projects", append(others, "let-in")...)
	case letIn:
		err = not("with --let-in", others...)
	case trust:
		err = not("with --trust", "login", "here", "home", "tasks", "decisions", "ask-first", "only", "no-allow", "everywhere", "apart", "keep-program")
	case remove:
		err = not("with --remove", "login", "home", "tasks", "decisions", "ask-first", "only", "no-allow", "everywhere", "apart")
		if err == nil && here {
			err = not("with --here", "keep-program")
		}
	case here:
		err = not("with --here", "login", "only", "no-allow", "everywhere", "keep-program")
	default:
		err = not("without --here", "apart")
		if err == nil {
			err = not("without --remove", "keep-program")
		}
	}
	switch {
	case err != nil:
		return err
	case list:
		return setupProjects(c)
	case letIn:
		return setupLetIn(c, c.Strs("let-in"))
	case trust:
		return setupTrust(c, remove)
	case here && remove:
		return setupLeave(c)
	case here:
		return setupHere(c, choices)
	case remove:
		return setupRemove(c)
	}
	return setupComputer(c, choices)
}

// setupPlaces finds the data directory and where the two harnesses keep the user's own files.
func setupPlaces(c *Context) (setup.Computer, error) {
	home := project.HomeDir(c.Env)
	if home == "" || !filepath.IsAbs(home) {
		return setup.Computer{}, api.Errorf(api.CodeUsage, "your home directory is not known here, and your settings of Claude Code and Codex are in it").
			Hint("run `%s` in a terminal of your own", brand.Cmd("setup"))
	}
	dataDir, err := project.DataDir(c.Env, c.Dir)
	if err != nil {
		return setup.Computer{}, err
	}
	if !project.OwnDataDir(dataDir) {
		return setup.Computer{}, setupNoPlace(dataDir)
	}
	place := setup.Computer{Home: home, DataDir: dataDir, Claude: filepath.Join(home, ".claude"), Codex: filepath.Join(home, ".codex"), Chosen: project.OnlyChosen(dataDir)}
	if dir := c.Env.Get("CLAUDE_CONFIG_DIR"); filepath.IsAbs(dir) {
		place.Claude = filepath.Clean(dir)
	}
	if dir := c.Env.Get("CODEX_HOME"); filepath.IsAbs(dir) {
		place.Codex = filepath.Clean(dir)
	}
	return place, nil
}

// setupAgents leaves out the harnesses that are not on this computer, or not asked for.
func setupAgents(c *Context, place *setup.Computer) error {
	only := strings.TrimSpace(c.Str("only"))
	if c.Has("only") {
		if h, err := setup.ParseHarness(only); err != nil || h == setup.ProjectOnly {
			return usagef("--only takes %s or %s, not %s", setup.Claude, setup.Codex, quote(only))
		}
	}
	found := func(h setup.Harness, dir string) bool {
		if only != "" {
			return only == string(h)
		}
		return setupFound(c, h, dir)
	}
	if !found(setup.Claude, place.Claude) {
		place.Claude = ""
	}
	if !found(setup.Codex, place.Codex) {
		place.Codex = ""
	}
	if place.Claude+place.Codex == "" {
		run := setupCommand(c)
		return api.Errorf(api.CodeNotFound, "neither Claude Code nor Codex was found on this computer, so there is nothing to set up yet").
			Hint("install one of them, then run `%s setup`", run).
			Hint("if one is there under another name: `%s setup --only %s`", run, setup.Claude)
	}
	return nil
}

// setupFound reports whether a harness is on this computer: its program, or its own directory.
func setupFound(c *Context, h setup.Harness, dir string) bool {
	info, err := os.Stat(dir)
	return c.app.has(string(h)) || err == nil && info.IsDir()
}

// setupResult is what `setup --json` prints.
type setupResult struct {
	Agents  []string `json:"agents,omitempty"`
	DataDir string   `json:"data_dir"`
	setup.ComputerResult
	Homes     []api.InitHome `json:"homes,omitempty"`
	Undecided []string       `json:"undecided,omitempty"`
	Next      []string       `json:"next,omitempty"`
	Program   string         `json:"program,omitempty"`  // with --remove: what became of the program
	Chosen    bool           `json:"only_chosen"`        // it works only in the projects that were chosen
	Projects  []string       `json:"projects,omitempty"` // and these are chosen
	Account   string         `json:"account,omitempty"`  // the connection to an account, and with --remove what became of it
}

func setupComputer(c *Context, choices []rules.Choice) error {
	place, err := setupPlaces(c)
	if err != nil {
		return err
	}
	if err := setupAgents(c, &place); err != nil {
		return err
	}
	// A computer that was set up before keeps what holds there: nothing may fall silent by an update.
	fresh := !project.ComputerIsSetUp(place.DataDir)
	place.Chosen = place.Chosen || fresh
	if c.Has("everywhere") {
		switch strings.TrimSpace(c.Str("everywhere")) {
		case "on":
			place.Chosen = false
		case "off":
			place.Chosen = true
		default:
			return usagef("--everywhere takes on or off, not %s", quote(c.Str("everywhere")))
		}
	}
	r, err := setupRules(place.DataDir)
	if err != nil {
		return err
	}
	if place.AskFirst, err = setupAskFirst(c, r, choices); err != nil {
		return err
	}
	if err := setupKinds(r, choices); err != nil {
		return err
	}
	account := strings.TrimSpace(c.Str("login"))
	if c.Has("login") {
		if account == "" {
			return usagef("--login takes the address of the page where you see your account")
		}
		if _, set := c.Env[project.EnvServer]; set {
			return api.Errorf(api.CodeConflict, "%s is set here and comes before an account", project.EnvServer).
				Hint("take it out of your settings, then run it again")
		}
	}
	if len(choices) == 0 && !c.Has("ask-first") && !c.JSON && setupPerson(c) {
		if choices, err = setupQuestion(c, place, r); err != nil {
			return err
		}
		if place.AskFirst, err = setupAskFirst(c, r, choices); err != nil {
			return err
		}
		if account == "" {
			if account, err = setupAskAccount(c, place); err != nil {
				return err
			}
		}
	}
	if fresh && !c.Has("everywhere") && !c.JSON && setupPerson(c) {
		if place.Chosen, err = setupAskWhere(c); err != nil {
			return err
		}
	}
	place.Homes, place.NoAllow, place.Below = choices, c.Bool("no-allow"), len(project.Trusted(place.DataDir)) > 0
	dir, onPath := setupProgram(c)
	if !onPath && dir != "" && runtime.GOOS != "windows" && initSameDir(filepath.Dir(dir), filepath.Join(place.Home, ".local")) {
		place.PathDir = dir
		place.Profile = setup.ShellProfile(place.Home, c.Env.Get("SHELL"), c.Env.Get("ZDOTDIR"))
	}

	res := setupResult{DataDir: place.DataDir, Chosen: place.Chosen}
	// Before the rules file, which switches the computer on.
	if err := project.SetOnlyChosen(place.DataDir, place.Chosen); err != nil {
		return setupDataFailure(place.DataDir, err)
	}
	if res.ComputerResult, err = setup.InstallComputer(place); err != nil {
		return err
	}
	if err := project.MarkComputer(place.DataDir); err != nil {
		return setupDataFailure(place.DataDir, err)
	}
	// After the files, so that the setup is whole whatever comes of the sign-in.
	var accountErr error
	if account != "" {
		res.Account, accountErr = setupAccount(c, place, account)
	}
	if r, err = setupRules(place.DataDir); err != nil {
		return err
	}
	res.Homes, res.Undecided = setupHomes(r, "each repository")
	if place.Claude != "" {
		res.Agents = append(res.Agents, "Claude Code")
	}
	if place.Codex != "" {
		res.Agents = append(res.Agents, "Codex")
	}
	// The last question comes before the result, so that what is left to do stands at the very end.
	var askErr error
	if accountErr == nil {
		askErr = setupAskWaiting(c, "Almost done. One question is left.")
	}
	if place.Chosen {
		res.Projects = setupChosen(c, place)
	}
	res.Next = setupNext(c, place, res, choices, onPath, dir)
	if c.JSON {
		if accountErr != nil {
			return accountErr
		}
		return c.PrintJSON(res)
	}
	c.Printf("%s", setupText(place, res))
	if accountErr != nil {
		return accountErr
	}
	return askErr
}

// setupChosen lists the repositories without files of ours that a person chose, by path.
func setupChosen(c *Context, place setup.Computer) []string {
	out := []string{}
	for _, root := range project.Known(place.DataDir) {
		cfg, err := setupProjectAt(c, project.Place(root))
		if err != nil || cfg == nil || cfg.Off() {
			continue
		}
		if path := setupPath(c, cfg, root); !slices.Contains(out, path) {
			out = append(out, path)
		}
	}
	slices.Sort(out)
	return out
}

func setupDataFailure(dir string, err error) error {
	return api.Errorf(api.CodeConflict, "cannot write into the data directory %s: %v", flat(dir), err).
		Hint("make it writable, or set %s to another directory, then run `%s` again", project.EnvDataDir, brand.Cmd("setup"))
}

// setupPerson reports whether a person can be asked something here.
func setupPerson(c *Context) bool {
	me, err := project.Identity(c.Env, "setup", c.app.host())
	return err == nil && me.Kind == api.KindPerson && c.app.interactive()
}

// setupRules is the rules file of the computer, or what it is about to get.
func setupRules(dataDir string) (*rules.Rules, error) {
	if rules.Exists(dataDir) {
		return rules.LoadPersonal(dataDir, "")
	}
	r, err := rules.Parse(setup.ComputerPreset(), brand.RulesFile())
	if err == nil {
		r.Personal = true
	}
	return r, err
}

// setupKinds refuses a choice for a kind that the rules do not have.
func setupKinds(r *rules.Rules, choices []rules.Choice) error {
	for _, choice := range choices {
		if _, ok := r.Kind(choice.Kind); !ok {
			return r.NotAKind(choice.Kind)
		}
	}
	return nil
}

// setupAskFirst says which kinds a person is asked about first. Where nobody said, tasks and
// ideas that leave the computer are: one answer here counts for every repository, so an agent
// that filed by itself could put a text where the person did not think of.
func setupAskFirst(c *Context, r *rules.Rules, choices []rules.Choice) ([]string, error) {
	if c.Has("ask-first") {
		kinds, bad := r.ParseAskFirst(c.Str("ask-first"))
		if bad != nil {
			return nil, bad
		}
		if kinds == nil {
			kinds = []string{}
		}
		return kinds, nil
	}
	asks := r.AsksFirst()
	if len(asks) > 0 {
		return nil, nil
	}
	for _, choice := range choices {
		k, _ := r.Kind(choice.Kind)
		leaves := choice.Home != "" && choice.Home != rules.HomeBuffer && !inRepository(choice.Home)
		if leaves && rules.TopicOf(choice.Kind).Flag == rules.Topics[0].Flag && k.Name != "" {
			asks = append(asks, k.Name)
		}
	}
	if len(asks) == 0 {
		return nil, nil
	}
	return asks, nil
}

// inRepository reports whether a home is files in the repository itself.
func inRepository(home string) bool {
	return rules.Kind{Home: home}.Adapter() != nil
}

// setupQuestion is the first question of the setup. What it is about to do stands above it, so that
// a person knows before anything is written.
func setupQuestion(c *Context, place setup.Computer, r *rules.Rules) ([]rules.Choice, error) {
	say := func(format string, args ...any) { fmt.Fprintf(c.Stderr, format, args...) }
	var into []string
	if place.Claude != "" {
		into = append(into, "Claude Code ("+setupShort(place, place.Claude)+")")
	}
	if place.Codex != "" {
		into = append(into, "Codex ("+setupShort(place, place.Codex)+")")
	}
	keep := "ask me in each project, when the first one comes up"
	if homes, _ := setupHomes(r, "each repository"); len(homes) > 0 {
		keep = "leave it as it is now: " + cut(homes[0].Home, 50)
	}
	first := "One question"
	if place.Chosen {
		first = "First" // the projects come after it
	}
	say("%s\n"+
		"No file in your projects is changed, and one command takes it all out again.\n\n"+
		"%s: where should tasks and ideas go once they are sorted?\n"+
		"  1  %s (press Enter)\n", setupWrap(strings.Fields(brand.Title+" will add its hooks, permissions and skill to "+strings.Join(into, " and ")+"."), 78), first, keep)
	var own []homes.Home // those that need no words about which one it is
	for _, h := range homes.All() {
		if h.Adapter != nil || h.Former != nil {
			own = append(own, h)
			also := ""
			if h.Adapter != nil {
				also = ", decisions and facts too"
			}
			say("  %d  %s, each project in its own%s\n", len(own)+1, h.Name, also)
		}
	}
	say("  or type the tool you use, such as \"%s\"\n", homes.Example)
	in := c.lines()
	for try := 0; try < initTries; try++ {
		say("> ")
		line, err := in.next()
		if err == errNoAnswer {
			say("\n")
			return nil, nil
		} else if err != nil {
			return nil, err
		}
		tasks := rules.Topics[0]
		answer := strings.ToLower(strings.TrimRight(line, ".) "))
		switch answer {
		case "", "1", "l", "later":
			return nil, nil
		case "y", "yes", "n", "no", "q", "quit", "?", "help":
			say("Type a number, or the name of a tool. Enter decides later.\n")
			continue
		}
		if n, err := strconv.Atoi(answer); err == nil {
			if n < 1 || n > len(own)+1 {
				say("Type a number from 1 to %d, or the name of a tool.\n", len(own)+1)
				continue
			}
			return setupOwn(own[n-2])
		}
		choices, bad := tasks.Choices(line)
		if bad == nil {
			return choices, nil
		}
		say("%s\n", bad.Message)
		for _, hint := range bad.Hints {
			say("  %s\n", hint)
		}
	}
	return nil, nil
}

// setupAskWhere asks whether it works only in the projects a person picks. Without an answer it does: that is
// the smaller step, and one word takes it further.
func setupAskWhere(c *Context) (chosen bool, err error) {
	say := func(format string, args ...any) { fmt.Fprintf(c.Stderr, format, args...) }
	say("\nWhere should %s work?\n"+
		"  1  only in projects I pick, silent in all others (press Enter)\n"+
		"  2  in all my projects, later ones too\n", brand.Title)
	in := c.lines()
	for try := 0; try < initTries; try++ {
		say("> ")
		line, err := in.next()
		if err == errNoAnswer {
			say("\n")
			return true, nil
		} else if err != nil {
			return true, err
		}
		switch strings.ToLower(strings.TrimRight(line, ".) ")) {
		case "", "1", "pick":
			return true, nil
		case "2", "all", "everywhere":
			return false, nil
		}
		say("Type 1 or 2.\n")
	}
	return true, nil
}

// setupOwn is the choice of a home that every project has one of. Files take decisions as well: whoever
// keeps tasks there keeps those there too.
func setupOwn(h homes.Home) ([]rules.Choice, error) {
	topics, answer := rules.Topics, ""
	if h.Adapter != nil {
		answer = h.Adapter.Answers[0]
	} else {
		topics, answer = rules.Topics[:1], h.Former.Answers[0]
	}
	var out []rules.Choice
	for _, t := range topics {
		choices, bad := t.Choices(answer)
		if bad != nil {
			return nil, bad
		}
		out = append(out, choices...)
	}
	return out, nil
}

// setupGoes is where a kind goes, for rules that hold in many repositories. The agent is not named:
// the line above says that it asks.
func setupGoes(k rules.Kind, repository string) string {
	goes := k.Place
	if k.Home != rules.HomeAgent || goes == "" {
		goes = loopGoes(k)
	}
	return strings.Replace(flat(rules.Shown(goes)), "this repository", repository, 1)
}

// setupHomes says where things go, one line for the kinds that go to one place, and which of the
// usual kinds have no home yet. repository is what stands for the one that a place is of.
func setupHomes(r *rules.Rules, repository string) (homes []api.InitHome, undecided []string) {
	at := map[string]int{}
	for _, t := range rules.Topics {
		for _, name := range t.Kinds {
			k, ok := r.Kind(name)
			switch {
			case !ok:
				continue
			case k.Home == rules.HomeUndecided:
				undecided = append(undecided, k.Name)
				continue
			}
			goes := facts(setupGoes(k, repository), loopFirst(k))
			if i, seen := at[goes]; seen {
				homes[i].Kind += ", " + k.Name
				continue
			}
			at[goes] = len(homes)
			homes = append(homes, api.InitHome{Kind: k.Name, Home: goes})
		}
	}
	return homes, undecided
}

// setupProgram is the folder of the program that runs, and whether a shell finds a program of its
// name.
func setupProgram(c *Context) (dir string, onPath bool) {
	exe, err := os.Executable()
	if err != nil {
		return "", true
	}
	return filepath.Dir(exe), c.app.has(brand.Name)
}

// setupCommand is how a person types this program in the terminal they have open. The install line
// ends here when there is no agent yet, and then no shell finds the program by its name.
func setupCommand(c *Context) string {
	dir, onPath := setupProgram(c)
	exe, err := os.Executable()
	if onPath || dir == "" || err != nil {
		return brand.Name
	}
	if runtime.GOOS == "windows" {
		return "& '" + strings.ReplaceAll(exe, "'", "''") + "'" // PowerShell, as the install line
	}
	return shellQuote(exe)
}

func setupNext(c *Context, place setup.Computer, res setupResult, choices []rules.Choice, onPath bool, dir string) []string {
	var next []string
	switch {
	case place.Profile != "":
		next = append(next, "Open a new terminal, so that it finds "+brand.Name+", and restart "+strings.Join(res.Agents, " and ")+".")
	case !onPath:
		next = append(next, fmt.Sprintf("The hooks look for %s on PATH, and %s is not on it. Add it, then restart %s.", brand.Name, flat(dir), strings.Join(res.Agents, " and ")))
	default:
		next = append(next, "Restart "+strings.Join(res.Agents, " and ")+".")
	}
	if place.Codex != "" {
		if askCodexTrust(c, place.Home, checkTimeout) == codexTrusted {
			// nothing to do: the hooks are the same as before
		} else if res.CodexPlugin {
			next = append(next, "If Codex has not run the hooks of "+brand.Title+" yet, trust them. "+setup.CodexTrust)
		} else {
			next = append(next, "Codex runs the hooks of "+brand.Title+" only once you trust them. "+setup.CodexTrust)
		}
		if res.Plugin && place.Claude != "" && strings.HasPrefix(dir, place.Claude) {
			next = append(next, "Codex does not see the program of the Claude Code plugin: install "+brand.Name+" for it as well.")
		}
	}
	if slices.ContainsFunc(choices, func(choice rules.Choice) bool { return choice.Home == rules.HomeAgent }) {
		next = append(next, "Say \"Test my "+brand.Title+" homes\" in a project, to see whether notes arrive.")
	}
	if place.Chosen {
		if !setupPerson(c) {
			next = append(next, "Ask the person for the projects: "+brand.Cmd("setup", "--projects")+" lists them.")
		}
	} else if setupHasServer(c, place.DataDir) {
		next = append(next, "Each repository needs your yes once before it uses your inbox on the server: your agent asks, or run "+project.LetInCommand()+" in it. "+brand.Cmd("setup", "--projects")+" lists all that wait, for one answer.")
	}
	if slices.Contains(res.Undecided, rules.Topics[0].Kinds[0]) && !setupPerson(c) {
		next = append(next, "Ask the person where tasks and ideas go, then: "+brand.Cmd("setup", "--tasks", "HOME")+". Or leave it open until the first one comes up.")
	}
	if res.Changed() {
		say := "Tell your agent "
		if !setupPerson(c) {
			say = "Tell the person that they can ask you: "
		} else if place.Chosen && len(res.Projects) == 0 {
			say = "In a project, tell your agent \"Use " + brand.Title + " here\", then "
		}
		next = append(next, say+"\"Look back at my old sessions with "+brand.Title+"\". It shows what came up and was never done.")
	} else {
		if place.Chosen && len(res.Projects) == 0 {
			next = append(next, "Choose a project: say \"Use "+brand.Title+" here\" to your agent in it.")
		}
		next = append(next, "Work as usual. The first catch shows at the end of a turn.")
	}
	return next
}

// setupHasServer reports whether repositories here have their inbox on a server.
func setupHasServer(c *Context, dataDir string) bool {
	if server, set := c.Env[project.EnvServer]; set {
		return server != ""
	}
	l, err := project.ReadLogin(dataDir)
	return err != nil || l != nil
}

// setupShort spells a path from the home directory. The path of a repository has its links followed,
// and a home directory can be reached through one.
func setupShort(place setup.Computer, p string) string {
	homes := []string{place.Home}
	if real, err := filepath.EvalSymlinks(place.Home); err == nil && real != place.Home {
		homes = append(homes, real)
	}
	for _, home := range homes {
		if rel, err := filepath.Rel(home, p); err == nil && filepath.IsLocal(rel) && rel != "." {
			return "~/" + filepath.ToSlash(rel)
		}
	}
	return flat(p)
}

// setupText is the result on one screen: what holds now, what was changed, what is left to do and
// how to go back.
func setupText(place setup.Computer, res setupResult) string {
	var b strings.Builder
	where := "Every Git repository on it has an inbox."
	if n := len(res.Projects); n > 0 {
		where = brand.Title + " works in " + plural(n, "project", "projects") + " you chose."
	} else if res.Chosen {
		where = brand.Title + " works only in projects you choose."
	}
	if res.Changed() {
		b.WriteString("\nThis computer is set up. " + where + "\n\n")
	} else {
		b.WriteString("\nThis computer is set up already, and nothing had to change.\n" + where + "\n\n")
	}
	var t table
	for _, h := range res.Homes {
		t.add(h.Kind, h.Home)
	}
	if len(res.Undecided) > 0 {
		t.add(strings.Join(res.Undecided, ", "), "you are asked when the first one comes up")
	}
	b.WriteString("Where things go\n" + loopIndent(t.String(), "  "))
	var files []string
	for _, a := range res.Actions {
		if a.Action != ActionSame && a.Action != setup.ActionSkipped {
			files = append(files, flat(a.Path))
		}
	}
	if len(files) > 0 {
		b.WriteString("\nFiles written\n" + loopIndent(setupPaths(files), "  "))
	}
	for _, a := range res.Skipped() {
		b.WriteString("\nNot written: " + flat(a.Path) + "\n" + readIndent(a.Note, "  "))
	}
	if res.Account != "" {
		b.WriteString("\n" + res.Account + "\n")
	}
	b.WriteString("\nNext\n")
	for i, step := range res.Next {
		b.WriteString(fmt.Sprintf("  %d. %s\n", i+1, strings.ReplaceAll(setupWrap(strings.Fields(step), 74), "\n", "\n     ")))
	}
	check := "See whether it works: "
	if place.Profile != "" { // the terminal that is open does not find the program
		check = "See whether it works, in a new terminal: "
	}
	b.WriteString("\n" + check + brand.Cmd("check") + "\nTake it all out again: " + brand.Cmd("setup", "--remove") + "\n")
	return b.String()
}

// ActionSame is short for an action that changed nothing.
const ActionSame = setup.ActionUnchanged

// setupWrap puts words in lines of a width.
func setupWrap(words []string, width int) string {
	var b strings.Builder
	line := ""
	for _, w := range words {
		if line != "" && len(line)+1+len(w) > width {
			b.WriteString(line + "\n")
			line = ""
		}
		line = strings.TrimSpace(line + " " + w)
	}
	return b.String() + line
}

// setupPaths lists files. A path can hold a space, and stays in one piece.
func setupPaths(files []string) string {
	words := slices.Clone(files)
	for i := range words[:len(words)-1] {
		words[i] += ","
	}
	return setupWrap(words, 74) + "\n"
}

// setupRemove takes everything out: the entries in the user's own files, the answers, and the
// program where the installer put it. The notes stay, and the text says where.
func setupRemove(c *Context) error {
	place, err := setupPlaces(c)
	if err != nil {
		return err
	}
	for _, shell := range []string{c.Env.Get("SHELL"), "zsh", "bash", "fish", "sh"} {
		if p := setup.ShellProfile(place.Home, shell, c.Env.Get("ZDOTDIR")); place.Profile == "" && setup.HasProfile(p) {
			place.Profile = p
		}
	}
	res := setupResult{DataDir: place.DataDir}
	if res.ComputerResult, err = setup.RemoveComputer(place); err != nil {
		return err
	}
	// The key of an account goes too: without the program nobody would think of it again.
	if l, _ := project.ReadLogin(place.DataDir); l != nil {
		if err := project.RemoveLogin(place.DataDir); err != nil {
			return err
		}
		res.Account = "This computer is disconnected from " + flat(l.People) + ". The notes there stay."
		if client.Disconnect(c.Context(), l) != nil {
			res.Account = "The key of your account is removed from this computer. The server could not be asked to take it back:\nremove " + flat(l.Name) + " at " + flat(l.People) + "."
		}
	}
	if err := project.UnsetComputer(place.DataDir); err != nil {
		return setupDataFailure(place.DataDir, err)
	}
	if !c.Bool("keep-program") {
		res.Program = setupRemoveProgram(place)
	}
	if c.JSON {
		return c.PrintJSON(res)
	}
	if res.Changed() {
		c.Printf("%s is taken out of your settings.\n", brand.Title)
		var files []string
		for _, a := range res.Actions {
			if a.Action != setup.ActionUnchanged && a.Action != setup.ActionSkipped {
				files = append(files, flat(a.Path))
			}
		}
		c.Printf("\nFiles changed or removed\n%s", loopIndent(setupPaths(files), "  "))
	} else {
		c.Printf("This computer is not set up as a whole, so nothing had to be taken out.\n")
	}
	for _, a := range res.Skipped() {
		c.Printf("\nLeft as it is: %s\n%s", flat(a.Path), readIndent(a.Note, "  "))
	}
	c.Printf("\n")
	if res.Account != "" {
		c.Printf("%s\n", res.Account)
	}
	if res.Program != "" {
		c.Printf("%s\n", res.Program)
	}
	if info, err := os.Stat(place.DataDir); err == nil && info.IsDir() {
		c.Printf("Your notes stay in %s. Delete that folder to lose them too.\n", setupShort(place, place.DataDir))
	}
	c.Printf("Repositories with a %s were not touched.\nIn such a one, `%s` takes it out.\n", brand.ProjectFile(), brand.Cmd("init", "--remove"))
	return nil
}

// setupRemoveProgram deletes the program where the installer puts it, and otherwise says how it
// is taken off.
func setupRemoveProgram(place setup.Computer) string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	// Whether the program itself is a link counts, not a folder above it: on macOS /var and /tmp are links.
	real, linked := exe, false
	if to, err := filepath.EvalSymlinks(exe); err == nil {
		real = to
	}
	if info, err := os.Lstat(exe); err == nil {
		linked = info.Mode()&fs.ModeSymlink != 0
	}
	slashed := filepath.ToSlash(real)
	switch {
	case strings.Contains(slashed, "/Cellar/"):
		return "The program stays: `brew uninstall " + brand.Name + "` takes it off."
	case strings.Contains(strings.ToLower(slashed), "/scoop/"):
		return "The program stays: `scoop uninstall " + brand.Name + "` takes it off."
	case linked || !initSameDir(filepath.Dir(exe), filepath.Join(place.Home, ".local", "bin")):
		return "The program stays where it is: " + flat(exe)
	case runtime.GOOS == "windows": // which lets a program that runs be renamed, but not deleted
		aside := filepath.Join(os.TempDir(), fmt.Sprintf("%s-removed-%d.exe", brand.Name, os.Getpid()))
		if err := os.Rename(exe, aside); err != nil { // the folder for temporary files is on another drive
			return "The program stays, because Windows cannot delete one that is running: del \"" + flat(exe) + "\""
		}
		said := "The program is taken off: " + setupShort(place, exe)
		// The installer put its folder on PATH. An empty one serves nobody there; one with other
		// programs in it stays.
		dir := filepath.Dir(exe)
		os.Remove(filepath.Join(dir, brand.Name+"-old.exe")) // what an update could not delete
		if left, err := os.ReadDir(dir); err == nil && len(left) == 0 {
			switch gone, err := leaveUserPath(dir, filepath.Join(place.Home, ".local", "bin")); {
			case err != nil:
				said += "\nIts folder is still in your PATH, which could not be changed: " + flat(dir)
			case gone:
				said += "\nIts folder was empty then, and is taken out of your PATH."
			}
		}
		return said
	}
	if err := os.Remove(exe); err != nil {
		return fmt.Sprintf("The program could not be deleted (%v): %s", errors.Unwrap(err), flat(exe))
	}
	return "The program is deleted: " + setupShort(place, exe)
}
