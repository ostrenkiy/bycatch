package rules

import (
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
)

func TestOriginSetting(t *testing.T) {
	const kind = "\n[kinds.task]\nis = \"work\"\nhome = \"buffer\"\n"
	for text, want := range map[string]string{
		"":                               OriginOff, // a file from before goes on as it was
		"[buffer]\nask_after = 1":        OriginOff,
		"[buffer]\norigin = \"lines\"":   OriginLines,
		"[buffer]\norigin = \" facts \"": OriginFacts,
		"[buffer]\norigin = \"off\"":     OriginOff,
	} {
		if r, err := Parse(text+kind, "rules"); err != nil || r.Origin != want {
			t.Errorf("%q: %+v, %v", text, r, err)
		}
	}
	_, err := Parse("[buffer]\norigin = \"all\""+kind, "rules")
	if err == nil || !strings.Contains(err.Error(), `origin = "all" under [buffer]`) || !strings.Contains(strings.Join(api.AsError(err).Hints, " "), `origin = "lines"`) {
		t.Errorf("a value nobody knows: %v", err)
	}
}
