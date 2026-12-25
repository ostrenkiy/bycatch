//go:build !windows

package run

import (
	"os"
	"path/filepath"
	"testing"
)

// The app for the Mac as it is laid out in 26.1215, and one that has the program itself in that place.
func TestCodexInMacApps(t *testing.T) {
	for _, tt := range []struct{ app, program string }{
		{"ChatGPT.app", "codex-cli/bin/codex"}, {"Codex.app", "codex"},
	} {
		empty, folder := t.TempDir(), t.TempDir()
		want := filepath.Join(folder, tt.app, "Contents", "Resources", tt.program)
		if err := os.MkdirAll(filepath.Dir(want), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(want, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		if got := firstFile(codexInMacApps([]string{empty, folder})); got != want {
			t.Errorf("found %q, want %q", got, want)
		}
	}
	if got := firstFile(codexInMacApps([]string{t.TempDir()})); got != "" {
		t.Errorf("found %q in an empty folder", got)
	}
}
