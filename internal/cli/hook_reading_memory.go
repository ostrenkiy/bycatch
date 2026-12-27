package cli

import (
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ostrenkiy/bycatch/internal/project"
)

// Claude Code keeps a memory of its own, in files that the agent reads and writes with the tools it has for every file.
// By default each project has a folder for it beside the records of its sessions, and `autoMemoryDirectory` in the
// settings names another one (https://code.claude.com/docs/en/memory).

// ownMemory is where the memory of Claude Code lies, and other files that are none of the project.
type ownMemory struct {
	projects string   // the folder with a folder for each project, which holds the session's record too
	named    []string // what the settings name
	temp     []string // folders for files that nobody keeps
	home     string
}

// memoryOf finds the memory of the session with this record. A place that only a managed policy or --settings names is
// not found.
func memoryOf(c *Context, cfg *project.Config, record string) ownMemory {
	projects := filepath.Dir(filepath.Dir(record))
	home := project.HomeDir(c.Env)
	m := ownMemory{projects: memoryPath(projects), home: home}
	root := memoryPath(cfg.Root)
	for _, file := range []string{
		filepath.Join(filepath.Dir(projects), "settings.json"),
		filepath.Join(cfg.Root, ".claude", "settings.json"),
		filepath.Join(cfg.Root, ".claude", "settings.local.json"),
	} {
		var set struct {
			Dir string `json:"autoMemoryDirectory"`
		}
		if json.Unmarshal(setupRead(file), &set) != nil || set.Dir == "" {
			continue
		}
		dir := memoryPath(set.Dir)
		if rest, ok := strings.CutPrefix(dir, "~/"); ok {
			dir = memoryPath(home + "/" + rest)
		}
		// Files of the project are its work, wherever the memory is said to be.
		if !memoryUnder(root, dir) {
			m.named = append(m.named, dir)
		}
	}
	for _, dir := range []string{"/tmp", "/private/tmp", os.TempDir()} {
		m.temp = append(m.temp, memoryPath(dir))
	}
	if slices.ContainsFunc(m.temp, func(dir string) bool { return memoryUnder(root, dir) }) {
		m.temp = nil
	}
	return m
}

// aside reports whether a file, or a folder, is none of the project: it is in that memory, or in a folder for temporary
// files.
func (m ownMemory) aside(file string) bool {
	if file == "" {
		return false
	}
	file = memoryPath(file)
	if memoryUnder(file, m.projects) {
		in := strings.Split(strings.TrimPrefix(file, m.projects+"/"), "/")
		return len(in) > 1 && in[1] == "memory"
	}
	in := func(dir string) bool { return memoryUnder(file, dir) }
	return slices.ContainsFunc(m.named, in) || slices.ContainsFunc(m.temp, in)
}

// memoryPath writes a path in one form, because on Windows the same one comes with both slashes and in different letters.
// Git Bash writes C:/ as /c/ there.
func memoryPath(file string) string {
	file = strings.ToLower(strings.ReplaceAll(file, `\`, "/"))
	return path.Clean(driveInSh.ReplaceAllString(file, "$1:/"))
}

// memoryUnder reports whether a path is dir or lies in it, both as memoryPath writes them.
func memoryUnder(file, dir string) bool {
	return file == dir || strings.HasPrefix(file, strings.TrimSuffix(dir, "/")+"/")
}
