package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/rules"
)

// changeCLI is a repository on the branch fix/login, whose code is on a host, with a setting for the
// comment on a change.
func changeCLI(t *testing.T, setting string) *testCLI {
	t.Helper()
	x := originCLI(t, `origin = "facts"`)
	config := "[remote \"origin\"]\n\turl = https://ana:hunter2@github.com/acme/shop.git\n"
	if err := os.WriteFile(filepath.Join(x.Dir, ".git", "config"), []byte(config), 0o644); err != nil {
		t.Fatal(err)
	}
	file := rules.Path(x.Dir)
	text, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	const usual = `left_behind = "off"`
	if !strings.Contains(string(text), usual) {
		t.Fatalf("the rules do not say %s:\n%s", usual, text)
	}
	if err := os.WriteFile(file, []byte(strings.Replace(string(text), usual, `left_behind = "`+setting+`"`, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	return x
}

const changeIssue = "https://github.com/acme/shop/issues/12"

func changePlace(t *testing.T, x *testCLI, id, title, where string) string {
	t.Helper()
	sortOK(t, x, "add", title, "--why", "seen on the way", "--kind", "task")
	return sortOK(t, x, "sort", id, "--placed", where, "--owner", "ana", "--done-when", "it is done")
}

func TestPrimeChangeSaysWhatTheReadersAreTold(t *testing.T) {
	x := changeCLI(t, "repository")
	if out := sortOK(t, x, "prime", "--change"); !strings.Contains(out, "write no comment") {
		t.Errorf("with nothing left behind:\n%s", out)
	}
	if out := changePlace(t, x, "B-1", "Wait between two tries", changeIssue); !strings.Contains(out, "prime --change") {
		t.Errorf("the sort does not say that the readers are to hear of it:\n%s", out)
	}
	if out := changePlace(t, x, "B-2", "Ask the bank about the fee", "https://linear.app/acme/issue/ENG-7"); strings.Contains(out, "prime --change") {
		t.Errorf("the sort wants the readers to hear of what they may not see:\n%s", out)
	}
	sortOK(t, x, "add", "Something of my own", "--why", "in private")

	out := sortOK(t, x, "prime", "--change")
	for _, want := range []string{changeIssue, "fix/login", behindMark() + "\n" + behindHead, "Never write a second", "1 note went where"} {
		if !strings.Contains(out, want) {
			t.Errorf("it does not say %q:\n%s", want, out)
		}
	}
	for _, not := range []string{"Wait between", "linear.app", "ENG-7", "bank", "Something of my own", "hunter2", "B-1"} {
		if strings.Contains(out, not) {
			t.Errorf("it says %q:\n%s", not, out)
		}
	}
	if n := strings.Count(out, "\n"); n > 24 {
		t.Errorf("it takes %d lines", n)
	}
	var read struct {
		Items []struct{ Address string }
		Mark  string
	}
	if err := json.Unmarshal([]byte(sortOK(t, x, "prime", "--change", "--json")), &read); err != nil || len(read.Items) != 1 || read.Items[0].Address != changeIssue || read.Mark != behindMark() {
		t.Errorf("as JSON: %+v, %v", read, err)
	}

	// The branch that changes go into has none of its own.
	if err := os.WriteFile(filepath.Join(x.Dir, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out := sortOK(t, x, "prime", "--change"); strings.Contains(out, changeIssue) || !strings.Contains(out, "nothing to write") {
		t.Errorf("on main:\n%s", out)
	}
}

func TestNothingIsSaidOnAChangeUntilSwitchedOn(t *testing.T) {
	x := changeCLI(t, "off")
	if out := changePlace(t, x, "B-1", "Wait between two tries", changeIssue); strings.Contains(out, "--change") {
		t.Errorf("the sort speaks of it:\n%s", out)
	}
	if out := sortOK(t, x, "prime", "--change"); strings.Contains(out, changeIssue) || !strings.Contains(out, "write nothing there") {
		t.Errorf("switched off:\n%s", out)
	}
	if r := x.run("prime", "--change", "--mine"); r.Code == 0 {
		t.Error("two lists were taken at once")
	}
}
