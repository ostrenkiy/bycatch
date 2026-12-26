package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/spf13/pflag"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/client"
	"github.com/ostrenkiy/bycatch/internal/home/run"
	"github.com/ostrenkiy/bycatch/internal/inbox"
	"github.com/ostrenkiy/bycatch/internal/project"
	"github.com/ostrenkiy/bycatch/internal/rules"
	"github.com/ostrenkiy/bycatch/internal/setup"
)

func init() {
	register(&Command{
		Name:    "check",
		Summary: "say whether it works here, and what to do where it does not",
		Help:    checkHelp,
		Flags:   func(f *pflag.FlagSet) { f.Bool("report", false, "") },
		Run:     runCheck,
	})
}

const checkHelp = `usage: {cmd} check [--report]

Says whether {cmd} works for the folder you are in. It looks at the program,
the setup of Claude Code and Codex, the inbox (or the server and your key) and
every home that you chose. The first line is the answer. Then each part:

  ok          it was looked at and it works
  problem     it does not work, and the next step is below it
  can't tell  only you or your agent can see it, and the line says how
  open        nothing is wrong, something is left to choose

It asks Codex whether you trusted the hooks. It changes no setting and no
note, sends nothing to a home, and never prints a key. Run it in the project in
question. An agent sees more than a terminal does, so ask yours whether it
works.

  --report    a short text for a bug report instead: versions and what was
              found, without names, paths, addresses or notes

It exits with 0, or with 7 when there is a problem.
`

// The states of one part.
const (
	checkOK      = "ok"
	checkProblem = "problem"
	checkUnseen  = "can't tell"
	checkOpen    = "open"
)

// checkOff is the code of a project where the person does not use us. That is no problem.
const checkOff = "off"

// checked is what was found about one part.
type checked struct {
	What  string `json:"what"`
	State string `json:"state"`
	Says  string `json:"says"`
	Next  string `json:"next,omitempty"`

	// Part and Code are the same in words of our own, for a report that goes to others: nothing
	// that a person chose or wrote is ever in them.
	Part string `json:"part"`
	Code string `json:"code,omitempty"`

	// kinds are what goes to a home.
	kinds []string
}

// named is the part in a sentence.
func (r checked) named() string {
	if len(r.kinds) == 0 {
		return r.What
	}
	return "the home of " + checkAnd(r.kinds)
}

// checkAnd lists words in a sentence.
func checkAnd(words []string) string {
	if n := len(words); n > 1 {
		return strings.Join(words[:n-1], ", ") + " and " + words[n-1]
	}
	return strings.Join(words, "")
}

// checkResult is what `check --json` prints.
type checkResult struct {
	Works   bool      `json:"works"` // no part has a problem
	Summary string    `json:"summary"`
	Checks  []checked `json:"checks"`
}

// checkTimeout bounds each question to something outside of this computer.
const checkTimeout = 10 * time.Second

