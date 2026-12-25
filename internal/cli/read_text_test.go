package cli

import (
	"strings"
	"testing"
)

// Free text that others wrote is printed on one line, without control characters:
// output is uncoloured (DESIGN section 7) and a note cannot pass for a line of the
// command's own.
func TestReadPlain(t *testing.T) {
	tests := []struct {
		name, in, want string
	}{
		{"plain text is kept", "pinned the clock in auth tests", "pinned the clock in auth tests"},
		{"a bullet list is folded", "- reproduced\n- bisected\n  - to 4e1f\n", "- reproduced - bisected - to 4e1f"},
		{"windows line ends", "one\r\ntwo", "one two"},
		{"a fake section line does not start a line", "done\nready: 0\nclaims of this session: 0", "done ready: 0 claims of this session: 0"},
		{"a tab is a space", "a\tb", "a b"},
		{"a colour sequence loses its escape", "\x1b[31mred\x1b[0m alert", "[31mred[0m alert"},
		{"other control characters go", "bell\a and null\x00 and delete\x7f", "bell and null and delete"},
		{"unicode is kept", "naïve café ✓ → done", "naïve café ✓ → done"},
		{"blank space around it goes", "  padded \n", "padded"},
		{"empty stays empty", "", ""},
	}
	for _, tt := range tests {
		got := readPlain(tt.in)
		if got != tt.want {
			t.Errorf("%s: readPlain(%q) = %q, want %q", tt.name, tt.in, got, tt.want)
		}
		if strings.ContainsAny(got, "\n\r\x1b") {
			t.Errorf("%s: the result still holds a line break or an escape: %q", tt.name, got)
		}
	}
}

func TestReadIndent(t *testing.T) {
	tests := []struct {
		name, in, want string
	}{
		{"nothing", "", ""},
		{"one line", "a note", "  a note\n"},
		{"lines keep their own indentation", "merge this:\n{\n  \"hooks\": {}\n}\n", "  merge this:\n  {\n    \"hooks\": {}\n  }\n"},
		{"a blank line gets no trailing blanks", "a\n\nb", "  a\n\n  b\n"},
	}
	for _, tt := range tests {
		if got := readIndent(tt.in, "  "); got != tt.want {
			t.Errorf("%s: readIndent = %q, want %q", tt.name, got, tt.want)
		}
	}
}
