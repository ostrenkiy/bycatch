package project

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/tq/internal/api"
	"github.com/ostrenkiy/tq/internal/brand"
)

// tree builds a directory tree under a temp dir: keys are slash paths, values are file
// contents; a key ending in "/" is an empty directory. It returns the resolved root, so
// that paths compare equal however the temp dir is spelt.
func tree(t *testing.T, files map[string]string) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for name, content := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if strings.HasSuffix(name, "/") {
			if err := os.MkdirAll(path, 0o755); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// wantError asserts the class of err and that it carries at least one hint, which every
// error that reaches a user must.
func wantError(t *testing.T, err error, code api.Code) *api.Error {
	t.Helper()
	if err == nil {
		t.Fatalf("got no error, want %s", code)
	}
	e, ok := err.(*api.Error)
	if !ok {
		t.Fatalf("error is %T, want *api.Error: %v", err, err)
	}
	if e.Code != code {
		t.Fatalf("error class = %s, want %s (%s)", e.Code, code, e.Message)
	}
	if len(e.Hints) == 0 {
		t.Fatalf("error %q has no hint", e.Message)
	}
	return e
}

func TestFind(t *testing.T) {
	file := brand.ProjectFile()
	root := tree(t, map[string]string{
		"repo/" + file:                   `project = "outer-1a2b"` + "\n" + `claim_ttl = "3d"`,
		"repo/pkg/deep/":                 "",
		"repo/vendor/inner/" + file:      `project = "inner-9f9f"`,
		"repo/vendor/inner/src/":         "",
		"nameless/" + file:               `claim_ttl = "36h"`,
		"elsewhere/":                     "",
		"badkey/" + file:                 `project = "x"` + "\n" + `clam_ttl = "8h"`,
		"server/" + file:                 `project = "x"` + "\n" + `server = "https://backlog.example"`,
		"webhook/" + file:                `project = "x"` + "\n" + `webhook_url = "https://hooks.example/abc"`,
		"oddkey/" + file:                 `project = "x"` + "\n" + `"two\nlines" = "y"`,
		"badtype/" + file:                `project = "x"` + "\n" + `claim_ttl = 8`,
		"badtoml/" + file:                `project = `,
		"badname/" + file:                `project = "../etc"`,
		"upper/" + file:                  `Project = "x"`,
		"comment/" + file:                "# the backlog of this repo\n" + `project = "commented-0001"  # trailing`,
		"dirnamedlikefile/" + file + "/": "",
	})

	tests := []struct {
		name     string
		env      Env
		cwd      string
		want     Location // compared when wantCode is empty
		wantCode api.Code
		wantIn   string // substring of the message
	}{
		{
			name: "the project file in the working directory",
			cwd:  "repo",
			want: Location{Project: "outer-1a2b", Root: "repo", File: "repo/" + file, ClaimTTL: "3d"},
		},
		{
			name: "walks up to the nearest project file",
			cwd:  "repo/pkg/deep",
			want: Location{Project: "outer-1a2b", Root: "repo", File: "repo/" + file, ClaimTTL: "3d"},
		},
		{
			name: "the nearest file wins over one further up",
			cwd:  "repo/vendor/inner/src",
			want: Location{Project: "inner-9f9f", Root: "repo/vendor/inner", File: "repo/vendor/inner/" + file},
		},
		{
			name: "the environment names the project; the file still supplies the rest",
			env:  Env{EnvProject: "from-env"},
			cwd:  "repo/pkg",
			want: Location{Project: "from-env", Root: "repo", File: "repo/" + file, ClaimTTL: "3d"},
		},
		{
			name: "the environment alone is enough",
			env:  Env{EnvProject: "from-env"},
			cwd:  "elsewhere",
			want: Location{Project: "from-env", Root: "elsewhere"},
		},
		{
			name: "a file without a name is fine when the environment gives one",
			env:  Env{EnvProject: "from-env"},
			cwd:  "nameless",
			want: Location{Project: "from-env", Root: "nameless", File: "nameless/" + file, ClaimTTL: "36h"},
		},
		{
			name: "comments are allowed",
			cwd:  "comment",
			want: Location{Project: "commented-0001", Root: "comment", File: "comment/" + file},
		},
		{
			name: "a directory with the file's name is not a project file",
			cwd:  "dirnamedlikefile", wantCode: api.CodeNotFound,
		},
		{name: "no project anywhere", cwd: "elsewhere", wantCode: api.CodeNotFound, wantIn: "no backlog found"},
		{name: "an empty variable counts as unset", env: Env{EnvProject: ""}, cwd: "elsewhere", wantCode: api.CodeNotFound},
		{name: "a file that names no project", cwd: "nameless", wantCode: api.CodeUsage, wantIn: "does not name a project"},
		{name: "an unknown key is rejected", cwd: "badkey", wantCode: api.CodeUsage, wantIn: "clam_ttl"},
		{name: "a server does not belong in the file", cwd: "server", wantCode: api.CodeUsage, wantIn: "it does not know: server"},
		{name: "a server in the file is refused even when the environment names the project", env: Env{EnvProject: "p"}, cwd: "server", wantCode: api.CodeUsage, wantIn: EnvServer},
		{name: "a webhook URL does not belong in the file", cwd: "webhook", wantCode: api.CodeUsage, wantIn: "webhook_url"},
		{name: "a key that is not a plain word is shown in quotes, on one line", cwd: "oddkey", wantCode: api.CodeUsage, wantIn: `it does not know: "two\nlines"`},
		{name: "a key of the wrong type", cwd: "badtype", wantCode: api.CodeUsage, wantIn: "claim_ttl has to be a quoted string"},
		{name: "broken TOML", cwd: "badtoml", wantCode: api.CodeUsage, wantIn: "not valid TOML"},
		{name: "a name that could leave the data directory", cwd: "badname", wantCode: api.CodeUsage, wantIn: "cannot name a project"},
		{name: "keys are case sensitive", cwd: "upper", wantCode: api.CodeUsage, wantIn: "Project"},
		{name: "a bad name in the environment", env: Env{EnvProject: "Has Spaces"}, cwd: "repo", wantCode: api.CodeUsage, wantIn: EnvProject},
		{name: "a broken file is reported even when the environment names the project", env: Env{EnvProject: "p"}, cwd: "badkey", wantCode: api.CodeUsage},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Find(tt.env, filepath.Join(root, filepath.FromSlash(tt.cwd)))
			if tt.wantCode != "" {
				e := wantError(t, err, tt.wantCode)
				if !strings.Contains(e.Message+strings.Join(e.Hints, "\n"), tt.wantIn) {
					t.Errorf("error %q %q does not mention %q", e.Message, e.Hints, tt.wantIn)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			want := tt.want
			want.Root = filepath.Join(root, filepath.FromSlash(want.Root))
			if want.File != "" {
				want.File = filepath.Join(root, filepath.FromSlash(want.File))
			}
			if *got != want {
				t.Errorf("Find = %+v\nwant   %+v", *got, want)
			}
		})
	}
}

// The project file is committed and may come from a repository the user does not
// control, so it never decides where requests and the token go: a server key is refused
// like any unknown key, and the hint names the variable to set instead (DESIGN section 2).
func TestProjectFileCannotNameAServer(t *testing.T) {
	file := brand.ProjectFile()
	for _, line := range []string{
		`server = "https://backlog.example"`,
		`server = "http://127.0.0.1:7878"`,
		`Server = "https://backlog.example"`,
		`server_url = "https://backlog.example"`,
		`server = 7878`,
		`[server]` + "\n" + `url = "https://backlog.example"`,
	} {
		root := tree(t, map[string]string{file: `project = "p-1"` + "\n" + line + "\n"})
		path := filepath.Join(root, file)

		_, err := ReadFile(path)
		e := wantError(t, err, api.CodeUsage)
		if !strings.Contains(e.Message, path) || !strings.Contains(e.Message, "does not know") {
			t.Errorf("%s: message %q should name the file and say the key is unknown", line, e.Message)
		}
		if strings.Contains(e.Message, "backlog.example") || strings.Contains(strings.Join(e.Hints, " "), "backlog.example") {
			t.Errorf("%s: the error repeats the address the file tried to set: %q %q", line, e.Message, e.Hints)
		}
		first := e.Hints[0]
		if !strings.Contains(first, EnvServer) || !strings.Contains(first, "in the environment instead") || !strings.Contains(first, "committed") {
			t.Errorf("%s: the first hint should say to set %s in the environment, and why: %q", line, EnvServer, first)
		}
		if last := e.Hints[len(e.Hints)-1]; strings.Contains(last, "server") || !strings.Contains(last, "project") || !strings.Contains(last, "claim_ttl") {
			t.Errorf("%s: the last hint should list the keys the file may hold, without server: %q", line, last)
		}

		// Nothing of it reaches the configuration, with or without a server in the
		// environment: the file is refused, it is not merely overridden.
		for _, env := range []Env{
			{"HOME": "/home/u", EnvActor: "ana"},
			{"HOME": "/home/u", EnvActor: "ana", EnvServer: "http://127.0.0.1:7878", EnvToken: "t"},
			{"HOME": "/home/u", EnvActor: "ana", EnvProject: "other"},
		} {
			cfg, err := Load(env, root, Host{Name: "box"})
			wantError(t, err, api.CodeUsage)
			if cfg != nil {
				t.Errorf("%s: Load returned a configuration: %+v", line, cfg)
			}
		}
	}

	// The two environment-only settings each get their own hint when both are tried.
	root := tree(t, map[string]string{file: `project = "p-1"` + "\n" + `server = "https://backlog.example"` + "\n" + `webhook_url = "https://hooks.example/x"`})
	_, err := ReadFile(filepath.Join(root, file))
	e := wantError(t, err, api.CodeUsage)
	if len(e.Hints) != 3 || !strings.Contains(e.Hints[0], EnvServer) || !strings.Contains(e.Hints[1], EnvWebhookURL) {
		t.Errorf("hints = %q, want one for the server, one for the webhook, then the keys", e.Hints)
	}
	// However the key is spelt, as long as one of its words is about a server.
	for _, key := range []string{"servers", "SERVER_URL", "backlog-server", "serverUrl", `"backlog.server.url"`} {
		root = tree(t, map[string]string{file: `project = "p-1"` + "\n" + key + ` = "https://backlog.example"`})
		_, err = ReadFile(filepath.Join(root, file))
		if e := wantError(t, err, api.CodeUsage); len(e.Hints) != 2 || !strings.Contains(e.Hints[0], EnvServer) {
			t.Errorf("%s: hints = %q, want the server hint first", key, e.Hints)
		}
	}
	// A key that merely resembles neither gets neither hint.
	for _, key := range []string{"clam_ttl", "observer", "preserve_red", "hook"} {
		root = tree(t, map[string]string{file: `project = "p-1"` + "\n" + key + ` = "8h"`})
		_, err = ReadFile(filepath.Join(root, file))
		if e := wantError(t, err, api.CodeUsage); len(e.Hints) != 1 {
			t.Errorf("%s: hints = %q, want the list of keys alone", key, e.Hints)
		}
	}
}

// The not-found error has to say where the search looked, in the order it looked (the
// variable, then the walk up from the working directory), that the command belongs
// inside the repository, and only last that init starts a new backlog.
func TestNotFoundSaysWhereItLooked(t *testing.T) {
	root := tree(t, map[string]string{"a/b/": ""})
	cwd := filepath.Join(root, "a", "b")
	_, err := Find(Env{}, cwd)
	e := wantError(t, err, api.CodeNotFound)
	if len(e.Hints) != 3 {
		t.Fatalf("hints = %q, want three", e.Hints)
	}
	looked := e.Hints[0]
	iVar, iFile, iDir := strings.Index(looked, EnvProject), strings.Index(looked, brand.ProjectFile()), strings.Index(looked, cwd)
	if iVar < 0 || iFile < 0 || iDir < 0 || !(iVar < iFile && iFile < iDir) {
		t.Errorf("first hint should name %s, then %s, then %s: %q", EnvProject, brand.ProjectFile(), cwd, looked)
	}
	if !strings.Contains(e.Hints[1], "inside the repository") {
		t.Errorf("second hint should say the command belongs inside the repository: %q", e.Hints[1])
	}
	if !strings.HasSuffix(e.Hints[2], brand.Cmd("init")) || !strings.Contains(e.Hints[2], "adds files") {
		t.Errorf("last hint should offer init and say that it adds files: %q", e.Hints[2])
	}
	for _, h := range e.Hints[:2] {
		if strings.Contains(h, brand.Cmd("init")) {
			t.Errorf("init is mentioned before the last hint: %q", h)
		}
	}
}

func TestValidName(t *testing.T) {
	valid := []string{"a", "0", "myrepo-3fa9", "a.b_c-d", strings.Repeat("x", 64)}
	invalid := []string{"", "-a", ".a", "_a", "A", "a b", "a/b", "../a", "a\\b", strings.Repeat("x", 65), "é", "a\n"}
	for _, s := range valid {
		if !ValidName(s) {
			t.Errorf("ValidName(%q) = false, want true", s)
		}
	}
	for _, s := range invalid {
		if ValidName(s) {
			t.Errorf("ValidName(%q) = true, want false", s)
		}
	}
}

func TestDataDir(t *testing.T) {
	name := brand.DataDirName()
	tests := []struct {
		name    string
		goos    string
		env     Env
		want    string
		wantErr bool
	}{
		{name: "the variable wins", goos: "darwin", env: Env{EnvDataDir: "/data/x", "HOME": "/home/u"}, want: "/data/x"},
		{name: "a relative variable is taken against the working directory", goos: "linux", env: Env{EnvDataDir: "stores"}, want: "/work/dir/stores"},
		{name: "macOS", goos: "darwin", env: Env{"HOME": "/Users/u", "XDG_DATA_HOME": "/xdg"}, want: "/Users/u/Library/Application Support/" + name},
		{name: "Linux with XDG_DATA_HOME", goos: "linux", env: Env{"HOME": "/home/u", "XDG_DATA_HOME": "/xdg"}, want: "/xdg/" + name},
		{name: "Linux default", goos: "linux", env: Env{"HOME": "/home/u"}, want: "/home/u/.local/share/" + name},
		{name: "a relative XDG_DATA_HOME is ignored", goos: "linux", env: Env{"HOME": "/home/u", "XDG_DATA_HOME": "rel"}, want: "/home/u/.local/share/" + name},
		{name: "XDG_DATA_HOME needs no HOME", goos: "linux", env: Env{"XDG_DATA_HOME": "/xdg"}, want: "/xdg/" + name},
		{name: "macOS without HOME", goos: "darwin", env: Env{}, wantErr: true},
		{name: "Linux without HOME", goos: "linux", env: Env{}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := DataDirOn(tt.goos, tt.env, "/work/dir")
			if tt.wantErr {
				e := wantError(t, err, api.CodeUsage)
				if !strings.Contains(strings.Join(e.Hints, "\n"), EnvDataDir) {
					t.Errorf("hints %q should name %s", e.Hints, EnvDataDir)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got != filepath.FromSlash(tt.want) {
				t.Errorf("DataDirOn = %q, want %q", got, tt.want)
			}
		})
	}
}

// DESIGN section 2: one SQLite file per project, in a directory of its own,
// <data dir>/<project>/<name>.db, so that a sandbox can be given one project's store.
func TestStorePath(t *testing.T) {
	data := filepath.FromSlash("/data/dir")
	if got, want := StoreDir(data, "myrepo-3fa9"), filepath.Join(data, "myrepo-3fa9"); got != want {
		t.Errorf("StoreDir = %q, want %q", got, want)
	}
	if got, want := StorePath(data, "myrepo-3fa9"), filepath.Join(data, "myrepo-3fa9", brand.Name+".db"); got != want {
		t.Errorf("StorePath = %q, want %q", got, want)
	}
	if got, want := StoreFile(), brand.Name+".db"; got != want {
		t.Errorf("StoreFile = %q, want %q", got, want)
	}
	// The file has the same name for every project: it is the directory that tells
	// two stores apart, and SQLite's -wal and -shm files stay inside it.
	a, b := StorePath(data, "a"), StorePath(data, "b")
	if filepath.Base(a) != filepath.Base(b) || filepath.Dir(a) == filepath.Dir(b) {
		t.Errorf("two projects: %q and %q", a, b)
	}
	// A valid name is one path element directly under the data directory.
	for _, name := range []string{"a", "0", "myrepo-3fa9", "a.b_c-d", "a..b", strings.Repeat("x", 64)} {
		if !ValidName(name) {
			t.Fatalf("%q should be a valid name", name)
		}
		if dir := StoreDir(data, name); filepath.Dir(dir) != data || filepath.Base(dir) != name {
			t.Errorf("StoreDir(%q) = %q, which is not directly under %q", name, dir, data)
		}
	}
}

func TestIdentity(t *testing.T) {
	const root = "/repo"
	host := Host{Name: "box", User: "osuser"}
	term := Host{Name: "box", User: "osuser", Terminal: true}
	fallback := func(actor string) string { return FallbackSession(actor, "box", root) }

	tests := []struct {
		name string
		env  Env
		host Host
		want api.Meta
	}{
		{
			name: "step 1: the tool's own variables",
			env:  Env{EnvActor: "ana", EnvActorKind: "person", EnvSession: "s-1", "CLAUDECODE": "1", "CLAUDE_CODE_SESSION_ID": "cc-1"},
			host: host,
			want: api.Meta{Actor: "ana", Kind: "person", Session: "s-1"},
		},
		{
			name: "step 2: Claude Code",
			env:  Env{"CLAUDE_CODE_CHILD_SESSION": "1", "CLAUDE_CODE_SESSION_ID": "cc-1", "USER": "ana"},
			host: term,
			want: api.Meta{Actor: ActorClaudeCode, Kind: "agent", Session: "cc-1"},
		},
		{
			name: "step 2: the older Claude Code marker",
			env:  Env{"CLAUDECODE": "1", "CLAUDE_CODE_SESSION_ID": "cc-1"},
			host: host,
			want: api.Meta{Actor: ActorClaudeCode, Kind: "agent", Session: "cc-1"},
		},
		{
			name: "step 2: a marker without a session id is still an agent, with the fallback id",
			env:  Env{"CLAUDECODE": "1"},
			host: term,
			want: api.Meta{Actor: ActorClaudeCode, Kind: "agent", Session: fallback(ActorClaudeCode)},
		},
		{
			name: "a Claude Code session id without a marker is not a detection",
			env:  Env{"CLAUDE_CODE_SESSION_ID": "cc-1", "USER": "ana"},
			host: term,
			want: api.Meta{Actor: "ana", Kind: "person", Session: fallback("ana")},
		},
		{
			name: "a marker with another value is not a detection",
			env:  Env{"CLAUDECODE": "0", "USER": "ana"},
			host: host,
			want: api.Meta{Actor: "ana", Kind: "agent", Session: fallback("ana")},
		},
		{
			name: "step 3: Codex session id",
			env:  Env{"CODEX_SESSION_ID": "cx-root", "CODEX_THREAD_ID": "cx-thread"},
			host: term,
			want: api.Meta{Actor: ActorCodex, Kind: "agent", Session: "cx-root"},
		},
		{
			name: "step 3: Codex thread id when there is no session id",
			env:  Env{"CODEX_THREAD_ID": "cx-thread"},
			host: host,
			want: api.Meta{Actor: ActorCodex, Kind: "agent", Session: "cx-thread"},
		},
		{
			name: "Claude Code comes before Codex for the actor",
			env:  Env{"CLAUDECODE": "1", "CLAUDE_CODE_SESSION_ID": "cc-1", "CODEX_SESSION_ID": "cx-1"},
			host: host,
			want: api.Meta{Actor: ActorClaudeCode, Kind: "agent", Session: "cc-1"},
		},
		{
			name: "per field: Claude Code gives no session id, so Codex's is the first match",
			env:  Env{"CLAUDECODE": "1", "CODEX_SESSION_ID": "cx-1"},
			host: host,
			want: api.Meta{Actor: ActorClaudeCode, Kind: "agent", Session: "cx-1"},
		},
		{
			name: "per field: only the session is set by hand",
			env:  Env{EnvSession: "mine", "CLAUDECODE": "1", "CLAUDE_CODE_SESSION_ID": "cc-1"},
			host: host,
			want: api.Meta{Actor: ActorClaudeCode, Kind: "agent", Session: "mine"},
		},
		{
			name: "per field: only the actor is set by hand",
			env:  Env{EnvActor: "reviewer", "CODEX_SESSION_ID": "cx-1"},
			host: host,
			want: api.Meta{Actor: "reviewer", Kind: "agent", Session: "cx-1"},
		},
		{
			name: "per field: only the kind is set by hand",
			env:  Env{EnvActorKind: "person", "CLAUDECODE": "1", "CLAUDE_CODE_SESSION_ID": "cc-1"},
			host: host,
			want: api.Meta{Actor: ActorClaudeCode, Kind: "person", Session: "cc-1"},
		},
		{
			name: "step 4: a person at a terminal",
			env:  Env{"USER": "ana"},
			host: term,
			want: api.Meta{Actor: "ana", Kind: "person", Session: fallback("ana")},
		},
		{
			name: "step 4: no terminal means an agent",
			env:  Env{"USER": "ana"},
			host: host,
			want: api.Meta{Actor: "ana", Kind: "agent", Session: fallback("ana")},
		},
		{
			name: "step 4: LOGNAME when USER is missing",
			env:  Env{"LOGNAME": "bo"},
			host: host,
			want: api.Meta{Actor: "bo", Kind: "agent", Session: fallback("bo")},
		},
		{
			name: "step 4: the OS user when the environment names none",
			env:  Env{},
			host: host,
			want: api.Meta{Actor: "osuser", Kind: "agent", Session: fallback("osuser")},
		},
		{
			name: "step 4: nobody at all still has a name",
			env:  Env{},
			host: Host{},
			want: api.Meta{Actor: "unknown", Kind: "agent", Session: FallbackSession("unknown", "", root)},
		},
		{
			name: "the fallback id follows an actor set by hand",
			env:  Env{EnvActor: "ana", "USER": "bo"},
			host: term,
			want: api.Meta{Actor: "ana", Kind: "person", Session: fallback("ana")},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Identity(tt.env, root, tt.host)
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Errorf("Identity = %+v\nwant       %+v", got, tt.want)
			}
		})
	}

	bad := []struct {
		name string
		env  Env
		want string
	}{
		{"an unknown kind", Env{EnvActorKind: "robot"}, EnvActorKind},
		{"a blank actor", Env{EnvActor: "   "}, EnvActor},
		{"a session with a line break", Env{EnvSession: "a\nb"}, EnvSession},
		{"an endless session id", Env{EnvSession: strings.Repeat("s", 129)}, EnvSession},
	}
	for _, tt := range bad {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Identity(tt.env, root, host)
			e := wantError(t, err, api.CodeUsage)
			if !strings.Contains(e.Message, tt.want) {
				t.Errorf("error %q should name %s", e.Message, tt.want)
			}
		})
	}
}

