package cli

import (
	"strings"
	"testing"
)

func TestWithoutFolder(t *testing.T) {
	expand := func(s string) string { return strings.ReplaceAll(s, "%HOME%", `C:\Users\ann`) }
	for _, tt := range []struct {
		list, rest string
		found      bool
	}{
		{`C:\Tools;C:\Users\ann\.local\bin`, `C:\Tools`, true},
		{`c:\users\ANN\.local\bin\;%HOME%\go\bin;`, `%HOME%\go\bin;`, true},
		{`%HOME%\.local\bin`, "", true},
		{`C:\Users\ann\.local\bin2;;D:\x`, `C:\Users\ann\.local\bin2;;D:\x`, false},
		{"", "", false},
	} {
		rest, found := withoutFolder(tt.list, []string{`C:\Users\ann\.local\bin`}, expand)
		if rest != tt.rest || found != tt.found {
			t.Errorf("%q: %q, %v; want %q, %v", tt.list, rest, found, tt.rest, tt.found)
		}
	}
}
