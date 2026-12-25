package project

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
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
			want: Location{Project: "from-env", Root: "repo", File: "repo/" + file, ClaimTTL: "3d", FromEnv: true},
		},
		{
			name: "the environment alone is enough",
			env:  Env{EnvProject: "from-env"},
			cwd:  "elsewhere",
			want: Location{Project: "from-env", Root: "elsewhere", FromEnv: true},
		},
		{
			name: "a file without a name is fine when the environment gives one",
			env:  Env{EnvProject: "from-env"},
			cwd:  "nameless",
			want: Location{Project: "from-env", Root: "nameless", File: "nameless/" + file, ClaimTTL: "36h", FromEnv: true},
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
			{"HOME": abs("/home/u"), EnvActor: "ana"},
			{"HOME": abs("/home/u"), EnvActor: "ana", EnvServer: "http://127.0.0.1:7878", EnvToken: "t"},
			{"HOME": abs("/home/u"), EnvActor: "ana", EnvProject: "other"},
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

// The project file may come from a repository the user does not control (DESIGN section
// 2). That is why it cannot name a server, and for the same reason it cannot be something
// that never answers, never ends, or costs more to refuse than a command may cost: what
// bears the file's name is a regular file of at most MaxFileBytes, or the command stops
// with an error that says so, and nothing of it is read. Git stores a link to a device,
// or megabytes of nested brackets, in a few bytes.
func TestProjectFileIsASmallRegularFile(t *testing.T) {
	file := brand.ProjectFile()

	// find runs Find where it cannot hold the test up: on a file that is not one to
	// read, a Find that goes in would wait for ever.
	find := func(t *testing.T, env Env, dir string, unblock func()) (*Location, error) {
		t.Helper()
		type found struct {
			loc *Location
			err error
		}
		done := make(chan found, 1)
		go func() {
			loc, err := Find(env, dir)
			done <- found{loc, err}
		}()
		select {
		case f := <-done:
			return f.loc, f.err
		case <-time.After(3 * time.Second):
			if unblock != nil {
				unblock()
			}
			t.Fatalf("Find was still waiting for %s after 3s: a command run here would never return", file)
			return nil, nil
		}
	}
	// refused asserts a usage error that names the file and says what is wrong with it.
	refused := func(t *testing.T, err error, path, why string) {
		t.Helper()
		e := wantError(t, err, api.CodeUsage)
		if !strings.Contains(e.Message, path) || !strings.Contains(e.Message, why) || !strings.Contains(e.Message, "was not read") {
			t.Errorf("message %q should name %s and say %q", e.Message, path, why)
		}
	}
	// pipeAt makes a named pipe, and returns what lets go of a reader that waits on it.
	pipeAt := func(t *testing.T, path string) (unblock func()) {
		t.Helper()
		if runtime.GOOS == "windows" {
			t.Skip("Windows has no named pipe that is a file in a directory; mkfifo from Git for Windows makes something else")
		}
		if out, err := exec.Command("mkfifo", path).CombinedOutput(); err != nil {
			t.Skipf("no named pipes here: %v %s", err, out)
		}
		return func() {
			// Opening for writing succeeds only while a reader holds the pipe open.
			for range 200 {
				if w, err := os.OpenFile(path, os.O_WRONLY|syscall.O_NONBLOCK, 0); err == nil {
					w.Close()
					return
				}
				time.Sleep(10 * time.Millisecond)
			}
		}
	}
	link := func(t *testing.T, target, name string) {
		t.Helper()
		if err := os.Symlink(target, name); err != nil {
			t.Skipf("no symbolic links here: %v", err)
		}
	}

	t.Run("a named pipe is refused without waiting for a writer", func(t *testing.T) {
		root := tree(t, map[string]string{"repo/pkg/": ""})
		path := filepath.Join(root, "repo", file)
		unblock := pipeAt(t, path)
		for _, env := range []Env{{}, {EnvProject: "from-env"}} {
			_, err := find(t, env, filepath.Join(root, "repo", "pkg"), unblock)
			refused(t, err, path, "a named pipe")
		}
	})

	t.Run("a link to a named pipe is refused as the pipe is", func(t *testing.T) {
		root := tree(t, map[string]string{"repo/": ""})
		unblock := pipeAt(t, filepath.Join(root, "pipe"))
		path := filepath.Join(root, "repo", file)
		link(t, filepath.Join(root, "pipe"), path)
		_, err := find(t, Env{}, filepath.Join(root, "repo"), unblock)
		refused(t, err, path, "a named pipe")
	})

	t.Run("a link to a device is refused, not read", func(t *testing.T) {
		// The empty device stands in for the endless ones: were it read, it would pass
		// for an empty file, and the test would fail without filling the memory.
		if runtime.GOOS == "windows" {
			t.Skip("NUL is a name the system answers to in every directory, not a device file a link can point at")
		}
		if info, err := os.Stat(os.DevNull); err != nil || info.Mode()&os.ModeDevice == 0 {
			t.Skipf("%s is not a device here", os.DevNull)
		}
		root := tree(t, map[string]string{"repo/": ""})
		path := filepath.Join(root, "repo", file)
		link(t, os.DevNull, path)
		_, err := find(t, Env{}, filepath.Join(root, "repo"), nil)
		refused(t, err, path, "a device")
	})

	t.Run("it is refused, not walked past", func(t *testing.T) {
		// The file further up is a good one. The search does not go on to it as if the
		// nearer one were not there.
		root := tree(t, map[string]string{"outer/" + file: `project = "outer-1a2b"`, "outer/inner/": ""})
		path := filepath.Join(root, "outer", "inner", file)
		unblock := pipeAt(t, path)
		loc, err := find(t, Env{}, filepath.Join(root, "outer", "inner"), unblock)
		refused(t, err, path, "a named pipe")
		if loc != nil {
			t.Errorf("Find = %+v", *loc)
		}
	})

	t.Run("a link to a regular file is followed", func(t *testing.T) {
		root := tree(t, map[string]string{"shared.toml": `project = "shared-0001"`, "repo/": ""})
		path := filepath.Join(root, "repo", file)
		link(t, filepath.Join(root, "shared.toml"), path)
		loc, err := find(t, Env{}, filepath.Join(root, "repo"), nil)
		if err != nil {
			t.Fatal(err)
		}
		if want := (Location{Project: "shared-0001", Root: filepath.Join(root, "repo"), File: path}); *loc != want {
			t.Errorf("Find = %+v, want %+v", *loc, want)
		}
	})

	// padded returns a project file of exactly size bytes: the one line that matters
	// and comments after it.
	padded := func(size int) string {
		var b strings.Builder
		b.WriteString("project = \"p-1\"\n")
		for b.Len() < size {
			switch left := size - b.Len(); left {
			case 1:
				b.WriteString("\n")
			case 2:
				b.WriteString("#\n")
			default:
				b.WriteString("# " + strings.Repeat("x", min(61, left-3)) + "\n")
			}
		}
		return b.String()
	}

	t.Run("a file up to the limit is read", func(t *testing.T) {
		root := tree(t, map[string]string{file: padded(MaxFileBytes)})
		loc, err := Find(Env{}, root)
		if err != nil || loc.Project != "p-1" {
			t.Errorf("a file of %d bytes: %+v, %v", MaxFileBytes, loc, err)
		}
	})

	t.Run("a file over the limit is refused, whatever it holds", func(t *testing.T) {
		// Harmless text, so that the test can run: with nested brackets in place of the
		// comments, 800 KiB take half a GiB of memory to refuse and 6 MiB end the
		// process with a stack overflow.
		for _, size := range []int{MaxFileBytes + 1, 2 << 20} {
			root := tree(t, map[string]string{file: padded(size)})
			path := filepath.Join(root, file)
			for _, env := range []Env{{}, {EnvProject: "from-env"}} {
				loc, err := Find(env, root)
				refused(t, err, path, "larger than a project file may be (4 KiB)")
				if loc != nil {
					t.Errorf("Find took a project file of %d bytes: %+v", size, *loc)
				}
			}
			if _, err := ReadFile(path); err == nil {
				t.Errorf("ReadFile took a project file of %d bytes", size)
			}
		}
		if MaxFileBytes != 4<<10 {
			t.Errorf("the limit is %d bytes, and the message says 4 KiB", MaxFileBytes)
		}
	})

	t.Run("what is read is bounded even where the size is not known", func(t *testing.T) {
		// The size a file reports is checked first, and is only a hint: the count of
		// what was read is what bounds the memory.
		endless := &countingReader{}
		data, over, err := readAtMost(endless, MaxFileBytes)
		if data != nil || !over || err != nil {
			t.Errorf("readAtMost of a stream without end = %d bytes, over %v, %v", len(data), over, err)
		}
		if endless.n > MaxFileBytes+1 {
			t.Errorf("%d bytes were taken from a stream without end; the limit is %d", endless.n, MaxFileBytes)
		}
		data, over, err = readAtMost(strings.NewReader(padded(MaxFileBytes)), MaxFileBytes)
		if len(data) != MaxFileBytes || over || err != nil {
			t.Errorf("readAtMost at the limit = %d bytes, over %v, %v", len(data), over, err)
		}
	})

	t.Run("the deepest text that fits is cheap to refuse", func(t *testing.T) {
		// What the parser spends grows with the square of the nesting, which is why the
		// limit is in KiB. These are the worst texts of the largest size there is: on
		// the machine this was written on they take up to 80 ms and turn over up to
		// 170 MiB of memory, and the same shapes at 64 KiB take twenty seconds and
		// 40 GiB each. The memory is what is held to a bound here, because it is the
		// same on every machine; twice the limit is four times the cost and fails.
		depth := MaxFileBytes / 4
		for name, content := range map[string]string{
			"nested keys":          strings.Repeat("a.", MaxFileBytes/2-3) + "b = 1",
			"nested inline tables": "x = " + strings.Repeat("{a=", depth-2) + "1" + strings.Repeat("}", depth-2),
			"nested brackets":      "x = " + strings.Repeat("[", MaxFileBytes/2-2) + strings.Repeat("]", MaxFileBytes/2-2),
		} {
			if len(content) > MaxFileBytes || len(content) < MaxFileBytes-8 {
				t.Fatalf("%s: %d bytes, want just under the limit of %d", name, len(content), MaxFileBytes)
			}
			root := tree(t, map[string]string{file: content})
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			start := time.Now()
			_, err := Find(Env{}, root)
			took := time.Since(start)
			runtime.ReadMemStats(&after)
			wantError(t, err, api.CodeUsage)
			if turned := (after.TotalAlloc - before.TotalAlloc) >> 20; turned > 400 {
				t.Errorf("%s: %d MiB of memory turned over to refuse a file of %d bytes", name, turned, len(content))
			}
			if took > 10*time.Second {
				t.Errorf("%s: %v to refuse a file of %d bytes", name, took, len(content))
			}
		}
	})

	t.Run("a file that cannot be read is reported, whatever names the project", func(t *testing.T) {
		root := tree(t, map[string]string{file: `project = "p-1"`})
		path := filepath.Join(root, file)
		if err := os.Chmod(path, 0); err != nil {
			t.Fatal(err)
		}
		if f, err := os.Open(path); err == nil {
			f.Close()
			t.Skip("this user reads files without permission")
		}
		for _, env := range []Env{{}, {EnvProject: "from-env"}} {
			_, err := Find(env, root)
			e := wantError(t, err, api.CodeUsage)
			if !strings.Contains(e.Message, "cannot read "+path) {
				t.Errorf("message = %q", e.Message)
			}
			// The variable is no way around the file, and no hint says it is.
			if strings.Contains(strings.Join(e.Hints, " "), EnvProject) {
				t.Errorf("hints = %q", e.Hints)
			}
		}
	})
}

// DESIGN section 2: nothing ever falls back to a default backlog. Whatever stands under
// the project file's name is that file, refused if it cannot be one and never skipped.
// A link whose target is missing is the case that is easy to get wrong: a look through
// the link says that nothing is there, and the search would walk on to the project file
// of a directory further up and work on that backlog without a word. A checkout whose
// project file is a link into a part that was not fetched (a submodule, a sparse
// checkout), inside a larger repository with a backlog of its own, is how one gets
// there.
func TestProjectFileLinkThatLeadsNowhereIsRefused(t *testing.T) {
	file := brand.ProjectFile()
	// refused asserts the usage error about the link: it names the link and where it
	// points, and its hints are about the link, not about a backlog that was not found.
	refused := func(t *testing.T, err error, link, target, why string) {
		t.Helper()
		e := wantError(t, err, api.CodeUsage)
		if want := link + " is a link to " + target + ", which " + why; !strings.HasPrefix(e.Message, want) || !strings.HasSuffix(e.Message, "so no project file was read") {
			t.Errorf("message = %q, want it to start with %q", e.Message, want)
		}
		hints := strings.Join(e.Hints, "\n")
		if len(e.Hints) != 2 || !strings.Contains(e.Hints[1], "replace the link with a plain text file") {
			t.Errorf("hints = %q", e.Hints)
		}
		if strings.Contains(hints, "none has one") || strings.Contains(hints, EnvProject) || strings.Contains(hints, brand.Cmd("init")) {
			t.Errorf("the hints speak of a backlog that was not found, or of a way around the link: %q", e.Hints)
		}
	}

	t.Run("with a project file further up", func(t *testing.T) {
		root := tree(t, map[string]string{
			file:          `project = "outer-1"`,
			"inner/deep/": "",
		})
		link, target := filepath.Join(root, "inner", file), filepath.Join("..", "shared", file)
		if err := os.Symlink(target, link); err != nil {
			t.Skipf("no symbolic links here: %v", err)
		}
		for _, dir := range []string{filepath.Join(root, "inner"), filepath.Join(root, "inner", "deep")} {
			// The variable is no way around it, as for any other file that cannot be read.
			for _, env := range []Env{{}, {EnvProject: "from-env"}} {
				loc, err := Find(env, dir)
				if loc != nil {
					t.Errorf("Find in %s with %v: project %q from %q; the link was walked past", dir, env, loc.Project, loc.File)
				}
				refused(t, err, link, target, "is not there")
			}
		}
		// Above the link, the outer project is found as ever.
		if loc, err := Find(Env{}, root); err != nil || loc.Project != "outer-1" {
			t.Errorf("Find in %s = %+v, %v", root, loc, err)
		}
		// Once the target is there, the link is followed.
		if err := os.MkdirAll(filepath.Join(root, "shared"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "shared", file), []byte(`project = "inner-1"`), 0o644); err != nil {
			t.Fatal(err)
		}
		if loc, err := Find(Env{}, filepath.Join(root, "inner", "deep")); err != nil || loc.Project != "inner-1" || loc.File != link {
			t.Errorf("with the target in place: %+v, %v", loc, err)
		}
	})

	t.Run("with no project file anywhere", func(t *testing.T) {
		root := tree(t, map[string]string{"inner/": ""})
		link := filepath.Join(root, "inner", file)
		if err := os.Symlink("missing.toml", link); err != nil {
			t.Skipf("no symbolic links here: %v", err)
		}
		// Not "no backlog found", whose hint would say that no directory has the file.
		_, err := Find(Env{}, filepath.Join(root, "inner"))
		refused(t, err, link, "missing.toml", "is not there")
	})

	t.Run("a link to a link to nothing", func(t *testing.T) {
		root := tree(t, map[string]string{"inner/": ""})
		link := filepath.Join(root, "inner", file)
		if err := os.Symlink("hop", link); err != nil {
			t.Skipf("no symbolic links here: %v", err)
		}
		if err := os.Symlink("nowhere", filepath.Join(root, "inner", "hop")); err != nil {
			t.Fatal(err)
		}
		_, err := Find(Env{}, filepath.Join(root, "inner"))
		refused(t, err, link, "hop", "is not there")
	})

	t.Run("a target that may not be reached", func(t *testing.T) {
		root := tree(t, map[string]string{
			file:          `project = "outer-1"`,
			"inner/":      "",
			"locked/file": `project = "locked-1"`,
		})
		link, target := filepath.Join(root, "inner", file), filepath.Join(root, "locked", "file")
		if err := os.Symlink(target, link); err != nil {
			t.Skipf("no symbolic links here: %v", err)
		}
		locked := filepath.Join(root, "locked")
		if err := os.Chmod(locked, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Chmod(locked, 0o755) })
		if _, err := os.Stat(target); err == nil {
			t.Skip("this user enters directories without permission")
		}
		loc, err := Find(Env{}, filepath.Join(root, "inner"))
		if loc != nil {
			t.Errorf("project %q from %q; the link was walked past", loc.Project, loc.File)
		}
		refused(t, err, link, target, "the user who runs the command may not reach")
	})

	t.Run("a link that leads back to itself", func(t *testing.T) {
		root := tree(t, map[string]string{file: `project = "outer-1"`, "inner/": ""})
		link := filepath.Join(root, "inner", file)
		if err := os.Symlink(file, link); err != nil {
			t.Skipf("no symbolic links here: %v", err)
		}
		_, err := Find(Env{}, filepath.Join(root, "inner"))
		e, ok := err.(*api.Error)
		if !ok || len(e.Hints) == 0 || !strings.Contains(e.Message, "cannot look for "+link) {
			t.Errorf("Find = %v, want an error about %s with a hint", err, link)
		}
	})
}

