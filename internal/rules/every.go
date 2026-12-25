package rules

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/project"
)

// How often a grooming is prepared stands in the rules file, so that it holds for the project and
// a person can read it. The schedule is in the agent app of one person, which Bycatch cannot change.

// Off is the value of `every` for never.
const Off = "off"

// ParseEvery reads a period; why says what is wrong with it, in words that follow the value.
func ParseEvery(s string) (every time.Duration, why string) {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == Off {
		return 0, ""
	}
	d, err := project.ParseDuration(s)
	if err != nil || d < 24*time.Hour {
		return 0, "which is no period of a day or more"
	}
	return d, ""
}

// setKey puts one value into the text of a rules file: in place of the line that is there, else
// under the header of its table, else in a table of its own at the end. value is as TOML has it.
func setKey(text, table, key, value string) string {
	header, there := tableOf(table), regexp.MustCompile(`^\s*`+regexp.QuoteMeta(key)+`\s*=`)
	line := key + " = " + value
	lines := strings.Split(text, "\n")
	inside, at := false, -1
	for i, l := range lines {
		bare := strings.TrimSuffix(l, "\r")
		end := l[len(bare):]
		switch {
		case tableLine.MatchString(bare):
			inside = header.MatchString(bare)
			if inside {
				at = i
			}
		case inside && there.MatchString(bare):
			lines[i] = line + end
			return strings.Join(lines, "\n")
		}
	}
	eol := "\n"
	if strings.Contains(text, "\r\n") {
		eol = "\r\n"
	}
	if at >= 0 {
		head := strings.TrimSuffix(lines[at], "\r")
		lines[at] = strings.TrimSuffix(head+eol+line+eol, "\n")
		return strings.Join(lines, "\n")
	}
	return strings.TrimRight(text, "\r\n") + eol + eol + "[" + table + "]" + eol + line + eol
}

func tableOf(name string) *regexp.Regexp {
	return regexp.MustCompile(`^\s*\[\s*` + regexp.QuoteMeta(name) + `\s*\]\s*(#.*)?$`)
}

// SetEvery records a period in the rules file of a repository and returns the rules as they are
// then.
func SetEvery(root, value string) (*Rules, *api.Error) {
	value = strings.ToLower(strings.TrimSpace(value))
	every, why := ParseEvery(value)
	if why != "" {
		return nil, api.Errorf(api.CodeUsage, "%q is %s", value, strings.TrimPrefix(why, "which is ")).Hint("write it as 7d or 14d, or as off")
	}
	return record(root, "the period", fmt.Sprintf("put every = %q under [groom] in it", value),
		func(r *Rules) bool { return r.Every == every && every > 0 },
		func(text string) string { return setKey(text, "groom", "every", tomlString(value)) },
		func(r *Rules) bool { return r.Every == every })
}

// record changes a rules file and returns the rules as they are then. It does nothing where the
// file has the value already (has), and writes nothing unless the changed file says exactly what
// was asked for (says) and the rest as before.
func record(root, what, byHand string, has func(*Rules) bool, change func(text string) string, says func(*Rules) bool) (*Rules, *api.Error) {
	path := Path(root)
	r, err := Load(root)
	if err != nil {
		return nil, api.AsError(err)
	}
	if has(r) {
		return r, nil
	}
	info, statErr := os.Lstat(path)
	b, readErr := readSmall(path)
	if statErr != nil || readErr != nil || !info.Mode().IsRegular() {
		return nil, api.Errorf(api.CodeConflict, "%s cannot be changed here", showPath(path)).Hint("%s", byHand)
	}
	text := change(string(b))
	after, err := Parse(text, path)
	if err != nil || !says(after) || len(after.Kinds) != len(r.Kinds) || after.OfferAfter != r.OfferAfter || len(text) > MaxFileBytes {
		return nil, api.Errorf(api.CodeConflict, "%s is written in a way that %s could not be recorded in; nothing was changed", showPath(path), what).
			Hint("%s", byHand)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+brand.Name+"-rules-*")
	if err != nil {
		return nil, api.Errorf(api.CodeConflict, "%s cannot be written: %v", showPath(path), err)
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.WriteString(text)
	if e := tmp.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = os.Chmod(tmp.Name(), info.Mode().Perm())
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		return nil, api.Errorf(api.CodeConflict, "%s cannot be written: %v", showPath(path), err)
	}
	after.Root, after.Personal = r.Root, r.Personal
	return after, nil
}
