package scenario

// What the core can reach, read off the import graph.
//
// SPEC, "Done when" 8: "The core makes no network calls and no model calls. Only `serve`
// and `digest --push` touch the network." SPEC, "Design stance": "Deterministic, no model
// calls. … That keeps it cheap, testable and free of API keys." DESIGN section 1:
// "`api`, `store`, `rank`, `core` do not import `net/http` or `net`. Only `server`,
// `client` (HTTP) and the digest push in `cli` touch the network."
//
// A program calls the network through package net and calls a model through an HTTP
// client or a child process. So the proof is about three packages of the standard
// library: net, net/http and os/exec. The go tool says who imports what.
//
// The loop (docs/slice-one-plan.md) keeps both rules and changes one sentence. The
// handoff's "Done when" 7: "Bycatch makes no model calls." The plan: "`gh` and not the API.
// No credentials in `bycatch` … This reverses a v1 rule, 'nothing that ships starts a
// process', for one package." So one package of the binary may import os/exec, the
// runner of the programs that homes work through (`gh`); the buffer, the rules, the loop, the
// home contract and the Markdown adapter are held to what the core is held to.

import (
	"bytes"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/home"
	"github.com/ostrenkiy/bycatch/internal/homes"
)

// importsCore are the packages that hold the backlog's logic and everything it rests on:
// the operations, the store, the ranker, the seeding of test stores, the installer, the
// project configuration and the contract. None of them may reach the network or start a
// process.
var importsCore = []string{
	"internal/core", "internal/store", "internal/rank", "internal/seed", "internal/setup", "internal/project", "internal/api",
	// The health check: "The check itself makes no model calls and no network calls."
	"internal/health", "internal/health/backlogmd", "internal/health/beads", "internal/health/ownstore",
	// The loop: the buffer of leftovers, the rules file, the operations, the contract
	// for homes and the home that is a Markdown file. None of them starts a process;
	// the one home that does is not among them.
	"internal/buffer", "internal/inbox", "internal/rules", "internal/loop", "internal/home", "internal/home/markdown", "internal/home/watch",
	// What a project uses is read from its files, and nobody is asked.
	"internal/advise",
	// The list of homes with its adapters. One that works through a program is handed the
	// means to run it, and has none of its own.
	"internal/homes", "internal/home/github",
	// The look back reads the records of sessions on this computer, and what it reads is private.
	"internal/record", "internal/secret", "internal/lookback",
	// The accounts of a server for several people. The pages on top of them serve http.
	"internal/account",
	// The picture of a week: made on the computer, and sent nowhere.
	"internal/picture",
}

// importsDriver is the SQLite driver. DESIGN section 1: "Third-party modules:
// `modernc.org/sqlite` (driver)". SPEC, "Storage": "Use a pure-Go SQLite driver".
const importsDriver = "modernc.org/sqlite"

// importsNetworkFiles are the only files of this module, tests aside, that import net or
// net/http: the server, the sign-in for one with accounts, the HTTP client, and the digest command for its push; and, no
// part of the binary, the embeddings ranker of the corpus tools, which asks a local
// model server for vectors when the duplicate benchmark compares rankers.
var importsNetworkFiles = []string{
	"corpus/embed/embed.go",           // research only: the binary links nothing under corpus/
	"deploy/hosted/storage/main.go",   // no part of the binary: whoever runs the hosted service sets up its storage with it
	"deploy/hosted/storage/try.go",    // the same
	"internal/account/web/apps.go",    // sign-in for a server with accounts: lets chat apps in
	"internal/account/web/github.go",  // sign-in for a server with accounts: asks GitHub who it is
	"internal/account/web/pages.go",   // the same, its pages
	"internal/account/web/web.go",     // the same
	"internal/cli/cmd_digest.go",      // `digest --push` posts to the webhook
	"internal/client/connect.go",      // `login` and `logout`
	"internal/client/http.go",         // the client side of `serve`
	"internal/connector/connector.go", // what a chat app may do on a server with accounts
	"internal/limit/limit.go",         // which address a request to a server comes from
	"internal/service/apps.go",        // who may use the connector
	"internal/service/service.go",     // `serve --accounts`, which leads a key to its space
	"internal/server/run.go",          // `serve`
	"internal/server/server.go",       // `serve`
	"internal/server/update.go",       // `serve`, the address by which a release asks for an update
}