func runCheck(c *Context) error {
	if err := c.Err(); err != nil {
		return err
	}
	res := checkResult{Works: true}
	cfg, cfgErr := c.Config()
	place, placeErr := setupPlaces(c)
	wide := placeErr == nil && project.ComputerIsSetUp(place.DataDir)

	res.Checks = append(res.Checks, checkProgram(c, place))
	var rulesErr error
	if wide {
		_, rulesErr = setupRules(place.DataDir)
	}
	nowhere := !wide && cfgErr != nil && api.AsError(cfgErr).Code == api.CodeNotFound
	switch {
	case rulesErr != nil: // everything else goes by them
		res.Checks = append(res.Checks, checkFailed("Rules", "rules", rulesErr))
	case nowhere:
		res.Checks = append(res.Checks, checked{What: "Setup", Part: "setup", State: checkProblem, Code: "none",
			Says: "neither this computer nor this folder is set up",
			Next: "run `" + brand.Cmd("setup") + "`"})
		// A Codex that is asked writes files of its own into its folder. So it is asked only where its settings
		// name the plugin.
		if !setup.CodexHasPlugin(place.Codex) {
			break
		}
		if seen := askCodexHooks(c, c.Dir, checkTimeout); seen.plugin {
			r := checked{What: "Codex", Part: project.ActorCodex}
			r.sayCodex(seen)
			res.Checks = append(res.Checks, r)
		}
	default:
		res.Checks = append(res.Checks, checkHarnesses(c, cfg, place, wide)...)
		res.Checks = append(res.Checks, checkProject(c, cfg, cfgErr)...)
	}
	for _, r := range res.Checks {
		res.Works = res.Works && r.State != checkProblem
	}
	res.Summary = checkSummary(res.Checks)
	switch {
	case c.Bool("report"):
		text := checkReport(c, cfg, wide, res.Checks)
		if c.JSON {
			if err := c.PrintJSON(map[string]string{"report": text}); err != nil {
				return err
			}
		} else {
			c.Printf("%s", text)
		}
	case c.JSON:
		if err := c.PrintJSON(res); err != nil {
			return err
		}
	default:
		checkText(c, res)
	}
	if !res.Works {
		return Exit(api.ExitFindings)
	}
	return nil
}

// checkSummary is the answer to "does it work?".
func checkSummary(checks []checked) string {
	names := func(state string) (out []string) {
		for _, r := range checks {
			if r.State == state {
				out = append(out, r.named())
			}
		}
		return out
	}
	problems, unseen := names(checkProblem), names(checkUnseen)
	switch {
	case len(problems) > 0:
		return fmt.Sprintf("%s has %s here: %s.", brand.Title, plural(len(problems), "problem", "problems"), checkAnd(problems))
	case slices.ContainsFunc(checks, func(r checked) bool { return r.Code == checkOff }):
		return brand.Title + " is not switched on in this project."
	case len(unseen) > 0:
		return fmt.Sprintf("%s works here, as far as can be seen. Not seen: %s.", brand.Title, checkAnd(unseen))
	}
	return brand.Title + " works here."
}

// checkWidth is how wide a line may get.
const checkWidth = 79

// checkText prints the result. A person at a terminal gets the same text, with the answer and what
// is wrong in bold.
func checkText(c *Context, res checkResult) {
	var plain strings.Builder
	put := func(_, text string) { plain.WriteString(text) }
	var k *look
	if me, err := project.Identity(c.Env, "check", c.app.host()); err == nil {
		k = c.look(me)
	}
	if k != nil {
		put = k.put
	}
	wide := 0
	for _, r := range res.Checks {
		wide = max(wide, printedLen(r.What))
	}
	put(styleBold, setupWrap(strings.Fields(res.Summary), checkWidth))
	put("", "\n\n")
	left := len(checkUnseen) + 2 + wide + 2
	hang := "\n" + strings.Repeat(" ", left)
	for _, r := range res.Checks {
		style := map[string]string{checkOK: styleKelp, checkProblem: styleBold}[r.State]
		put(style, r.State)
		put("", strings.Repeat(" ", len(checkUnseen)-len(r.State)+2)+r.What+strings.Repeat(" ", wide-printedLen(r.What)+2))
		put("", strings.ReplaceAll(setupWrap(strings.Fields(r.Says), checkWidth-left), "\n", hang)+"\n")
		if r.Next != "" {
			put(style, hang[1:]+strings.ReplaceAll(setupWrap(strings.Fields("Next: "+r.Next), checkWidth-left), "\n", hang)+"\n")
		}
	}
	if harness, _ := project.SessionOf(c.Env); harness == "" {
		put("", "\nYour agent can see more than this terminal. Ask it: \"Is "+brand.Title+" working?\"\n")
	} else {
		put("", "\n"+checkSay)
	}
	if !res.Works {
		put("", "\nText for a bug report, without anything private: "+brand.Cmd("check", "--report")+"\n")
	}
	if k != nil {
		c.show(k)
		return
	}
	c.Printf("%s", plain.String())
}