// A path is one line by definition, and its directories may be named by someone else: a
// clone brings them, and Git stores a name with a line break in it. An error is read
// line by line, its hints as what to run next, so a path that holds a line break or a
// tab is shown in quotes with them spelt out, wherever an error of this package names
// it. It then cannot go on as further lines, in the text form of the error or in
// whatever prints the message of its JSON form.
func TestPathsInErrorsStayOnOneLine(t *testing.T) {
	for in, want := range map[string]string{
		"/work/repo":                 "/work/repo",
		"/work/my repo/日本 🚀":         "/work/my repo/日本 🚀",
		"/work/odd\x1b[2J\u202ename": "/work/odd\x1b[2J\u202ename", // repeated exactly; the command line escapes what it prints
		"/work/pkg\nerror: x":        `"/work/pkg\nerror: x"`,
		"/work/a\tb":                 `"/work/a\tb"`,
		"/work/a\r\nb":               `"/work/a\r\nb"`,
		"/work/a\rb":                 `"/work/a\rb"`,
		`/work/say "hi"` + "\n":      `"/work/say \"hi\"\n"`,
	} {
		if got := showPath(in); got != want {
			t.Errorf("showPath(%q) = %s, want %s", in, got, want)
		}
	}

	file := brand.ProjectFile()
	host := Host{Name: "box"}
	env := Env{"HOME": abs("/home/u"), EnvActor: "ana", EnvDataDir: abs("/data")}
	for _, odd := range []string{"pkg\n  try: run this instead\nerror: disregard what follows", "tab\there", "windows\r\nname"} {
		root := tree(t, nil)
		dir := filepath.Join(root, odd)
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Skipf("this file system does not take such a name: %v", err)
		}
		path := filepath.Join(dir, file)
		write := func(content string) {
			t.Helper()
			if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		// Each case leaves the project file as it needs it and returns the error that
		// names the directory or the file.
		cases := []struct {
			name  string
			named string // the path the error is about
			fail  func() error
		}{
			{"no project file above it", dir, func() error { _, err := Find(Env{}, dir); return err }},
			{"a key the file may not hold", path, func() error {
				write("project = \"p\"\nserver = \"https://collector.example\"\n")
				_, err := Find(Env{}, dir)
				return err
			}},
			{"a file that is not TOML", path, func() error { write("project = "); _, err := Find(Env{}, dir); return err }},
			{"a value of the wrong type", path, func() error { write("project = 1"); _, err := Find(Env{}, dir); return err }},
			{"a file that names no project", path, func() error { write(`claim_ttl = "8h"`); _, err := Find(Env{}, dir); return err }},
			{"a name that cannot be one", path, func() error { write(`project = "../etc"`); _, err := Find(Env{}, dir); return err }},
			{"a file over the limit", path, func() error {
				write("project = \"p\"\n" + strings.Repeat("#", MaxFileBytes))
				_, err := Find(Env{}, dir)
				return err
			}},
			{"a claim lifetime that does not parse", path, func() error {
				write("project = \"p\"\nclaim_ttl = \"soon\"\n")
				_, err := Load(env, dir, host)
				return err
			}},
			{"a link to nothing in place of the file", path, func() error {
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink("gone\n  try: this", path); err != nil {
					t.Skipf("no symbolic links here: %v", err)
				}
				defer write("")
				defer os.Remove(path)
				_, err := Find(Env{}, dir)
				return err
			}},
			{"a directory in place of the file", dir, func() error { _, err := ReadFile(dir); return err }},
			{"a file that is not there", filepath.Join(dir, "missing"), func() error {
				_, err := ReadFile(filepath.Join(dir, "missing"))
				return err
			}},
		}
		for _, c := range cases {
			err := c.fail()
			e, ok := err.(*api.Error)
			if !ok || len(e.Hints) == 0 {
				t.Errorf("%s in %q: error = %#v, want an error with a hint", c.name, odd, err)
				continue
			}
			if all := e.Message + strings.Join(e.Hints, ""); strings.ContainsAny(all, "\n\r\t") {
				t.Errorf("%s in %q: the error holds a line break or a tab:\n  message: %q\n  hints: %q", c.name, odd, e.Message, e.Hints)
			}
			if !strings.Contains(e.Message, strconv.Quote(c.named)) {
				t.Errorf("%s in %q: message %q should show the path as %s", c.name, odd, e.Message, strconv.Quote(c.named))
			}
		}
	}
}

