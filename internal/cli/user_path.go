package cli

import "strings"

// withoutFolder takes the entries of a Windows PATH out that name one of folders, and leaves every
// other as it is spelt. expand puts in what a name such as %USERPROFILE% stands for.
func withoutFolder(list string, folders []string, expand func(string) string) (rest string, found bool) {
	clean := func(s string) string { return strings.TrimRight(strings.TrimSpace(s), `\/`) }
	var kept []string
	for _, entry := range strings.Split(list, ";") {
		ours := false
		for _, folder := range folders {
			ours = ours || clean(entry) != "" && strings.EqualFold(clean(expand(entry)), clean(folder))
		}
		if ours {
			found = true
			continue
		}
		kept = append(kept, entry)
	}
	return strings.Join(kept, ";"), found
}