func TestFallbackSession(t *testing.T) {
	root := tree(t, map[string]string{"repo/": ""})
	repo := filepath.Join(root, "repo")

	got := FallbackSession("ana", "box", repo)
	sum := sha256.Sum256([]byte("ana\x00box\x00" + repo))
	if want := "wt-" + hex.EncodeToString(sum[:])[:8]; got != want {
		t.Errorf("FallbackSession = %q, want %q", got, want)
	}
	if len(got) != len("wt-")+8 {
		t.Errorf("FallbackSession = %q, want wt- and 8 hex digits", got)
	}
	if again := FallbackSession("ana", "box", repo); again != got {
		t.Errorf("FallbackSession is not stable: %q then %q", got, again)
	}

	other := tree(t, map[string]string{"repo/": ""})
	for what, id := range map[string]string{
		"actor": FallbackSession("bo", "box", repo),
		"host":  FallbackSession("ana", "laptop", repo),
		"root":  FallbackSession("ana", "box", filepath.Join(other, "repo")),
	} {
		if id == got {
			t.Errorf("a different %s gives the same id %q", what, id)
		}
	}

	link := filepath.Join(root, "link")
	if err := os.Symlink(repo, link); err != nil {
		t.Skipf("cannot make a symlink: %v", err)
	}
	if viaLink := FallbackSession("ana", "box", link); viaLink != got {
		t.Errorf("the same tree through a symlink gives %q, want %q", viaLink, got)
	}
	if trailing := FallbackSession("ana", "box", repo+string(filepath.Separator)); trailing != got {
		t.Errorf("a trailing separator gives %q, want %q", trailing, got)
	}
}