// checkSay is how an agent passes the result on. Without it an answer about one fault had ten lines.
const checkSay = "For the person: two or three sentences in plain words, the answer above first, then each problem with\n" +
	"its next step. No list and no table. The rest only if they ask. It is nothing to note.\n"

// checkReport is made of our own words alone.
func checkReport(c *Context, cfg *project.Config, wide bool, checks []checked) string {
	var t table
	t.add("version", Version, fmt.Sprintf("format %d", buffer.SchemaVersion))
	t.add("system", runtime.GOOS, runtime.GOARCH)
	from, _ := project.SessionOf(c.Env)
	if from == "" {
		from = "terminal"
	}
	t.add("run from", from)
	how := "none"
	switch {
	case wide:
		how = "computer"
	case cfg != nil:
		how = "repository"
	}
	t.add("set up", how)
	for _, r := range checks {
		t.add(r.Part, r.State, r.Code)
	}
	return brand.Title + " check\n" + loopIndent(t.String(), "  ")
}

// checkFailed is the part for an error. The error brings its own next step.
func checkFailed(what, part string, err error) checked {
	e := api.AsError(err)
	r := checked{What: what, Part: part, State: checkProblem, Says: readPlain(e.Message), Code: string(e.Code)}
	switch {
	case len(e.Hints) > 0:
		r.Next = readPlain(e.Hints[0])
	case e.Code == api.CodeUsage:
		r.Next = "correct what the line above names"
	default:
		r.Next = readPlain(complete(e, nil, false).Hints[0])
	}
	return r
}

// ---------------------------------------------------------------------------------------
// The program
// ---------------------------------------------------------------------------------------

// started is the program that a shell starts by our name, which is the one the hooks start.
func (a *App) started(ctx context.Context) (path, version string, err error) {
	if a.Started != nil {
		return a.Started(ctx)
	}
	if path, err = run.Where(brand.Name); err != nil {
		return "", "", err
	}
	if exe, err := os.Executable(); err == nil && checkSameFile(exe, path) {
		return path, Version, nil
	}
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	said, err := run.Version(ctx, path)
	if err != nil {
		return path, "", err
	}
	var its api.VersionResult
	if json.Unmarshal(said, &its) != nil || its.Version == "" {
		return path, "", errors.New("it does not say its version")
	}
	return path, its.Version, nil
}

func checkSameFile(a, b string) bool {
	one, err := os.Stat(a)
	if err != nil {
		return false
	}
	two, err := os.Stat(b)
	return err == nil && os.SameFile(one, two)
}

func checkProgram(c *Context, place setup.Computer) checked {
	r := checked{What: "Program", Part: "program", State: checkOK}
	path, version, err := c.app.started(c.Context())
	exe, _ := os.Executable()
	switch {
	case path == "" && place.Claude != "" && strings.HasPrefix(exe, place.Claude+string(filepath.Separator)):
		r.Says, r.Code = Version+", the one that the Claude Code plugin brings", "plugin"
	case path == "":
		r.State, r.Code = checkProblem, "not on PATH"
		r.Says = "the hooks look for " + brand.Name + " on PATH, and it is not there"
		r.Next = "add " + flat(filepath.Dir(exe)) + " to PATH, then restart your agent"
		profile := setup.ShellProfile(place.Home, c.Env.Get("SHELL"), c.Env.Get("ZDOTDIR"))
		if place.Home != "" && runtime.GOOS != "windows" && setup.HasProfile(profile) {
			r.Next = "open a new terminal, which finds it, and restart your agent"
		}
	case err != nil:
		r.State, r.Code = checkProblem, "does not start"
		r.Says = "the " + brand.Name + " on PATH does not start: " + flat(path)
		r.Next = "install " + brand.Title + " again"
	case version != Version:
		r.State, r.Code = checkProblem, "two versions"
		r.Says = fmt.Sprintf("two versions are installed. The hooks start %s in %s, and this is %s", flat(version), flat(filepath.Dir(path)), Version)
		r.Next = "remove the one you do not want, or update both"
	default:
		r.Says = Version + ", the one that the hooks start"
	}
	if s := readNewer(place.DataDir); r.State == checkOK && newerThan(s.Newest, Version) {
		r.Says += ". " + s.Newest + " is out: " + brand.Cmd("version", "--latest") + " says how to update"
	}
	return r
}

