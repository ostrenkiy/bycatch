package run

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// The test program is its own Codex: started under that name it plays the app server.
func TestMain(m *testing.M) {
	if play := os.Getenv("RUN_TEST_CODEX"); play != "" && len(os.Args) == 2 && os.Args[1] == "app-server" {
		playCodex(play)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func playCodex(play string) {
	in := bufio.NewScanner(os.Stdin)
	for in.Scan() {
		switch line := in.Text(); {
		case play == "silent":
		case strings.Contains(line, `"initialize"`):
			fmt.Println(`{"id":1,"result":{"userAgent":"x"}}`)
			fmt.Println(`{"method":"configWarning","params":{"summary":"` + strings.Repeat("long ", 30000) + `"}}`)
		case strings.Contains(line, `"hooks/list"`) && play == "old":
			fmt.Println(`{"id":2,"error":{"code":-32600,"message":"unknown variant"}}`)
		case strings.Contains(line, `"hooks/list"`):
			fmt.Printf(`{"id":2,"result":{"asked":%s}}`+"\n", line)
		}
	}
}

func TestCodexHooks(t *testing.T) {
	defer func(look func() []string) { lookInApp = look }(lookInApp)
	lookInApp = func() []string { return nil }
	t.Setenv("CODEX_HOME", t.TempDir())
	dir := t.TempDir()
	name := "codex"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	from, err := os.Open(self)
	if err != nil {
		t.Fatal(err)
	}
	defer from.Close()
	to, err := os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_WRONLY, 0o755)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(to, from); err != nil {
		t.Fatal(err)
	}
	to.Close()
	t.Setenv("PATH", dir)

	t.Setenv("RUN_TEST_CODEX", "new")
	got, err := CodexHooks(t.Context(), `/a "b"`)
	if err != nil || !strings.Contains(string(got), `"cwds":["/a \"b\""]`) {
		t.Errorf("%s, %v", got, err)
	}
	t.Setenv("RUN_TEST_CODEX", "old")
	if got, err := CodexHooks(t.Context(), "/a"); err == nil {
		t.Errorf("a Codex that doesn't know the question: %s", got)
	}
	t.Setenv("RUN_TEST_CODEX", "silent")
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	began := time.Now()
	if got, err := CodexHooks(ctx, "/a"); err == nil || time.Since(began) > 5*time.Second {
		t.Errorf("one that says nothing: %s after %s", got, time.Since(began))
	}
	t.Setenv("PATH", t.TempDir())
	if _, err := CodexHooks(t.Context(), "/a"); err == nil {
		t.Error("no Codex, and no error")
	}
}