func TestParseDuration(t *testing.T) {
	tests := []struct {
		in   string
		want time.Duration
	}{
		{"36h", 36 * time.Hour},
		{"3d", 72 * time.Hour},
		{"1d12h", 36 * time.Hour},
		{"1.5d", 36 * time.Hour},
		{"90m", 90 * time.Minute},
		{"1h30m", 90 * time.Minute},
		{"45s", 45 * time.Second},
		{"1h30m15s", time.Hour + 30*time.Minute + 15*time.Second},
		{"0.5h", 30 * time.Minute},
		{"250ms", 250 * time.Millisecond},
		{" 8h ", 8 * time.Hour},
		{"-2h", -2 * time.Hour},
		{"+2d", 48 * time.Hour},
		{"0s", 0},
	}
	for _, tt := range tests {
		got, err := ParseDuration(tt.in)
		if err != nil {
			t.Errorf("ParseDuration(%q): %v", tt.in, err)
			continue
		}
		if got != tt.want {
			t.Errorf("ParseDuration(%q) = %v, want %v", tt.in, got, tt.want)
		}
	}
	for _, in := range []string{"", " ", "8", "h", "8x", "3 d", "d3", "1.2.3h", "eight hours", "-", "99999999999d", "9999999999999999h", "1w"} {
		_, err := ParseDuration(in)
		e := wantError(t, err, api.CodeUsage)
		if !strings.Contains(e.Message, "not a duration") {
			t.Errorf("ParseDuration(%q) error = %q", in, e.Message)
		}
	}
}

