package rules

import (
	"reflect"
	"regexp"
	"strings"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
)

// The words for every kind that goes somewhere, and for none.
const (
	askAll  = "all"
	askNone = "none"
)

// ParseAskFirst reads the kinds that a person wants to be asked about, separated by commas.
func (r *Rules) ParseAskFirst(answer string) ([]string, *api.Error) {
	out := []string{}
	switch s := strings.ToLower(strings.TrimSpace(answer)); s {
	case "":
		return nil, api.Errorf(api.CodeUsage, "--ask-first is empty").Hint("name kinds, as in --ask-first task,idea, or say %s or %s", askAll, askNone)
	case askNone:
		return out, nil
	case askAll:
		for _, k := range r.Kinds {
			if k.Home != HomeBuffer {
				out = append(out, k.Name)
			}
		}
		return out, nil
	}
	for _, word := range strings.Split(answer, ",") {
		k, ok := r.Kind(word)
		switch {
		case !ok:
			return nil, r.NotAKind(word)
		case k.Home == HomeBuffer:
			return nil, api.Errorf(api.CodeUsage, "%s waits for a person anyway", k.Name).Hint("leave it out of --ask-first")
		case !contains(out, k.Name):
			out = append(out, k.Name)
		}
	}
	return out, nil
}

var askLine = regexp.MustCompile(`^\s*` + keyAsk + `\s*=`)

// SetAskFirst makes a rules file ask first about these kinds and no others. Like Fill it
// changes lines, so that every comment stays, and reads the result again.
func SetAskFirst(text, name string, kinds []string) (string, error) {
	before, err := Parse(text, name)
	if err != nil {
		return "", err
	}
	if reflect.DeepEqual(append([]string{}, before.AsksFirst()...), append([]string{}, kinds...)) {
		return text, nil
	}
	want := *before
	want.Kinds = append([]Kind(nil), before.Kinds...)
	for i := range want.Kinds {
		want.Kinds[i].AskFirst = contains(kinds, want.Kinds[i].Name)
		text = setAsk(text, want.Kinds[i].Name, want.Kinds[i].AskFirst)
	}
	after, err := Parse(text, name)
	if err != nil || len(text) > MaxFileBytes || !reflect.DeepEqual(after.Kinds, want.Kinds) {
		e := api.Errorf(api.CodeConflict, "%s is written in a way that this could not be recorded in; nothing was changed", showPath(name))
		if len(kinds) == 0 {
			return "", e.Hint("take the lines with %s out by hand", keyAsk)
		}
		return "", e.Hint("put the line %s = true under [kinds.%s] by hand", keyAsk, strings.Join(kinds, "] and [kinds.")).
			Hint("%s says what the file can hold", brand.Cmd("init", "--help"))
	}
	return text, nil
}

// setAsk puts the setting into the table of one kind, right under its header, or takes it out.
func setAsk(text, kind string, on bool) string {
	header := kindHeader(kind)
	var out []string
	inside := false
	for _, line := range strings.Split(text, "\n") {
		bare := strings.TrimSuffix(line, "\r")
		if tableLine.MatchString(bare) {
			inside = header.MatchString(bare)
			out = append(out, line)
			if inside && on {
				out = append(out, keyAsk+" = true"+line[len(bare):])
			}
			continue
		}
		if !inside || !askLine.MatchString(bare) {
			out = append(out, line)
		}
	}
	return strings.Join(out, "\n")
}