// importsProcessDirs are the only directories of this module with files, tests aside,
// that import os/exec: the test harness, which builds the binary and runs it; the
// corpus runner, a program of its own that clones public repositories with git and is
// no part of the binary; and the runner, the one package of the binary that starts a
// process: the program that a home declares in the list of homes. `release` packs the
// downloads: it starts the go tool and is no part of the binary either.
var importsProcessDirs = []string{"corpus/run", "deploy/hosted/storage", "internal/home/run", "internal/bintest", "release"}

// importsProcessShipped is the one of them that is part of the binary.
const importsProcessShipped = "internal/home/run"

// importsGo runs the go tool in a directory of the module, the way the harness builds
// the binary: without cgo, as released, and without the network. An empty dir is the
// test's own directory.
func importsGo(t *testing.T, dir string, env []string, args ...string) string {
	t.Helper()
	tool, err := exec.LookPath("go")
	if err != nil {
		t.Skip("the go tool is not on PATH: the import graph cannot be read without it")
	}
	cmd := exec.Command(tool, args...)
	cmd.Dir = dir
	cmd.Env = append(append(os.Environ(), "CGO_ENABLED=0", "GOPROXY=off"), env...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("go %s: %v\n%s", strings.Join(args, " "), err, stderr.String())
	}
	return stdout.String()
}

// importsModule asks the go tool for the module's path and its root directory.
func importsModule(t *testing.T) (module, root string) {
	t.Helper()
	fields := strings.SplitN(strings.TrimSpace(importsGo(t, "", nil, "list", "-m", "-f", "{{.Path}}\t{{.Dir}}")), "\t", 2)
	if len(fields) != 2 || fields[0] == "" || fields[1] == "" {
		t.Fatalf("go list -m names no module and directory: %q", fields)
	}
	return fields[0], fields[1]
}

// importsGraph is who imports what, for one platform: every package of this module and
// everything those packages depend on.
type importsGraph struct {
	module  string              // the module path
	imports map[string][]string // package → the packages it imports
}

func importsRead(t *testing.T, goos, goarch string) importsGraph {
	t.Helper()
	module, root := importsModule(t)
	g := importsGraph{module: module, imports: map[string][]string{}}
	out := importsGo(t, root, []string{"GOOS=" + goos, "GOARCH=" + goarch},
		"list", "-deps", "-f", `{{.ImportPath}}{{range .Imports}} {{.}}{{end}}`, "./...", importsDriver)
	for _, line := range strings.Split(out, "\n") {
		if fields := strings.Fields(line); len(fields) > 0 {
			g.imports[fields[0]] = fields[1:]
		}
	}
	if len(g.imports) < 50 {
		t.Fatalf("go list -deps gave %d packages for %s/%s; that cannot be the whole graph", len(g.imports), goos, goarch)
	}
	return g
}

// closure is a package and everything it depends on, directly or indirectly.
func (g importsGraph) closure(pkg string) map[string]bool {
	seen := map[string]bool{}
	var walk func(string)
	walk = func(p string) {
		if seen[p] {
			return
		}
		seen[p] = true
		for _, dep := range g.imports[p] {
			walk(dep)
		}
	}
	walk(pkg)
	return seen
}

// path is one chain of imports that leads from a package to another, for the message.
func (g importsGraph) path(from, to string) string {
	prev := map[string]string{from: ""}
	queue := []string{from}
	for len(queue) > 0 && prev[to] == "" && to != from {
		p := queue[0]
		queue = queue[1:]
		for _, dep := range g.imports[p] {
			if _, seen := prev[dep]; !seen {
				prev[dep] = p
				queue = append(queue, dep)
			}
		}
	}
	var chain []string
	for p := to; p != ""; p = prev[p] {
		chain = append(chain, p)
	}
	slices.Reverse(chain)
	return strings.Join(chain, " → ")
}

func (g importsGraph) own(pkg string) bool {
	return pkg == g.module || strings.HasPrefix(pkg, g.module+"/")
}