func TestLoad(t *testing.T) {
	file := brand.ProjectFile()
	root := tree(t, map[string]string{
		"plain/" + file:  `project = "plain-0001"`,
		"ttl/" + file:    `project = "slow-0002"` + "\n" + `claim_ttl = "3d"`,
		"badttl/" + file: `project = "p"` + "\n" + `claim_ttl = "soon"`,
	})
	host := Host{Name: "box"}
	base := Env{"HOME": "/home/u", EnvActor: "ana", EnvActorKind: "person", EnvSession: "s-1", EnvDataDir: "/data"}
	with := func(extra Env) Env {
		e := Env{}
		for k, v := range base {
			e[k] = v
		}
		for k, v := range extra {
			e[k] = v
		}
		return e
	}

	t.Run("local mode with defaults", func(t *testing.T) {
		cfg, err := Load(with(nil), filepath.Join(root, "plain"), host)
		if err != nil {
			t.Fatal(err)
		}
		want := Config{
			Project: "plain-0001", Root: filepath.Join(root, "plain"), File: filepath.Join(root, "plain", file),
			DataDir: "/data", ClaimTTL: DefaultClaimTTL, Meta: api.Meta{Actor: "ana", Kind: "person", Session: "s-1"},
		}
		if *cfg != want {
			t.Errorf("Load = %+v\nwant   %+v", *cfg, want)
		}
		if DefaultClaimTTL != 8*time.Hour {
			t.Errorf("the default claim TTL is %v, want 8h", DefaultClaimTTL)
		}
	})

	t.Run("the file names a claim TTL", func(t *testing.T) {
		cfg, err := Load(with(Env{EnvToken: "secret"}), filepath.Join(root, "ttl"), host)
		if err != nil {
			t.Fatal(err)
		}
		// A token alone names no server: the local store is used.
		if cfg.Server != "" || cfg.Token != "secret" || cfg.ClaimTTL != 72*time.Hour {
			t.Errorf("Load = server %q token %q ttl %v", cfg.Server, cfg.Token, cfg.ClaimTTL)
		}
	})

	t.Run("the server and the token come from the environment", func(t *testing.T) {
		cfg, err := Load(with(Env{EnvServer: "https://backlog.example/team/", EnvToken: "secret"}), filepath.Join(root, "plain"), host)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Server != "https://backlog.example/team" || cfg.Token != "secret" {
			t.Errorf("Load = server %q token %q", cfg.Server, cfg.Token)
		}
	})

	t.Run("the environment overrides the claim TTL of the file", func(t *testing.T) {
		cfg, err := Load(with(Env{EnvServer: "http://127.0.0.1:7878/", EnvClaimTTL: "90m"}), filepath.Join(root, "ttl"), host)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Server != "http://127.0.0.1:7878" || cfg.ClaimTTL != 90*time.Minute {
			t.Errorf("Load = server %q ttl %v", cfg.Server, cfg.ClaimTTL)
		}
	})

	t.Run("the webhook URL comes from the environment", func(t *testing.T) {
		cfg, err := Load(with(Env{EnvWebhookURL: "https://hooks.example/x"}), filepath.Join(root, "plain"), host)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.WebhookURL != "https://hooks.example/x" {
			t.Errorf("WebhookURL = %q", cfg.WebhookURL)
		}
	})

	t.Run("a server needs no data directory", func(t *testing.T) {
		env := Env{EnvServer: "http://127.0.0.1:7878", EnvActor: "ana"}
		cfg, err := Load(env, filepath.Join(root, "plain"), host)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.DataDir != "" {
			t.Errorf("DataDir = %q, want it empty", cfg.DataDir)
		}
	})

	t.Run("local mode needs a data directory", func(t *testing.T) {
		_, err := Load(Env{EnvActor: "ana"}, filepath.Join(root, "plain"), host)
		wantError(t, err, api.CodeUsage)
	})

	bad := []struct {
		name, dir string
		env       Env
		wantIn    string
	}{
		{"a claim TTL in the file that does not parse", "badttl", nil, "claim_ttl"},
		{"a claim TTL in the environment that does not parse", "plain", Env{EnvClaimTTL: "8"}, EnvClaimTTL},
		{"a claim TTL of nothing", "plain", Env{EnvClaimTTL: "0s"}, "at least one second"},
		{"a negative claim TTL", "plain", Env{EnvClaimTTL: "-1h"}, "at least one second"},
		{"a server without a scheme", "plain", Env{EnvServer: "backlog.example"}, "not a server address"},
		{"a server with another scheme", "plain", Env{EnvServer: "ftp://x"}, EnvServer},
		{"a server with credentials", "plain", Env{EnvServer: "http://u:p@127.0.0.1"}, "credentials"},
		{"a token that would cross the network in clear text", "plain", Env{EnvServer: "http://backlog.example:7878", EnvToken: "secret"}, "clear text"},
		{"an identity that cannot be", "plain", Env{EnvActorKind: "robot"}, EnvActorKind},
	}
	for _, tt := range bad {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Load(with(tt.env), filepath.Join(root, tt.dir), host)
			e := wantError(t, err, api.CodeUsage)
			if !strings.Contains(e.Message, tt.wantIn) {
				t.Errorf("error %q should mention %q", e.Message, tt.wantIn)
			}
		})
	}

	t.Run("no project", func(t *testing.T) {
		_, err := Load(with(nil), root, host)
		wantError(t, err, api.CodeNotFound)
	})
}