// ---------------------------------------------------------------------------------------
// Claude Code and Codex
// ---------------------------------------------------------------------------------------

// checkedHarness is one harness and where its user's own files are.
type checkedHarness struct {
	setup.Harness
	title, hooks, dir string
}

func checkHarnesses(c *Context, cfg *project.Config, place setup.Computer, wide bool) []checked {
	var out []checked
	inPlace := false
	for _, h := range []checkedHarness{
		{setup.Claude, "Claude Code", project.ActorClaudeCode, place.Claude},
		{setup.Codex, "Codex", project.ActorCodex, place.Codex},
	} {
		session, _ := project.SessionOf(c.Env)
		if session != h.hooks && (h.dir == "" || !setupFound(c, h.Harness, h.dir)) {
			continue
		}
		r, there := checkHarness(c, cfg, place, wide, h)
		inPlace = inPlace || there
		out = append(out, r)
	}
	if len(out) == 0 {
		return []checked{{What: "Agent", Part: "agent", State: checkProblem, Code: "none",
			Says: "neither Claude Code nor Codex was found on this computer",
			Next: "install one of them, then run `" + brand.Cmd("setup") + "`"}}
	}
	for i := range out {
		// One of the two is enough. With none, nothing reminds anybody.
		if out[i].State == checkOpen && !inPlace {
			out[i].State = checkProblem
		}
	}
	return out
}

// checkHarness compares the files of a harness with what a setup by this program would write,
// and there reports whether any of it is in place.
func checkHarness(c *Context, cfg *project.Config, place setup.Computer, wide bool, h checkedHarness) (r checked, there bool) {
	r = checked{What: h.title, Part: h.hooks}
	var actions []api.InitAction
	again := brand.Cmd("setup")
	if wide {
		at := place
		at.Claude, at.Codex = "", ""
		if h.Harness == setup.Claude {
			at.Claude = h.dir
		} else {
			at.Codex = h.dir
		}
		at.Look, at.NoAllow, at.Below = true, true, len(project.Trusted(place.DataDir)) > 0
		res, err := setup.InstallComputer(at)
		if err != nil {
			return checkFailed(h.title, h.hooks, err), true
		}
		// The rules file belongs to the computer. It says nothing about an agent that the person left out.
		actions = slices.DeleteFunc(res.Actions, func(a api.InitAction) bool { return filepath.Base(a.Path) == brand.RulesFile() })
		there = res.Plugin || res.CodexPlugin
	} else if cfg != nil && cfg.File != "" {
		again = brand.Cmd("init")
		look := setup.Options{Root: filepath.Dir(cfg.File), DataDir: cfg.DataDir, NoAllow: true, Look: true, Harnesses: []setup.Harness{setup.ProjectOnly}}
		shared, err := setup.Install(look)
		if err != nil {
			return checkFailed(h.title, h.hooks, err), true
		}
		look.Harnesses = []setup.Harness{h.Harness}
		res, err := setup.Install(look)
		if err != nil {
			return checkFailed(h.title, h.hooks, err), true
		}
		for _, a := range res.Actions { // without the files that belong to no harness
			if !slices.ContainsFunc(shared.Actions, func(b api.InitAction) bool { return b.Path == a.Path }) {
				actions = append(actions, a)
			}
		}
	}

	var differ, barred []string
	for _, a := range actions {
		ours := strings.HasSuffix(a.Path, "SKILL.md") && a.Action != setup.ActionCreated
		there = there || ours || a.Action == setup.ActionUnchanged
		if a.Action == setup.ActionSkipped {
			why := readPlain(a.Note)
			for _, line := range strings.Split(a.Note, "\n") { // what else the note says is for the setup
				if said, _, ok := strings.Cut(line, ", so it was "); ok {
					why = readPlain(said)
				}
			}
			barred = append(barred, flat(a.Path)+": "+why)
		} else if a.Action != setup.ActionUnchanged {
			differ = append(differ, flat(a.Path))
		}
	}
	ran := checkRan(c, cfg, place.DataDir, h.hooks)
	off := h.Harness == setup.Claude && checkHooksOff(c, cfg, h.dir)
	switch {
	case len(barred) > 0:
		r.State, r.Code = checkProblem, "file not readable"
		r.Says, r.Next = barred[0], "mend that file, then run `"+again+"`"
	case !there:
		r.State, r.Code = checkOpen, "not set up"
		r.Says, r.Next = "not set up", "run `"+again+"` if you work with it"
	case off:
		r.State, r.Code = checkProblem, "hooks off"
		r.Says, r.Next = "its settings turn off all hooks, so nothing reminds you", "take \"disableAllHooks\" out of its settings.json"
	case len(differ) > 0:
		r.State, r.Code = checkProblem, "files differ"
		r.Says = plural(len(differ), "file is", "files are") + " missing, changed or from another version: " + strings.Join(differ, ", ")
		r.Next = "run `" + again + "`, then restart " + h.title
	case ran:
		r.State, r.Code = checkOK, "ran"
		r.Says = "set up, and its hooks ran when this session started"
	case h.Harness == setup.Codex:
		r.sayCodex(askCodexHooks(c, c.Dir, checkTimeout))
	default:
		r.State, r.Says = checkOK, "set up"
	}
	return r, there
}