// TestImportsCoreReachesNoNetworkAndNoProcess: SPEC "Done when" 8, "The core makes no
// network calls and no model calls."
//
// For each package of the core, on each platform the binary is built for:
//
//   - net/http is nowhere among what it depends on, directly or indirectly: no HTTP
//     client is linked in at all;
//   - no package of this module among what it depends on imports net, net/http or os/exec;
//   - whatever else imports net or os/exec belongs to the SQLite driver. The pure-Go
//     driver that SPEC and DESIGN prescribe carries a translated C library, which
//     imports os/exec, and a UUID package, which imports net. The store's code calls
//     neither. Outside the driver, and in a core package that does not use the store,
//     there is none.
func TestImportsCoreReachesNoNetworkAndNoProcess(t *testing.T) {
	for _, platform := range [][2]string{{"linux", "amd64"}, {"linux", "arm64"}, {"darwin", "amd64"}, {"darwin", "arm64"}, {"windows", "amd64"}} {
		goos, goarch := platform[0], platform[1]
		t.Run(goos+"_"+goarch, func(t *testing.T) {
			g := importsRead(t, goos, goarch)
			driver := g.closure(importsDriver)
			if len(driver) < 2 {
				t.Fatalf("%s is not in the import graph", importsDriver)
			}
			luggage := map[string][]string{} // what the driver brings along, and for whom
			for _, short := range importsCore {
				pkg := g.module + "/" + short
				if _, ok := g.imports[pkg]; !ok {
					t.Errorf("%s is not a package of this module any more; the list of core packages needs it or its successor", short)
					continue
				}
				deps := g.closure(pkg)
				if deps["net/http"] {
					// One line says it; everything under net/http would only repeat it.
					t.Errorf("%s depends on net/http: %s", short, g.path(pkg, "net/http"))
					continue
				}
				usesDriver := deps[importsDriver]
				for dep := range deps {
					for _, forbidden := range []string{"net", "os/exec"} {
						if !slices.Contains(g.imports[dep], forbidden) {
							continue
						}
						switch {
						case g.own(dep):
							t.Errorf("%s reaches %s through this module's own %s: %s → %s", short, forbidden, dep, g.path(pkg, dep), forbidden)
						case !driver[dep]:
							t.Errorf("%s reaches %s through %s, which is no part of the SQLite driver: %s → %s", short, forbidden, dep, g.path(pkg, dep), forbidden)
						case !usesDriver:
							t.Errorf("%s reaches %s without using the store: %s → %s", short, forbidden, g.path(pkg, dep), forbidden)
						default:
							// The driver's own luggage: not hidden, said below.
							chain := g.path(importsDriver, dep) + " → " + forbidden
							luggage[chain] = append(luggage[chain], short)
						}
					}
				}
			}
			for _, chain := range slices.Sorted(maps.Keys(luggage)) {
				t.Logf("linked only as part of the SQLite driver, into %s: %s", strings.Join(luggage[chain], ", "), chain)
			}
		})
	}
}

