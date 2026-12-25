package bintest

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/brand"
)

// EnvBinary names a prebuilt binary to test instead of building one: for running the
// scenarios or the benchmark against a release build.
var EnvBinary = brand.Env("TEST_BIN")

var build struct {
	once sync.Once
	dir  string // temp directory holding the binary; empty when a prebuilt one is used
	path string
	err  error
}

// binDirPrefix starts the name of every temp directory a test process builds into. The
// process id follows it, so that a later run can tell a directory that is still in use
// from one a finished run left behind.
func binDirPrefix() string { return brand.Name + "-test-bin-" }

// Binary returns the path of the binary under test, building it on first use: once per
// test process, with `go build ./cmd/<name>` at the module root, into a temp directory.
func Binary(t testing.TB) string {
	t.Helper()
	build.once.Do(buildBinary)
	if build.err != nil {
		t.Fatalf("building the binary under test: %v", build.err)
	}
	return build.path
}

// Main runs a package's tests and then removes the binary built for them. Use it as
//
//	func TestMain(m *testing.M) { bintest.Main(m) }
//
// in a package that uses the harness. Without it the binary is still removed, by the
// next test process that builds one.
func Main(m *testing.M) {
	code := m.Run()
	Cleanup()
	os.Exit(code)
}

// Cleanup removes the binary built by this process. The build runs once per process,
// so nothing can use the harness afterwards: call it last, as Main does.
func Cleanup() {
	if build.dir != "" {
		os.RemoveAll(build.dir)
	}
}

func buildBinary() {
	if prebuilt := os.Getenv(EnvBinary); prebuilt != "" {
		abs, err := filepath.Abs(prebuilt)
		if err == nil {
			_, err = os.Stat(abs)
		}
		if err != nil {
			build.err = fmt.Errorf("%s=%s: %w", EnvBinary, prebuilt, err)
			return
		}
		build.path = abs
		return
	}

	root, err := moduleRoot()
	if err != nil {
		build.err = err
		return
	}
	sweepStale()
	dir, err := os.MkdirTemp("", binDirPrefix()+strconv.Itoa(os.Getpid())+"-")
	if err != nil {
		build.err = err
		return
	}
	out := filepath.Join(dir, brand.Name+exeSuffix)
	cmd := exec.Command("go", "build", "-o", out, "./cmd/"+brand.Name)
	cmd.Dir = root
	// As released: no CGO. And no network: a module missing from the cache should fail
	// here, loudly, not be fetched in the middle of a test run.
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOPROXY=off")
	if output, err := cmd.CombinedOutput(); err != nil {
		os.RemoveAll(dir)
		build.err = fmt.Errorf("go build ./cmd/%s in %s: %w\n%s", brand.Name, root, err, output)
		return
	}
	build.dir, build.path = dir, out
}

// moduleRoot finds the directory of go.mod above the test's working directory, which
// for `go test` is the directory of the package under test.
func moduleRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("go.mod not found above the test's working directory")
		}
		dir = parent
	}
}

// sweepStale removes build directories left by test processes that are gone: a test
// binary that is killed, or a package that does not call Main, leaves its directory
// behind, and each holds a whole binary.
func sweepStale() {
	entries, err := os.ReadDir(os.TempDir())
	if err != nil {
		return
	}
	for _, e := range entries {
		rest, ok := strings.CutPrefix(e.Name(), binDirPrefix())
		if !ok || !e.IsDir() {
			continue
		}
		pidText, _, _ := strings.Cut(rest, "-")
		pid, err := strconv.Atoi(pidText)
		if err != nil || pid <= 0 || pid == os.Getpid() || processAlive(pid) {
			continue
		}
		os.RemoveAll(filepath.Join(os.TempDir(), e.Name()))
	}
}