// sayCodex puts into words what Codex says about our hooks, and names the plugin where it brings them.
func (r *checked) sayCodex(seen codexSeen) {
	have := "set up"
	if seen.plugin {
		have = "the plugin is there"
	}
	trust := "trust the hooks of " + brand.Title + ". " + setup.CodexTrust
	switch seen.trust {
	case codexTrusted:
		r.State, r.Code, r.Says = checkOK, "trusted", have+", and you trusted its hooks"
		if seen.spare {
			r.Says += ". Other hooks of " + brand.Title + " are here too and not trusted, which is fine: the plugin does their work"
		}
	case codexUntrusted:
		r.State, r.Code = checkProblem, "hooks not trusted"
		r.Says, r.Next = have+", but it runs no hook before you trust it, so nothing reminds you", trust
	case codexHooksOff:
		r.State, r.Code = checkProblem, "hooks off"
		r.Says = "a hook of " + brand.Title + " is switched off in Codex, so not everything works"
		r.Next = "switch it on again: in the Codex app under Settings, Hooks; in a terminal type /hooks in Codex"
	default:
		r.State, r.Code = checkUnseen, "hooks need trust"
		r.Says, r.Next = have+". Only you can see whether you trusted its hooks, and it runs none before", trust
	}
}

// checkHooksOff reports whether a settings file of Claude Code turns off every hook.
func checkHooksOff(c *Context, cfg *project.Config, user string) bool {
	files := []string{filepath.Join(user, "settings.json")}
	root := c.Dir
	if cfg != nil {
		root = cfg.Root
	}
	for _, name := range []string{"settings.json", "settings.local.json"} {
		files = append(files, filepath.Join(root, ".claude", name))
	}
	off := false
	for _, file := range files { // the later one counts
		var set struct {
			Off *bool `json:"disableAllHooks"`
		}
		if data, err := os.ReadFile(file); err == nil && json.Unmarshal(data, &set) == nil && set.Off != nil {
			off = *set.Off
		}
	}
	return off
}

