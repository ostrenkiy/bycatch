package setup

import (
	"errors"
	"strings"

	"github.com/ostrenkiy/tq/internal/brand"
)

// AGENTS.md belongs to the repository's people. init keeps one block in it, between two
// marker lines, and touches nothing outside them.

// errMarkers means the marker lines do not pair up, so there is no telling where the
// block ends. Guessing could delete someone's text; the file is left alone instead.
var errMarkers = errors.New("the marker lines do not pair up")

// span is one block: from the first byte of its begin line to just past its end line.
type span struct{ start, end int }

// findBlocks returns every block in s, in order. A marker counts only when it is a line
// by itself.
func findBlocks(s string) ([]span, error) {
	begin, end := brand.MarkerBegin(), brand.MarkerEnd()
	var blocks []span
	open := -1
	for pos := 0; pos < len(s); {
		next := len(s)
		if i := strings.IndexByte(s[pos:], '\n'); i >= 0 {
			next = pos + i + 1
		}
		switch strings.TrimSpace(s[pos:next]) {
		case begin:
			if open >= 0 {
				return nil, errMarkers
			}
			open = pos
		case end:
			if open < 0 {
				return nil, errMarkers
			}
			blocks = append(blocks, span{open, next})
			open = -1
		}
		pos = next
	}
	if open >= 0 {
		return nil, errMarkers
	}
	return blocks, nil
}

// addBlock returns old with block in it: replaced where a block already stands, else
// appended after one blank line. block has no final newline; the file's own line ending
// is used for it.
//
// Whether the file ends with a newline is kept as it was. That is also what lets
// cutBlock give back exactly the bytes that were there before.
func addBlock(old, block string) (string, error) {
	blocks, err := findBlocks(old)
	if err != nil {
		return "", err
	}
	nl := "\n"
	if strings.Contains(old, "\r\n") {
		nl = "\r\n"
	}
	text := strings.ReplaceAll(block, "\n", nl)
	if len(blocks) == 0 {
		switch {
		case old == "":
			return text + nl, nil
		case strings.HasSuffix(old, "\n"):
			return old + nl + text + nl, nil
		default:
			return old + nl + nl + text, nil
		}
	}
	// A second copy can appear when a tool merges instruction files. Keep the first one,
	// where its owner put it; cutting from the back leaves its offsets valid.
	for i := len(blocks) - 1; i >= 1; i-- {
		old = cutBlock(old, blocks[i])
	}
	first := blocks[0]
	current := old[first.start:first.end]
	// A block that already says the same thing stays byte for byte, whichever line
	// ending it was written with.
	if strings.TrimSuffix(strings.ReplaceAll(current, "\r\n", "\n"), "\n") == block {
		return old, nil
	}
	if strings.HasSuffix(current, "\n") {
		text += nl
	}
	return old[:first.start] + text + old[first.end:], nil
}

// removeBlocks returns old without any block.
func removeBlocks(old string) (string, error) {
	blocks, err := findBlocks(old)
	if err != nil {
		return "", err
	}
	for i := len(blocks) - 1; i >= 0; i-- {
		old = cutBlock(old, blocks[i])
	}
	return old, nil
}

// cutBlock removes one block together with the blank line that sets it apart.
func cutBlock(s string, b span) string {
	before, after := s[:b.start], s[b.end:]
	block := s[b.start:b.end]
	switch {
	case !strings.HasSuffix(block, "\n"):
		// The block is the last line and has no newline. addBlock writes it so only when
		// the file's own last line had none, after two line endings in the block's own
		// style: the one that ends that line and the blank line. Take both back.
		nl := "\n"
		if i := strings.IndexByte(block, '\n'); i > 0 && block[i-1] == '\r' {
			nl = "\r\n"
		}
		before = strings.TrimSuffix(strings.TrimSuffix(before, nl), nl)
	case endsWithBlankLine(before):
		before = cutNewline(before)
	case before == "" && (strings.HasPrefix(after, "\n") || strings.HasPrefix(after, "\r\n")):
		after = after[strings.IndexByte(after, '\n')+1:]
	}
	return before + after
}

// cutNewline removes one line ending from the end of s, if there is one.
func cutNewline(s string) string {
	if t, ok := strings.CutSuffix(s, "\r\n"); ok {
		return t
	}
	s, _ = strings.CutSuffix(s, "\n")
	return s
}

func endsWithBlankLine(s string) bool {
	if !strings.HasSuffix(s, "\n") {
		return false
	}
	rest := cutNewline(s)
	return rest == "" || strings.HasSuffix(rest, "\n")
}