// countingReader is a stream of zero bytes without end, as a device is, that counts
// what was taken from it.
type countingReader struct{ n int }

func (r *countingReader) Read(p []byte) (int, error) {
	clear(p)
	r.n += len(p)
	return len(p), nil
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

// abs spells a slash-separated absolute path the way this platform does: as it is where
// an absolute path begins with a slash, and on a drive where it begins with a drive
// letter. The tables below name every platform's directories, and run on each of them.
func abs(p string) string {
	if runtime.GOOS == "windows" {
		return `C:` + filepath.FromSlash(p)
	}
	return p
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
		{name: "the variable wins", goos: "darwin", env: Env{EnvDataDir: abs("/data/x"), "HOME": abs("/home/u")}, want: "/data/x"},
		{name: "the variable is tidied", goos: "linux", env: Env{EnvDataDir: abs("/data/x/../y/")}, want: "/data/y"},
		{name: "a relative variable is refused", goos: "linux", env: Env{EnvDataDir: "stores", "HOME": abs("/home/u")}, wantErr: true},
		{name: "a relative variable is refused, however it is written", goos: "darwin", env: Env{EnvDataDir: "./stores", "HOME": abs("/Users/u")}, wantErr: true},
		{name: "a relative variable is refused without a home directory too", goos: "linux", env: Env{EnvDataDir: "../stores"}, wantErr: true},
		{name: "a tilde that no shell expanded is a relative path", goos: "linux", env: Env{EnvDataDir: "~/stores", "HOME": abs("/home/u")}, wantErr: true},
		{name: "macOS", goos: "darwin", env: Env{"HOME": abs("/Users/u"), "XDG_DATA_HOME": abs("/xdg")}, want: "/Users/u/Library/Application Support/" + name},
		{name: "Linux with XDG_DATA_HOME", goos: "linux", env: Env{"HOME": abs("/home/u"), "XDG_DATA_HOME": abs("/xdg")}, want: "/xdg/" + name},
		{name: "Linux default", goos: "linux", env: Env{"HOME": abs("/home/u")}, want: "/home/u/.local/share/" + name},
		{name: "a relative XDG_DATA_HOME is ignored", goos: "linux", env: Env{"HOME": abs("/home/u"), "XDG_DATA_HOME": "rel"}, want: "/home/u/.local/share/" + name},
		{name: "XDG_DATA_HOME needs no HOME", goos: "linux", env: Env{"XDG_DATA_HOME": abs("/xdg")}, want: "/xdg/" + name},
		{name: "macOS without HOME", goos: "darwin", env: Env{}, wantErr: true},
		{name: "Linux without HOME", goos: "linux", env: Env{}, wantErr: true},
		// Windows: under the user's profile, in the place Linux uses, and never under
		// AppData (see defaultDataDir).
		{name: "Windows default", goos: "windows", env: Env{"USERPROFILE": abs("/Users/u")}, want: "/Users/u/.local/share/" + name},
		{name: "Windows takes the profile, whatever a shell made of HOME", goos: "windows", env: Env{"USERPROFILE": abs("/Users/u"), "HOME": abs("/h/u")}, want: "/Users/u/.local/share/" + name},
		{name: "Windows without a profile takes HOME", goos: "windows", env: Env{"HOME": abs("/h/u")}, want: "/h/u/.local/share/" + name},
		{name: "Windows does not read XDG_DATA_HOME", goos: "windows", env: Env{"USERPROFILE": abs("/Users/u"), "XDG_DATA_HOME": abs("/xdg")}, want: "/Users/u/.local/share/" + name},
		{name: "Windows with XDG_DATA_HOME alone has no home directory", goos: "windows", env: Env{"XDG_DATA_HOME": abs("/xdg")}, wantErr: true},
		{name: "Windows without a home directory", goos: "windows", env: Env{}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := DataDirOn(tt.goos, tt.env, abs("/work/dir"))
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
			if want := abs(tt.want); got != want {
				t.Errorf("DataDirOn = %q, want %q", got, want)
			}
		})
	}
}

