package cli

import (
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/homes"
	"github.com/ostrenkiy/bycatch/internal/project"
)

func TestHomesSaysWhereNotesGo(t *testing.T) {
	x := homesRepo(t, "")
	sortOK(t, x, "init", "--project", testProject)
	x.Env[project.EnvActorKind] = "agent"
	contains(t, "homes", sortOK(t, x, "homes"), "task, idea, decision, fact", "no home yet, so they stay in the inbox",
		"Ask the person: Where do your tasks and ideas live", "init --tasks HOME", "init --decisions HOME")

	sortOK(t, x, "init", "--tasks", homes.Example)
	out := sortOK(t, x, "homes")
	contains(t, "homes", out, "task, idea ", homes.Example, "decision, fact ", "Where do your decisions and facts live")
	if strings.Contains(out, "Where do your tasks") {
		t.Errorf("asks for what was said:\n%s", out)
	}
	if n := strings.Count(out, "\n"); n > 14 {
		t.Errorf("%d lines:\n%s", n, out)
	}
	x.Env[project.EnvActorKind] = "person"
	if out := sortOK(t, x, "homes"); strings.Contains(out, "Ask the person") {
		t.Errorf("a person is told what an agent does:\n%s", out)
	}
	var res homesResult
	oneJSON(t, sortOK(t, x, "homes", "--json"), &res)
	if res.Project != testProject || len(res.Homes) < 2 || res.Choose == "" {
		t.Errorf("--json: %+v", res)
	}
}

// Skills of v0.8 and before name the test and the advice.
func TestTheTestOfHomesIsGone(t *testing.T) {
	x := homesRepo(t, "")
	for _, args := range [][]string{{"--test"}, {"--test", "task"}, {"--with", "Linear"}, {"--seen", "https://a.test/1", "--read", "x", "--site", "y"}} {
		r := x.run(append([]string{"homes"}, args...)...)
		if r.Code != api.ExitUsage || !strings.Contains(r.Stderr, "is gone") || !strings.Contains(r.Stderr, "--tasks HOME") {
			t.Errorf("%v: exit %d\n%s", args, r.Code, r.Stderr)
		}
	}
}
