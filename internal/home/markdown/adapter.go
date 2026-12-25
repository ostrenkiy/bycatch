package markdown

import (
	"strings"

	"github.com/ostrenkiy/bycatch/internal/home"
)

// setPath is the setting of the rules file: a folder, or a file with an optional #Heading.
const setPath = "path"

// Adapter is this home for the list (package homes).
var Adapter = &home.Adapter{
	Key:     "markdown",
	Answers: []string{"files", "file", "folder"},
	Doc: "a file of its own in the folder `path` (\"docs/decisions/\"), or an entry\n" +
		"added to one file (\"file.md\" or \"file.md#Heading\"), where two branches that\n" +
		"both add one clash; without a path, to the doc named when the item is sorted",
	Settings: []home.Setting{{Key: setPath, Check: func(v string) (why, hint string) {
		if why := home.CheckPlace(v); why != "" {
			return "the path " + home.ShowWord(v) + ", " + why,
				"a path is relative to the repository root and stays inside it: a folder such as docs/decisions/, or a file such as docs/decisions.md"
		}
		return "", ""
	}}},
	// Every entry gets a file of its own, so that branches never add at the same spot. A fact
	// goes to the doc it belongs in, which is named when it is sorted.
	Default: func(kind string) string {
		if kind == "fact" {
			return ""
		}
		return "docs/" + kind + "s/"
	},
	Takes:   takes,
	Form:    "FOLDER/, FILE.md",
	Example: "a folder or a file such as docs/notes/ or docs/notes.md",
	// Two kinds do not share a file or a folder that an answer names: ideas get one beside it,
	// where no task is mistaken for one.
	Beside: func(first, kind string) string {
		if kind != "idea" {
			return ""
		}
		file, _, _ := strings.Cut(first, "#")
		if folder, ok := strings.CutSuffix(file, "/"); ok {
			return folder[:strings.LastIndex(folder, "/")+1] + "ideas/"
		}
		return file[:strings.LastIndex(file, "/")+1] + "ideas.md"
	},
	Goes: func(set home.Settings) string {
		if set[setPath] == "" {
			return "an entry in the doc named with --to"
		}
		if home.IsFolder(set[setPath]) {
			return "a file of its own in " + set[setPath]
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
	// In a folder. Where a person chose one file, two branches clash.
	Together: true,
}

// takes reads an answer that is the path of a folder or a file. One word with a slash in it is meant as a
// path too, and is told what is wrong with it.
func takes(answer string) (value string, mine bool, err *home.Error) {
	file, _, _ := strings.Cut(strings.ToLower(answer), "#")
	if strings.Contains(answer, "://") {
		return "", false, nil
	}
	if !strings.Contains(answer, " ") && home.IsFolder(file) {
		if why := home.CheckPlace(answer); why != "" {
			return "", true, home.Refuse(": a folder is named by its path in the repository, %s", why).
				Hint("write it as docs/notes/")
		}
		return answer, true, nil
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
			Hint("a folder ends in a slash, and each item gets a file in it: %s/. A file ends in .md", strings.TrimRight(answer, `/\`)).
			Hint("where files in the folder have a form of their own, say so, such as \"%s, one file for each\": the agent then writes them", answer)
	}
	return "", false, nil
}