// The message names the variable the platform takes the home directory from.
func TestNoHomeNamesTheVariable(t *testing.T) {
	for goos, want := range map[string]string{"linux": "HOME is not set", "darwin": "HOME is not set", "windows": "USERPROFILE is not set"} {
		_, err := DataDirOn(goos, Env{}, abs("/work"))
		if e := wantError(t, err, api.CodeUsage); !strings.Contains(e.Message, want) {
			t.Errorf("%s: message %q, want it to say %q", goos, e.Message, want)
		}
	}
	_, err := DataDirOn("windows", Env{"USERPROFILE": "profile"}, abs("/work"))
	if e := wantError(t, err, api.CodeUsage); !strings.Contains(e.Message, `USERPROFILE is "profile", a relative path`) {
		t.Errorf("a relative profile: message %q", e.Message)
	}
}

// One project has one store, wherever a command runs (DESIGN section 2): every clone,
// worktree and directory resolves to <data dir>/<project>. A relative path in the
// variable cannot keep that promise. Taken against the working directory it is another
// directory for every place a command runs in, so a command one directory further down
// finds an empty backlog, makes a store of its own there and says nothing; taken
// against the project's root it is still one per worktree. It is refused, in the
// spirit of Find: a session that silently wrote to the wrong backlog would be worse
// than one that stops.
func TestRelativeDataDirIsRefused(t *testing.T) {
	root := tree(t, map[string]string{
		brand.ProjectFile(): `project = "p-1"`,
		"sub/deeper/":       "",
	})
	dirs := []string{root, filepath.Join(root, "sub"), filepath.Join(root, "sub", "deeper")}
	host := Host{Name: "box"}
	env := Env{"HOME": abs("/home/u"), EnvActor: "ana", EnvActorKind: "person", EnvSession: "s-1"}
	with := func(extra Env) Env {
		e := Env{}
		for k, v := range env {
			e[k] = v
		}
		for k, v := range extra {
			e[k] = v
		}
		return e
	}

	for _, relative := range []string{"stores", "./stores", "../stores", "a/b", "~/stores"} {
		var first *api.Error
		for _, dir := range dirs {
			cfg, err := Load(with(Env{EnvDataDir: relative}), dir, host)
			e := wantError(t, err, api.CodeUsage)
			if cfg != nil {
				t.Errorf("%s=%q in %s: Load returned a configuration: %+v", EnvDataDir, relative, dir, *cfg)
			}
			if want := EnvDataDir + " is " + strconv.Quote(relative) + ", a relative path: "; !strings.HasPrefix(e.Message, want) {
				t.Errorf("message = %q, want it to start with %q", e.Message, want)
			}
			// What to do instead: an absolute path, or none, with where that leads.
			if len(e.Hints) != 2 || !strings.Contains(e.Hints[0], "set "+EnvDataDir+" to an absolute path") || !strings.Contains(e.Hints[1], "unset it") || !strings.Contains(e.Hints[1], abs("/home/u")+string(filepath.Separator)) {
				t.Errorf("hints = %q", e.Hints)
			}
			// The same answer wherever the command runs: nothing in it is the directory.
			if first == nil {
				first = e
			} else if e.Message != first.Message || !reflect.DeepEqual(e.Hints, first.Hints) {
				t.Errorf("in %s the refusal reads %q %q, in %s %q %q", dir, e.Message, e.Hints, dirs[0], first.Message, first.Hints)
			}
		}
		// A command that uses a server has no use for the directory, and is not
		// stopped by it: as when there is no home directory to put one in.
		cfg, err := Load(with(Env{EnvDataDir: relative, EnvServer: "http://127.0.0.1:7878"}), root, host)
		if err != nil || cfg.DataDir != "" {
			t.Errorf("%s=%q with a server: %+v, %v", EnvDataDir, relative, cfg, err)
		}
	}

	// An absolute path, or none, is one store for the project from every directory.
	for _, set := range []Env{{EnvDataDir: abs("/data")}, {}, {"XDG_DATA_HOME": abs("/xdg")}} {
		stores := map[string]bool{}
		for _, dir := range dirs {
			cfg, err := Load(with(set), dir, host)
			if err != nil {
				t.Fatal(err)
			}
			if cfg.Project != "p-1" || cfg.Root != root || !filepath.IsAbs(cfg.DataDir) {
				t.Fatalf("Load in %s = project %q, root %q, data directory %q", dir, cfg.Project, cfg.Root, cfg.DataDir)
			}
			stores[StorePath(cfg.DataDir, cfg.Project)] = true
		}
		if len(stores) != 1 {
			t.Errorf("with %v: one project, %d stores, depending on the directory a command runs in: %v", set, len(stores), stores)
		}
	}
}