// TestImportsOnlyServeAndDigestPushTouchTheNetwork: SPEC "Done when" 8, "Only `serve` and
// `digest --push` touch the network."
//
// Every Go file of the module that is not a test is read, whatever platform it is for,
// and the files that import net or anything under it are named: the server, the HTTP
// client and the digest command, and no other. (net/url and net/netip only parse
// addresses; they open nothing.) The same for os/exec: of what ships, only the
// runner of the homes' programs imports it, and only the command line reaches that, so
// nothing else can start a process and nothing calls out to a model through one.
func TestImportsOnlyServeAndDigestPushTouchTheNetwork(t *testing.T) {
	_, root := importsModule(t)
	dirs := strings.Split(strings.TrimSpace(importsGo(t, root, nil, "list", "-f", "{{.Dir}}", "./...")), "\n")
	if len(dirs) < 10 {
		t.Fatalf("go list ./... gave %d packages; that cannot be the whole module", len(dirs))
	}

	var network, process []string
	files := 0
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
				continue
			}
			file := filepath.Join(dir, e.Name())
			parsed, err := parser.ParseFile(token.NewFileSet(), file, nil, parser.ImportsOnly)
			if err != nil {
				t.Fatal(err)
			}
			files++
			rel, err := filepath.Rel(root, file)
			if err != nil {
				t.Fatal(err)
			}
			rel = filepath.ToSlash(rel)
			for _, imp := range parsed.Imports {
				path, err := strconv.Unquote(imp.Path.Value)
				if err != nil {
					t.Fatal(err)
				}
				switch {
				case path == "net/url" || path == "net/netip":
				case path == "net" || strings.HasPrefix(path, "net/"):
					if !slices.Contains(network, rel) {
						network = append(network, rel)
					}
				case path == "os/exec":
					if pkg := filepath.ToSlash(filepath.Dir(rel)); !slices.Contains(process, pkg) {
						process = append(process, pkg)
					}
				}
			}
		}
	}
	sort.Strings(network)
	sort.Strings(process)
	t.Logf("%d Go files that are not tests; importing net or net/http: %q; packages importing os/exec: %q", files, network, process)

	for _, file := range network {
		if !slices.Contains(importsNetworkFiles, file) {
			t.Errorf("%s imports the network. Only the server, the HTTP client and the digest push may: %q", file, importsNetworkFiles)
		}
	}
	for _, file := range importsNetworkFiles {
		if !slices.Contains(network, file) {
			t.Errorf("%s no longer imports the network; the list in this test names it as one of the few files that do", file)
		}
	}
	for _, dir := range process {
		if !slices.Contains(importsProcessDirs, dir) {
			t.Errorf("%s imports os/exec. Of what ships, only the runner of the homes' programs starts a process: %q", dir, importsProcessDirs)
		}
	}
	for _, dir := range importsProcessDirs {
		if !slices.Contains(process, dir) {
			t.Errorf("%s no longer imports os/exec; the list in this test names it as one of the few that do", dir)
		}
	}

	// The package that starts a process is reached by the command line and by nothing
	// else of this module: no other package can start anything.
	module, _ := importsModule(t)
	shipped := module + "/" + importsProcessShipped
	users := importsGo(t, root, nil, "list", "-f", `{{.ImportPath}}{{range .Imports}} {{.}}{{end}}`, "./...")
	for _, line := range strings.Split(users, "\n") {
		fields := strings.Fields(line)
		if len(fields) > 1 && slices.Contains(fields[1:], shipped) && fields[0] != module+"/internal/cli" {
			t.Errorf("%s imports %s; only the command line may", fields[0], shipped)
		}
	}
	// And the harness, which also starts processes, is no part of the binary.
	for _, dep := range strings.Fields(importsGo(t, root, nil, "list", "-deps", "./cmd/"+filepath.Base(module))) {
		if dep == module+"/internal/bintest" {
			t.Errorf("the binary depends on %s; the test harness does not ship", dep)
		}
	}

	// The corpus tools may start git and ask a model server because they do not ship:
	// the binary depends on none of them.
	for _, dep := range strings.Fields(importsGo(t, root, nil, "list", "-deps", "./cmd/bycatch")) {
		if strings.HasPrefix(dep, module+"/corpus/") {
			t.Errorf("the binary depends on %s; nothing under corpus/ may ship", dep)
		}
	}
}

// TestImportsFollowTheListOfHomes: an adapter that does not say so in the list opens no
// connection of its own, and none starts a process: the one it declares is run for it.
func TestImportsFollowTheListOfHomes(t *testing.T) {
	g := importsRead(t, "linux", "amd64")
	for _, a := range homes.Adapters() {
		pkg := reflect.TypeOf(a.New(home.Place{Root: t.TempDir()})).Elem().PkgPath()
		if _, ok := g.imports[pkg]; !ok {
			t.Errorf("the home %s is made by %s, which is not in the graph", a.Key, pkg)
			continue
		}
		deps := g.closure(pkg)
		if deps["os/exec"] {
			t.Errorf("the home %s can start a process: %s", a.Key, g.path(pkg, "os/exec"))
		}
		if deps["net"] && !a.Network {
			t.Errorf("the home %s reaches the network, and its entry does not say so: %s", a.Key, g.path(pkg, "net"))
		}
	}
}
