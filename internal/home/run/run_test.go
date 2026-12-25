package run

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/home"
)

// The test binary is the program that is run.
func TestMain(m *testing.M) {
	switch os.Getenv("RUN_TEST_AS") {
	case "":
		os.Exit(m.Run())
	case "slow":
		time.Sleep(20 * time.Second)
	}
	dir, _ := os.Getwd()
	in, _ := os.ReadFile(os.Getenv("RUN_TEST_IN"))
	os.Stdout.WriteString(strings.Join(os.Args[1:], "|") + "|" + dir + string(in))
	os.Stderr.WriteString("said")
	os.Exit(3)
}

func TestARunnerRunsItsOneProgram(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	r := For(self)
	got, err := r.Run(context.Background(), home.Call{Program: self, Args: []string{"a b", "$HOME"}, Dir: dir, Env: []string{"RUN_TEST_AS=it"}})
	if err != nil || got.Exit != 3 || got.Stderr != "said" || !strings.HasPrefix(got.Stdout, "a b|$HOME|") {
		t.Errorf("%+v, %v", got, err)
	}
	// Any other program is refused, though it is there: the list says what a home may start.
	if !r.Has(self) || r.Has("go") {
		t.Errorf("Has: its own %v, another %v", r.Has(self), r.Has("go"))
	}
	if got, err := r.Run(context.Background(), home.Call{Program: "go", Args: []string{"version"}}); err == nil {
		t.Errorf("another program ran: %+v", got)
	}
	if got, err := For("").Run(context.Background(), home.Call{}); err == nil {
		t.Errorf("a runner for nothing ran: %+v", got)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	began := time.Now()
	got, err = r.Run(ctx, home.Call{Program: self, Env: []string{"RUN_TEST_AS=slow"}})
	if err == nil && got.Exit == 0 || time.Since(began) > 10*time.Second {
		t.Errorf("a program that hangs: %+v, %v after %v", got, err, time.Since(began))
	}
}