// checkRan reports whether the hook ran at the start of the session that runs this command. It
// left a claim then (hookFirst). No claim says nothing: they are deleted after an hour.
func checkRan(c *Context, cfg *project.Config, dataDir, harness string) bool {
	session, id := project.SessionOf(c.Env)
	if session != harness || id == "" || dataDir == "" {
		return false
	}
	dirs := []string{c.Dir, c.Env.Get("CLAUDE_PROJECT_DIR")}
	if cfg != nil {
		dirs = append(dirs, cfg.Root)
	}
	for _, dir := range dirs {
		for _, source := range []string{"startup", "resume", "clear", "compact", "fork", ""} {
			name := hookEventName(hookStart, harness, hookInput{SessionID: id, Cwd: dir, Source: source})
			if _, err := os.Stat(filepath.Join(dataDir, hookOnceDir, name)); err == nil {
				return true
			}
		}
	}
	return false
}

// ---------------------------------------------------------------------------------------
// The inbox and the homes of the project
// ---------------------------------------------------------------------------------------

func checkProject(c *Context, cfg *project.Config, err error) []checked {
	const what, part = "Inbox", "inbox"
	switch {
	case err != nil && api.AsError(err).Code == api.CodeNotFound:
		return []checked{{What: what, Part: part, State: checkUnseen, Code: "no project",
			Says: "this folder is in no Git repository, so it has no inbox",
			Next: "run `" + brand.Cmd("check") + "` in a project"}}
	case err != nil:
		return []checked{checkFailed(what, part, err)}
	}
	if cfg.Off() {
		return []checked{{What: what, Part: part, State: checkOpen, Code: checkOff,
			Says: "you have not chosen this project, so nothing is noted or shown here",
			Next: "if you want it here, run `" + project.LetInCommand() + "`"}}
	}
	r, err := rulesFor(cfg)
	switch {
	case err != nil:
		return []checked{checkFailed("Rules", "rules", err)}
	case r == nil:
		return []checked{{What: what, Part: part, State: checkUnseen, Code: "no inbox",
			Says: "this project has none yet",
			Next: "run `" + brand.Cmd("init") + "` in it"}}
	}
	return append([]checked{checkInbox(c, cfg)}, checkHomes(c, r)...)
}

func checkInbox(c *Context, cfg *project.Config) checked {
	const what, part = "Inbox", "inbox"
	if err := cfg.WouldAllow(); err != nil {
		r := checkFailed(what, part, err)
		if n := heldNotes(cfg); n > 0 {
			r.Says += "; " + plural(n, "note waits", "notes wait") + " for that"
		}
		return r
	}
	if cfg.Server != "" {
		return checkServer(c, cfg)
	}
	r := checked{What: what, Part: part, State: checkOK, Says: "on this computer, and it can be written", Code: "local"}
	there, older, err := buffer.Inspect(c.Context(), loopBufferPath(cfg))
	if err != nil {
		return checkFailed(what, part, err)
	}
	if err := checkWritable(project.StoreDir(cfg.DataDir, cfg.Project)); err != nil {
		r.State, r.Code = checkProblem, "not writable"
		r.Says = "notes cannot be written into " + flat(cfg.DataDir)
		r.Next = checkOutside(c, "make that folder writable for your user")
		return r
	}
	switch {
	case !there:
		r.Says += ". Nothing has been noted yet"
	case older:
		r.Says += ". It is from an older version, and is copied and updated by the next note"
	}
	return r
}

// checkOutside is the next step after something could not be reached. In the sandbox of Codex that is
// the likely reason, and says nothing about the hooks, which run outside of it.
func checkOutside(c *Context, next string) string {
	if project.InCodexSandbox(c.Env) {
		return "run this command outside the sandbox of Codex, which may be all that is in the way"
	}
	return next
}

