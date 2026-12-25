package project

import "testing"

// A git file that came with a folder cannot name another computer, unless the folder is there too.
func TestAGitFileNamesNoOtherComputer(t *testing.T) {
	for _, tt := range []struct{ base, path, want string }{
		{`C:\r`, `\\server\share\r\.git`, ""},
		{`C:\r`, `//server/share/r/.git`, ""},
		{`C:\r`, `\\?\UNC\server\share\r`, ""},
		{`C:\r`, `\\.\pipe\r`, ""},
		{`C:\r`, `D:/main/.git/worktrees/r`, `D:\main\.git\worktrees\r`},
		{`C:\r`, `../main/.git/worktrees/r`, `C:\main\.git\worktrees\r`},
		{`\\server\share\r`, `//Server/share/main/.git`, `\\Server\share\main\.git`},
		{`\\server\share\r`, `//other/share/main/.git`, ""},
	} {
		if got := from(tt.base, tt.path); got != tt.want {
			t.Errorf("from(%s, %s) = %q, want %q", tt.base, tt.path, got, tt.want)
		}
	}
}
