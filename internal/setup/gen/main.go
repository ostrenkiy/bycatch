// Command gen writes the files that are generated from the templates in internal/setup
// and committed to the repository: the Claude Code plugin tree and the marketplace file
// that lists it. `make plugin` runs it; a test in internal/setup fails when the committed
// files are out of date.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/ostrenkiy/bycatch/internal/setup"
)

func main() {
	root := flag.String("root", "", "repository root (default: the nearest directory at or above this one that holds go.mod)")
	connector := flag.String("connector", "", "cloud: the address of the connector, such as https://api.example/mcp")
	out := flag.String("out", "", "cloud: an empty directory for the plugin")
	version := flag.String("version", "0.0.0", "cloud: the version of the plugin")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: gen [-root DIR] plugin\n       gen -connector ADDRESS -out DIR [-version V] cloud")
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() == 1 && flag.Arg(0) == "cloud" && *connector != "" && *out != "" {
		if err := writeCloud(*out, setup.CloudPlugin(*version, *connector)); err != nil {
			fmt.Fprintln(os.Stderr, "gen:", err)
			os.Exit(1)
		}
		return
	}
	if flag.NArg() != 1 || flag.Arg(0) != "plugin" {
		flag.Usage()
		os.Exit(2)
	}
	dir := *root
	if dir == "" {
		var err error
		if dir, err = moduleRoot(); err != nil {
			fmt.Fprintln(os.Stderr, "gen:", err)
			os.Exit(1)
		}
	}
	if err := writePlugin(dir, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "gen:", err)
		os.Exit(1)
	}
}

// writeCloud writes the plugin for cloud sessions. It is no part of the repository, because it names the
// service that it leads to.
func writeCloud(dir string, files []setup.File) error {
	if old, err := os.ReadDir(dir); err == nil && len(old) > 0 {
		return fmt.Errorf("%s is not empty", dir)
	}
	for _, f := range files {
		path := filepath.Join(dir, filepath.FromSlash(f.Path))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(path, []byte(f.Content), 0o644); err != nil {
			return err
		}
	}
	return nil
}

// moduleRoot finds the repository from wherever the tool was started.
func moduleRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("no go.mod at or above the working directory; pass -root")
		}
		dir = parent
	}
}

// writePlugin brings the generated files under root up to date and reports each one. The
// plugin directory holds generated files only, so a file in it that is no longer
// generated is deleted: after a rename of the skill, the old copy must not stay installed.
func writePlugin(root string, out io.Writer) error {
	want := map[string]bool{}
	for _, f := range append(setup.PluginFiles(), setup.CodexPluginFiles()...) {
		want[f.Path] = true
		path := filepath.Join(root, filepath.FromSlash(f.Path))
		if old, err := os.ReadFile(path); err == nil && string(old) == f.Content {
			fmt.Fprintln(out, "unchanged", f.Path)
			continue
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(path, []byte(f.Content), 0o644); err != nil {
			return err
		}
		fmt.Fprintln(out, "wrote    ", f.Path)
	}

	for _, dir := range []string{setup.PluginDir, setup.CodexPluginDir} {
		if err := clearPlugin(root, dir, want, out); err != nil {
			return err
		}
	}
	return nil
}

// clearPlugin deletes what is in a plugin directory and not in want.
func clearPlugin(root, dir string, want map[string]bool, out io.Writer) error {
	var stale, dirs []string
	err := filepath.WalkDir(filepath.Join(root, filepath.FromSlash(dir)), func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		switch {
		case d.IsDir():
			dirs = append(dirs, path)
		case !want[filepath.ToSlash(rel)]:
			stale = append(stale, path)
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, path := range stale {
		if err := os.Remove(path); err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		fmt.Fprintln(out, "removed  ", filepath.ToSlash(rel))
	}
	// Deepest first; a directory that still holds a generated file refuses to go.
	for i := len(dirs) - 1; i >= 0; i-- {
		os.Remove(dirs[i])
	}
	return nil
}
