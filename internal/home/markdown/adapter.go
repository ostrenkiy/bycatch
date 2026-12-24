package markdown

import (
	"strings"

	"github.com/ostrenkiy/tq/internal/home"
)

// setPath is the setting of the rules file: the file, with an optional #Heading.
const setPath = "path"

// Adapter is this home for the list (package homes).
var Adapter = &home.Adapter{
	Key:     "markdown",
	Answers: []string{"files", "file"},
	Doc: "an entry added to the file `path` (\"file.md\" or \"file.md#Heading\");\n" +
		"without a path, to the doc that is named when the item is sorted",
	Settings: []home.Setting{{Key: setPath, Check: func(v string) (why, hint string) {
		if why := home.CheckDoc(v); why != "" {
			return "the path " + home.ShowWord(v) + ", " + why,
				"a path is relative to the repository root and stays inside it, such as docs/decisions.md"
		}
		return "", ""
	}}},
	// A fact goes to the doc it belongs in, which is named when it is sorted.
	Default: func(kind string) string {
		if kind == "fact" {
			return ""
		}
		return "docs/" + kind + "s.md"
	},
	Takes:   takes,
	Form:    "FILE.md",
	Example: "a file such as docs/notes.md",
	// Two kinds do not share a file that an answer names: ideas get one beside it, where no
	// task is mistaken for one.
	Beside: func(first, kind string) string {
		if kind != "idea" {
			return ""
		}
		file, _, _ := strings.Cut(first, "#")
		return file[:strings.LastIndex(file, "/")+1] + "ideas.md"
	},
	Goes: func(set home.Settings) string {
		if set[setPath] == "" {
			return "an entry in the doc named with --to"
		}
		return "an entry in " + set[setPath]
	},
	Open: func(set home.Settings) string {
		if set[setPath] == "" {
			return "in the doc on its subject, named when it is sorted"
		}
		return ""
	},
	New: func(at home.Place) home.Home { return &Home{Root: at.Root, Path: at.Set[setPath]} },
}

// takes reads an answer that is the path of a file. One word with a slash in it is meant as a
// path too, and is told what is wrong with it.
func takes(answer string) (value string, mine bool, err *home.Error) {
	file, _, _ := strings.Cut(strings.ToLower(answer), "#")
	if strings.Contains(answer, "://") {
		return "", false, nil
	}
	if !strings.Contains(file, " ") && (strings.HasSuffix(file, ".md") || strings.HasSuffix(file, ".markdown")) {
		if why := home.CheckDoc(answer); why != "" {
			return "", true, home.Refuse(": a file is named by its path in the repository, %s", why).
				Hint("write it as docs/notes.md")
		}
		return answer, true, nil
	}
	if !strings.Contains(answer, " ") && strings.ContainsAny(answer, `/\`) {
		return "", true, home.Refuse(" looks like a path and names no Markdown file").
			Hint("a file ends in .md. For a folder say what goes in it, such as \"%s, one file for each\": the agent then writes the file", answer)
	}
	return "", false, nil
}