// The fallback session is one identity per actor, machine and working tree: commands
// run anywhere in one checkout agree on who they are, and another checkout is another
// session.
func TestFallbackSessionFollowsTheWorkingTree(t *testing.T) {
	file := brand.ProjectFile()
	root := tree(t, map[string]string{
		"one/" + file:   `project = "shared-0001"`,
		"one/pkg/deep/": "",
		"two/" + file:   `project = "shared-0001"`,
		"bare/a/":       "",
		"bare/b/":       "",
	})
	host := Host{Name: "box", User: "ana"}
	env := Env{"HOME": "/home/ana", "USER": "ana"}
	session := func(env Env, dir string) string {
		t.Helper()
		cfg, err := Load(env, filepath.Join(root, filepath.FromSlash(dir)), host)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(cfg.Meta.Session, "wt-") {
			t.Fatalf("session = %q, want a fallback id", cfg.Meta.Session)
		}
		return cfg.Meta.Session
	}

	top, deep, other := session(env, "one"), session(env, "one/pkg/deep"), session(env, "two")
	if top != deep {
		t.Errorf("two directories of one checkout are two sessions: %s and %s", top, deep)
	}
	if top == other {
		t.Errorf("two checkouts of the same project share the session %s", top)
	}

	// With no project file there is no tree: the project's name anchors the id, so
	// moving between directories does not change who the caller is.
	named := Env{"HOME": "/home/ana", "USER": "ana", EnvProject: "shared-0001"}
	a, b := session(named, "bare/a"), session(named, "bare/b")
	if a != b {
		t.Errorf("without a project file the session depends on the directory: %s and %s", a, b)
	}
	elsewhere := Env{"HOME": "/home/ana", "USER": "ana", EnvProject: "another-0002"}
	if c := session(elsewhere, "bare/a"); c == a {
		t.Errorf("two projects named in the environment share the session %s", a)
	}
}

