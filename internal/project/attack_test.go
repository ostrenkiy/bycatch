package project

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ostrenkiy/tq/internal/api"
	"github.com/ostrenkiy/tq/internal/brand"
)

// The tests in this file are an attacker's: each one states a rule of DESIGN sections
// 2 and 8 that the package does not hold yet, and FAILS BY DESIGN until it does. They
// are here for the next engineer to watch fail, fix, and fold into the lasting tests.

// Rule 2: one project has one store, <data dir>/<project>, wherever a command runs,
// and the data directory lies outside every working tree. A relative TQ_DATA_DIR is
// refused for exactly that reason (TestRelativeDataDirIsRefused): it would be another
// directory, and another store, for every directory a command runs in.
//
// A relative HOME is the same thing by another door. With no TQ_DATA_DIR the data
// directory is built from HOME as it stands, so HOME=. or HOME=home gives a relative
// data directory, which the local client then makes under whatever directory the
// command runs in: inside the working tree, one store per directory, and not a word.
// (On Linux a relative XDG_DATA_HOME is ignored already; HOME is not looked at.)
func TestAttackRelativeHomeGivesAStorePerDirectory(t *testing.T) {
	for _, goos := range []string{"darwin", "linux"} {
		for _, home := range []string{".", "home", "./home", "../home", "~"} {
			t.Run(goos+" HOME="+home, func(t *testing.T) {
				env := Env{"HOME": home}
				dir, err := DataDirOn(goos, env, "/work/repo/sub")
				if err == nil && !filepath.IsAbs(dir) {
					t.Errorf("DataDirOn = %q: a relative data directory, so the store of project p is %q under every directory a command runs in",
						dir, StorePath(dir, "p"))
				}
				if err != nil {
					// Refusing is the answer TQ_DATA_DIR gets; it has to read like one.
					wantError(t, err, api.CodeUsage)
				}
			})
		}
	}

	// The same through Load, as every command resolves its configuration: from two
	// directories of one project the store has to be one and the same path.
	root := tree(t, map[string]string{
		brand.ProjectFile(): `project = "p-1"`,
		"sub/deeper/":       "",
	})
	host := Host{Name: "box"}
	env := Env{"HOME": "home", EnvActor: "ana", EnvActorKind: "person", EnvSession: "s-1"}
	for _, dir := range []string{root, filepath.Join(root, "sub", "deeper")} {
		cfg, err := Load(env, dir, host)
		if err != nil {
			wantError(t, err, api.CodeUsage)
			continue
		}
		if !filepath.IsAbs(cfg.DataDir) {
			t.Errorf("Load in %s: DataDir = %q, relative: a command run there keeps its store in %s",
				dir, cfg.DataDir, filepath.Join(dir, StorePath(cfg.DataDir, cfg.Project)))
		}
	}
}

// Section 2: "Nothing ever falls back to a default backlog", and find.go says of
// whatever stands under the project file's name: "It is refused, never skipped: the
// search does not go on to a file further up as if this one were not there."
//
// A link under that name whose target is missing is skipped. os.Stat follows the link
// and answers "does not exist", which nearestFile takes for no file at all, so the
// search walks on to the project file of a directory further up and the command works
// on that backlog without a word. The hint of nearestFile's own error even names this
// case ("a link that leads nowhere for instance"), but that error is never raised for
// it. A checkout whose project file is a link into a part that is not there (a
// submodule that was not fetched, a sparse checkout) inside a larger repository with a
// backlog of its own is how one gets here.
func TestAttackProjectFileLinkThatLeadsNowhereIsWalkedPast(t *testing.T) {
	root := tree(t, map[string]string{
		brand.ProjectFile(): `project = "outer-1"`,
		"inner/deep/":       "",
	})
	link := filepath.Join(root, "inner", brand.ProjectFile())
	if err := os.Symlink(filepath.Join("..", "shared", brand.ProjectFile()), link); err != nil {
		t.Skipf("no symbolic links here: %v", err)
	}

	for _, dir := range []string{filepath.Join(root, "inner"), filepath.Join(root, "inner", "deep")} {
		loc, err := Find(Env{}, dir)
		if err == nil {
			t.Errorf("Find in %s: project %q from %s; the link %s, whose target is missing, was walked past as if nothing were there",
				dir, loc.Project, loc.File, link)
			continue
		}
		// Whatever the class, the error has to be about the link, not "no backlog".
		e, ok := err.(*api.Error)
		if !ok || len(e.Hints) == 0 || !strings.Contains(e.Message, link) {
			t.Errorf("Find in %s: %v; the error should name %s and say what to do about it", dir, err, link)
		}
	}

	// Without a project file further up the command does stop, but with a false
	// account of where it looked: "none has one".
	alone := tree(t, map[string]string{"inner/": ""})
	link = filepath.Join(alone, "inner", brand.ProjectFile())
	if err := os.Symlink("missing.toml", link); err != nil {
		t.Skipf("no symbolic links here: %v", err)
	}
	_, err := Find(Env{}, filepath.Join(alone, "inner"))
	if err == nil {
		t.Fatal("Find found a project in a directory that has only a link to nothing")
	}
	if e, ok := err.(*api.Error); !ok || !strings.Contains(e.Message+strings.Join(e.Hints, "\n"), link) || strings.Contains(strings.Join(e.Hints, "\n"), "none has one") {
		t.Errorf("the error does not mention the link %s, and says that no directory has a project file:\n  %v\n  %q", link, err, api.AsError(err).Hints)
	}
}

// Section 8 and the reasoning of CheckToken and of the empty port: a setting that can
// never work is refused where the configuration is resolved, as a usage error that
// names the variable. It is not found out from a request that fails, because that
// failure reads as a server that is down: retryable, which an agent takes as "try
// again".
//
// A port above 65535 is such a setting. Load takes http://127.0.0.1:99999, CheckServer
// passes it, and the first request fails with "dial tcp: address 99999: invalid port"
// as an unavailable server (see the client's attack test for that half).
func TestAttackPortThatNoMachineHasIsTakenAsAnAddress(t *testing.T) {
	root := tree(t, map[string]string{brand.ProjectFile(): `project = "p-1"`})
	for _, server := range []string{
		"http://127.0.0.1:65536",
		"http://127.0.0.1:99999",
		"http://localhost:78780",
		"https://backlog.example:443443",
		"http://[::1]:100000/team",
	} {
		t.Run(server, func(t *testing.T) {
			if cleaned, err := CleanServerURL(server, EnvServer); err == nil {
				t.Errorf("CleanServerURL takes %q (as %q): no machine has that port", server, cleaned)
			} else {
				wantError(t, err, api.CodeUsage)
			}
			if err := CheckServer(server, false, EnvServer); err == nil {
				t.Errorf("CheckServer passes %q", server)
			}
			env := Env{EnvServer: server, EnvActor: "ana", EnvActorKind: "person", EnvSession: "s-1", "HOME": "/home/u"}
			cfg, err := Load(env, root, Host{Name: "box"})
			if err == nil {
				t.Fatalf("Load takes %s=%q and hands on the server %q; the first request will fail as a server that is down", EnvServer, server, cfg.Server)
			}
			e := wantError(t, err, api.CodeUsage)
			if !strings.Contains(e.Message, EnvServer) || !strings.Contains(e.Message, "port") {
				t.Errorf("message %q should name %s and the port", e.Message, EnvServer)
			}
		})
	}
	// The largest port there is stays an address.
	if _, err := CleanServerURL("http://127.0.0.1:65535", EnvServer); err != nil {
		t.Errorf("http://127.0.0.1:65535: %v", err)
	}
}