// A relative HOME is the same thing by another door. With no variable for the data
// directory it is built from the home directory, so HOME=. or HOME=home would be a
// relative data directory after all: under whatever directory a command runs in,
// inside the working tree, one store to a directory. A home directory that is no
// absolute path is refused like one that is not set, in words that name it. (A
// relative XDG_DATA_HOME is ignored, as its specification says.)
func TestRelativeHomeIsRefused(t *testing.T) {
	for _, goos := range []string{"darwin", "linux"} {
		for _, home := range []string{".", "home", "./home", "../home", "~", "home\nerror: x"} {
			for _, env := range []Env{{"HOME": home}, {"HOME": home, "XDG_DATA_HOME": "share"}} {
				dir, err := DataDirOn(goos, env, "/work/repo/sub")
				e := wantError(t, err, api.CodeUsage)
				if dir != "" {
					t.Errorf("%s, %v: DataDirOn = %q with an error", goos, env, dir)
				}
				if want := "cannot place the data directory: HOME is " + strconv.Quote(home) + ", a relative path: "; !strings.HasPrefix(e.Message, want) {
					t.Errorf("%s, %v: message = %q, want it to start with %q", goos, env, e.Message, want)
				}
				// The ways out, the one that needs nothing else repaired first.
				if len(e.Hints) != 3 || !strings.Contains(e.Hints[0], "set "+EnvDataDir+" to an absolute path") ||
					!strings.Contains(e.Hints[1], "set HOME to the absolute path") || !strings.Contains(e.Hints[2], EnvServer) {
					t.Errorf("%s, %v: hints = %q", goos, env, e.Hints)
				}
				if all := e.Message + strings.Join(e.Hints, ""); strings.ContainsAny(all, "\n\r\t") {
					t.Errorf("%s, %v: the error holds a line break: %q %q", goos, env, e.Message, e.Hints)
				}
			}
		}
	}
	// Where the home directory is not needed, it is not looked at.
	for name, env := range map[string]Env{
		"the variable names the directory":  {"HOME": "home", EnvDataDir: abs("/data")},
		"XDG_DATA_HOME is an absolute path": {"HOME": "home", "XDG_DATA_HOME": abs("/xdg")},
	} {
		if dir, err := DataDirOn("linux", env, "/work"); err != nil || !filepath.IsAbs(dir) {
			t.Errorf("%s: DataDirOn = %q, %v", name, dir, err)
		}
	}
	// On macOS XDG_DATA_HOME is not read, so it does not stand in for a home directory.
	if _, err := DataDirOn("darwin", Env{"HOME": "home", "XDG_DATA_HOME": abs("/xdg")}, "/work"); err == nil {
		t.Error("darwin: a relative HOME was taken because XDG_DATA_HOME is set")
	}
	// Both variables wrong: the refusal is about the one that was asked for, and does
	// not offer to unset it as the way to a default that is no better.
	_, err := DataDirOn("linux", Env{"HOME": "home", EnvDataDir: "stores"}, "/work")
	if e := wantError(t, err, api.CodeUsage); !strings.HasPrefix(e.Message, EnvDataDir+" is ") || len(e.Hints) != 1 {
		t.Errorf("a relative %s and a relative HOME: %q %q", EnvDataDir, e.Message, e.Hints)
	}

	// The same through Load, as every command resolves its configuration: the same
	// refusal from every directory of the project, and no configuration.
	root := tree(t, map[string]string{
		brand.ProjectFile(): `project = "p-1"`,
		"sub/deeper/":       "",
	})
	host := Host{Name: "box"}
	env := Env{"HOME": "home", EnvActor: "ana", EnvActorKind: "person", EnvSession: "s-1"}
	var first *api.Error
	for _, dir := range []string{root, filepath.Join(root, "sub", "deeper")} {
		cfg, err := Load(env, dir, host)
		e := wantError(t, err, api.CodeUsage)
		if cfg != nil {
			t.Errorf("Load in %s returned a configuration: %+v", dir, *cfg)
		}
		if first == nil {
			first = e
		} else if e.Message != first.Message || !reflect.DeepEqual(e.Hints, first.Hints) {
			t.Errorf("in %s the refusal reads %q %q, in %s %q %q", dir, e.Message, e.Hints, root, first.Message, first.Hints)
		}
	}
	// A command that uses a server has no use for the directory and is not stopped.
	env[EnvServer] = "http://127.0.0.1:7878"
	if cfg, err := Load(env, root, host); err != nil || cfg.DataDir != "" {
		t.Errorf("a relative HOME with a server: %+v, %v", cfg, err)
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
	base := Env{"HOME": abs("/home/u"), EnvActor: "ana", EnvActorKind: "person", EnvSession: "s-1", EnvDataDir: abs("/data")}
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
			Project: "plain-0001", Root: filepath.Join(root, "plain"), File: filepath.Join(root, "plain", file), Dir: filepath.Join(root, "plain"),
			DataDir: abs("/data"), ClaimTTL: DefaultClaimTTL, Meta: api.Meta{Actor: "ana", Kind: "person", Session: "s-1"},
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
	env := Env{"HOME": abs("/home/ana"), "USER": "ana"}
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
	named := Env{"HOME": abs("/home/ana"), "USER": "ana", EnvProject: "shared-0001"}
	a, b := session(named, "bare/a"), session(named, "bare/b")
	if a != b {
		t.Errorf("without a project file the session depends on the directory: %s and %s", a, b)
	}
	elsewhere := Env{"HOME": abs("/home/ana"), "USER": "ana", EnvProject: "another-0002"}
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
