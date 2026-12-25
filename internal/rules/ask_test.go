package rules_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/rules"
	"github.com/ostrenkiy/bycatch/internal/rules/rulestest"
)

func TestSetAskFirst(t *testing.T) {
	for _, text := range []string{rulestest.Chosen(), strings.ReplaceAll(rulestest.Chosen(), "\n", "\r\n")} {
		set := func(from string, kinds ...string) string {
			t.Helper()
			out, err := rules.SetAskFirst(from, "f", kinds)
			if err != nil {
				t.Fatal(err)
			}
			r, err := rules.Parse(out, "f")
			if err != nil || len(r.AsksFirst()) != len(kinds) || len(kinds) > 0 && !reflect.DeepEqual(r.AsksFirst(), kinds) {
				t.Fatalf("asks first about %v (%v), want %v", r.AsksFirst(), err, kinds)
			}
			return out
		}
		on := set(text, "task", "idea")
		if set(on, "task", "idea") != on {
			t.Error("the same setting changed the file")
		}
		if off := set(set(on, "idea", "rule")); off != text {
			t.Error("taking it out does not give the file back")
		}
	}
	for text, says := range map[string]string{
		"[kinds.question]\nhome = \"buffer\"\nask_first = true\n": "waits for a person anyway",
		"[kinds.rule]\nhome = \"agent\"\nask_first = \"yes\"\n":   "is not valid TOML",
	} {
		if _, err := rules.Parse(text, "f"); err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("%q: %v, want %q", text, err, says)
		}
	}
	// A kind written in one line has no table to put it into.
	if _, err := rules.SetAskFirst("kinds.rule = { home = \"agent\" }\n", "f", []string{"rule"}); err == nil || !strings.Contains(err.Error(), "nothing was changed") {
		t.Errorf("an inline table: %v", err)
	}
}

func TestParseAskFirst(t *testing.T) {
	r, err := rules.Parse(rulestest.Chosen(), "f")
	if err != nil {
		t.Fatal(err)
	}
	for in, want := range map[string]int{"task, Idea,task": 2, "none": 0, "ALL": len(r.Kinds) - 1} {
		if got, err := r.ParseAskFirst(in); err != nil || got == nil || len(got) != want {
			t.Errorf("%q: %v, %v", in, got, err)
		}
	}
	for _, in := range []string{"", "bug", "question", "task,,idea"} {
		if got, err := r.ParseAskFirst(in); err == nil {
			t.Errorf("%q is taken for %v", in, got)
		}
	}
}