func TestEnvFrom(t *testing.T) {
	env := EnvFrom([]string{"A=1", "B=x=y", "A=2", "EMPTY=", "NOEQUALS", "=odd"})
	if env.Get("A") != "2" {
		t.Errorf("A = %q, want the last assignment", env.Get("A"))
	}
	if env.Get("B") != "x=y" {
		t.Errorf("B = %q, want everything after the first =", env.Get("B"))
	}
	if env.Get("EMPTY") != "" || env.Get("NOEQUALS") != "" || env.Get("MISSING") != "" {
		t.Errorf("empty, malformed and missing variables should all read as unset")
	}
}

func TestClock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "clock")
	if err := os.WriteFile(path, []byte("1767949200\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got := Clock(Env{EnvClockFile: path}).Now()
	if want := time.Unix(1767949200, 0).UTC(); !got.Equal(want) {
		t.Errorf("the file clock reads %v, want %v", got, want)
	}
	if now := Clock(Env{}).Now(); time.Since(now) > time.Minute || time.Until(now) > time.Minute {
		t.Errorf("without the seam the clock should be the wall clock, got %v", now)
	}
}

func TestIsTerminal(t *testing.T) {
	if IsTerminal(strings.NewReader("")) {
		t.Error("a reader without a file descriptor is not a terminal")
	}
	if IsTerminal(nil) {
		t.Error("nil is not a terminal")
	}
	file, err := os.Create(filepath.Join(t.TempDir(), "plain"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if IsTerminal(file) {
		t.Error("a regular file is not a terminal")
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	if IsTerminal(r) || IsTerminal(w) {
		t.Error("a pipe is not a terminal")
	}

	// The positive case needs a real terminal device.
	pty := openTerminal(t)
	if !IsTerminal(pty) {
		t.Error("a pseudo-terminal is a terminal")
	}
	if h := DetectHost(pty, strings.NewReader("")); !h.Terminal {
		t.Error("DetectHost: a terminal on stdin makes Terminal true")
	}
	if h := DetectHost(strings.NewReader(""), file); h.Terminal {
		t.Error("DetectHost: no terminal on either stream makes Terminal false")
	}
}
