//go:build !windows

package run

import (
	"os"
	"path/filepath"
	"runtime"
)

// codexInApp is where the app may keep its program. Only the Mac has one.
func codexInApp() []string {
	if runtime.GOOS != "darwin" {
		return nil
	}
	folders := []string{"/Applications"}
	if home, err := os.UserHomeDir(); err == nil {
		folders = append(folders, filepath.Join(home, "Applications"))
	}
	return codexInMacApps(folders)
}

// codexInMacApps are the places in apps that lie in these folders: Codex is a part of ChatGPT, and was an
// app of its own before. ChatGPT 26.1215 has a folder codex-cli with a script that starts the program.
func codexInMacApps(folders []string) []string {
	var out []string
	for _, folder := range folders {
		for _, app := range []string{"ChatGPT.app", "Codex.app"} {
			in := filepath.Join(folder, app, "Contents", "Resources")
			out = append(out, filepath.Join(in, "codex-cli", "bin", "codex"), filepath.Join(in, "codex"))
		}
	}
	return out
}
