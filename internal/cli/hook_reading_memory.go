package cli

import (
	"encoding/json"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ostrenkiy/bycatch/internal/project"
)

// Claude Code keeps a memory of its own, in files that the agent reads and writes with the tools it has for every file.
// By default each project has a folder for it beside the records of its sessions, and `autoMemoryDirectory` in the
// settings names another one (https://code.claude.com/docs/en/memory).

// memoryTools read or change one file.
var memoryTools = []string{"Read", "Edit", "MultiEdit", "Write"}

// ownMemory is where the memory of Claude Code lies.
type ownMemory struct {
	projects string   // the folder with a folder for each project, which holds the session's record too
	named    []string // what the settings name
}

// memoryOf finds the memory of the session with this record. A place that only a managed policy or --settings names is
// not found.
func memoryOf(c *Context, cfg *project.Config, record string) ownMemory {
	projects := filepath.Dir(filepath.Dir(record))
	m := ownMemory{projects: memoryPath(projects)}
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
			dir = memoryPath(project.HomeDir(c.Env) + "/" + rest)
		}
		// Files of the project are its work, wherever the memory is said to be.
		if !memoryUnder(memoryPath(cfg.Root), dir) {
			m.named = append(m.named, dir)
		}
	}
	return m
}

// has reports whether a tool of Claude Code read or changed a file of that memory.
func (m ownMemory) has(tool, file string) bool {
	if !slices.Contains(memoryTools, tool) || file == "" {
		return false
	}
	file = memoryPath(file)
	if memoryUnder(file, m.projects) {
		in := strings.Split(strings.TrimPrefix(file, m.projects+"/"), "/")
		return len(in) > 2 && in[1] == "memory"
	}
	return slices.ContainsFunc(m.named, func(dir string) bool { return memoryUnder(file, dir) })
}

// memoryPath writes a path in one form, because on Windows the same one comes with both slashes and in different letters.
func memoryPath(file string) string {
	return path.Clean(strings.ToLower(strings.ReplaceAll(file, `\`, "/")))
}

// memoryUnder reports whether a path is dir or lies in it, both as memoryPath writes them.
func memoryUnder(file, dir string) bool {
	return file == dir || strings.HasPrefix(file, strings.TrimSuffix(dir, "/")+"/")
}