// checkWritable tries whether a file can be made in a directory, or in the nearest one above it
// that is there. Only trying tells it in a sandbox and on Windows. Nothing stays.
func checkWritable(dir string) error {
	for {
		f, err := os.CreateTemp(dir, ".check-*")
		if err == nil {
			return errors.Join(f.Close(), os.Remove(f.Name()))
		}
		up := filepath.Dir(dir)
		if !errors.Is(err, fs.ErrNotExist) || up == dir {
			return err
		}
		dir = up
	}
}

func checkServer(c *Context, cfg *project.Config) checked {
	const what, part = "Inbox", "server"
	line, err := c.app.line(cfg)
	if err != nil {
		return checkFailed(what, part, err)
	}
	defer line.Close()
	if h, ok := line.(*client.HTTP); ok {
		h.SetTimeout(checkTimeout)
	}
	waits := 0
	if cfg.DataDir != "" {
		waits = inbox.HeldNotes(inbox.Dir(project.StoreDir(cfg.DataDir, cfg.Project), cfg.Server))
	}
	notes := plural(waits, "note waits", "notes wait") + " on this computer"
	// Not through inbox.Shared: that sends what waits, and a check sends nothing.
	if _, err := inbox.New(line).List(c.Context()); err != nil {
		r := checkFailed(what, part, err)
		if waits > 0 {
			r.Says += "; " + notes + " until then"
		}
		r.Next = checkOutside(c, r.Next)
		return r
	}
	r := checked{What: what, Part: part, State: checkOK, Says: "the server answers and takes your key"}
	if cfg.People != "" {
		r.Says = "in your account, which answers and knows this computer"
	}
	if waits > 0 {
		r.Says += ". " + notes + ", and the next command sends them"
		if waits == 1 {
			r.Says = strings.TrimSuffix(r.Says, "them") + "it"
		}
	}
	return r
}

// checkHomes looks at every place that something goes to, once for the kinds that share it. A
// place that the preset names and nobody chose, such as "the instruction file", is no line.
func checkHomes(c *Context, r *rules.Rules) []checked {
	var out []checked
	at := map[string]int{}
	preset, _ := rules.Parse(rules.Preset(), brand.RulesFile())
	for _, k := range r.Kinds {
		if k.Home == rules.HomeBuffer {
			continue
		}
		if preset != nil && k.Home == rules.HomeAgent {
			if was, ok := preset.Kind(k.Name); ok && was.Home == k.Home && was.Place == k.Place {
				continue
			}
		}
		goes := loopGoes(k)
		if inRepository(k.Home) {
			goes = "files in this repository"
		}
		if i, seen := at[goes]; seen {
			out[i].kinds = append(out[i].kinds, flat(k.Name))
			continue
		}
		at[goes] = len(out)
		h := checkHome(c, r, k, goes)
		h.kinds = []string{flat(k.Name)}
		out = append(out, h)
	}
	for i := range out {
		what := strings.Join(out[i].kinds, ", ")
		if out[i].What = cut(strings.ToUpper(what[:1])+what[1:], 16); len(out[i].kinds) > 2 {
			out[i].What = "Homes"
		}
	}
	return out
}

func checkHome(c *Context, r *rules.Rules, k rules.Kind, goes string) checked {
	out := checked{What: k.Name, Part: "home", State: checkOK, Says: goes}
	adapter := k.Adapter()
	switch {
	case k.Home == rules.HomeUndecided:
		out.State, out.Says, out.Code = checkOpen, "no home chosen yet. You are asked when the first one comes up", "undecided"
		return out
	case adapter == nil:
		out.State, out.Code = checkUnseen, "agent"
		if k.Place == "" {
			out.Says = "your agent puts it in its place"
			out.Next = "ask your agent whether it can reach that place"
			return out
		}
		out.Says = flat(rules.Shown(k.Place)) + ". Only your agent's own connection reaches it"
		out.Next = "ask your agent to read one entry there"
		return out
	}
	out.Part = "home " + adapter.Key
	if _, err := c.app.homes(r)(k); err != nil {
		return checkFailed(k.Name, out.Part, err)
	}
	return out
}
