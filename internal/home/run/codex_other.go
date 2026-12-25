//go:build !windows

package run

import (
	"os"
	"path/filepath"
	"runtime"
)

// codexInApp is where the app may keep its program: on a Mac it is a part of ChatGPT, and was an app of
// its own before.
func codexInApp() []string {
	if runtime.GOOS != "darwin" {
		return nil
	}
	folders := []string{"/Applications"}
	if home, err := os.UserHomeDir(); err == nil {
		folders = append(folders, filepath.Join(home, "Applications"))
	}
	var out []string
	for _, folder := range folders {
		for _, app := range []string{"ChatGPT.app", "Codex.app"} {
			out = append(out, filepath.Join(folder, app, "Contents", "Resources", "codex"))
		}
	}
	return out
}
