package setup

import (
	"errors"
	"fmt"
	"strings"

	"github.com/ostrenkiy/bycatch/internal/brand"
)

// AGENTS.md belongs to the repository's people. init keeps one block in it, between two
// marker lines, and touches nothing outside them.
//
// A marker is a line that holds the marker and nothing else, where Markdown reads that
// line as the comment it is. Where Markdown would show it as text it is text: inside a
// fenced code block, or indented by four columns or more, which makes the line code or
// the continuation of something else. People quote the markers in those ways to explain
// them, and what stands between two quoted markers is theirs.
//
// A code block whose fence nothing closes runs to the end of the file, as Markdown has
// it, and that end is where init would put a block the file does not have yet. A block
// added there would be part of the code block, and the next run would not find it. And
// marker lines that already stand there may be an example or may be init's block, below a
// fence that someone forgot to close. Neither is for init to settle: such a file is left
// as it is, and the report says which fence to close (openFence).

var (
	// errMarkers means the marker lines do not pair up, so there is no telling where the
	// block ends. Guessing could delete someone's text; the file is left alone instead.
	errMarkers = errors.New("the marker lines do not pair up")

	// errBlocks means that more than one pair of marker lines encloses text and the texts
	// differ. One of them may be a person's own, between markers they copied, so there is
	// no telling which one is the block, and none of them is replaced or removed.
	errBlocks = errors.New("more than one pair of marker lines encloses text, and the texts differ")
)

// openFence is a code block that nothing closes, where it keeps init from the file: the
// marker lines stand in it, or the block would have to.
type openFence struct {
	line    int  // the line of its fence, counted from 1
	markers bool // marker lines stand in the code block
}

func (e *openFence) Error() string {
	if e.markers {
		return fmt.Sprintf("the marker lines stand in a code block that is never closed (its fence is on line %d), where Markdown shows them as text", e.line)
	}
	return fmt.Sprintf("the file ends in a code block that is never closed (its fence is on line %d), and a block added at the end would be part of it", e.line)
}

// bom is the byte-order mark that some editors put at the start of a file. It is not
// part of the first line, and it stays where it is.
const bom = "\ufeff"

// span is one block: from the first byte of its begin line to just past its end line.
type span struct{ start, end int }

// mdLine is one line of a Markdown file, as far as finding the markers needs it.
type mdLine struct {
	start, end int    // the line with its ending is s[start:end]
	text       string // without its indentation, its trailing white space and its ending
	deep       bool   // indented by four columns or more
	fence      byte   // '`' or '~' when the line is a code fence, else 0
	run        int    // how many of them the fence has
	opens      bool   // the fence can start a code block
	shuts      bool   // the fence can end one
}

// markdownLines splits a file into its lines.
func markdownLines(s string) []mdLine {
	var lines []mdLine
	for pos := len(s) - len(strings.TrimPrefix(s, bom)); pos < len(s); {
		next := len(s)
		if i := strings.IndexByte(s[pos:], '\n'); i >= 0 {
			next = pos + i + 1
		}
		l := mdLine{start: pos, end: next}
		// Indentation counts in columns, and a tab reaches to the next multiple of four.
		cols, at := 0, pos
		for ; at < next && (s[at] == ' ' || s[at] == '\t'); at++ {
			if s[at] == ' ' {
				cols++
			} else {
				cols += 4 - cols%4
			}
		}
		l.deep = cols >= 4
		l.text = strings.TrimRight(s[at:next], " \t\r\n")
		if !l.deep {
			l.fence, l.run, l.opens, l.shuts = fenceOf(l.text)
		}
		lines = append(lines, l)
		pos = next
	}
	return lines
}

// fenceOf reads a line as a code fence of Markdown: three or more backticks, or three or
// more tildes. A fence can start a code block, with the rest of its line naming the
// language, unless it is made of backticks and a backtick follows; it can end a code
// block when nothing follows it.
func fenceOf(text string) (char byte, run int, opens, shuts bool) {
	if text == "" || (text[0] != '`' && text[0] != '~') {
		return 0, 0, false, false
	}
	char = text[0]
	for run < len(text) && text[run] == char {
		run++
	}
	if run < 3 {
		return 0, 0, false, false
	}
	rest := text[run:]
	return char, run, char == '~' || !strings.Contains(rest, "`"), rest == ""
}

// The markers of the former name count as well, so that its block is found and gives way to
// the one of today.

// findBlocks returns every block in s, in order.
func findBlocks(s string) ([]span, error) {
	blocks, _, err := scanBlocks(s)
	return blocks, err
}

// scanBlocks returns every block in s, in order, and the line of the fence of a code
// block that runs to the end of the file, or 0 when the file does not end in one.
func scanBlocks(s string) (blocks []span, fence int, err error) {
	begin, end := brand.MarkerBegin(), brand.MarkerEnd()
	lines := markdownLines(s)

	// longest[c][i] is the longest fence of c that can end a code block among the lines
	// from i on: a fence that no later line ends starts a code block that runs to the end.
	longest := map[byte][]int{'`': make([]int, len(lines)+1), '~': make([]int, len(lines)+1)}
	for i := len(lines) - 1; i >= 0; i-- {
		for char, runs := range longest {
			runs[i] = runs[i+1]
			if l := lines[i]; l.shuts && l.fence == char && l.run > runs[i] {
				runs[i] = l.run
			}
		}
	}

	open := -1
	for i := 0; i < len(lines); i++ {
		l := lines[i]
		if l.deep {
			continue
		}
		if l.opens && longest[l.fence][i+1] < l.run {
			// The rest of the file is code. A marker line in it is one that would be a
			// marker anywhere else.
			for _, rest := range lines[i+1:] {
				if !rest.deep && (rest.text == begin || rest.text == end || rest.text == brand.FormerMarkerBegin() || rest.text == brand.FormerMarkerEnd()) {
					return nil, i + 1, &openFence{line: i + 1, markers: true}
				}
			}
			fence = i + 1
			break
		}
		if l.opens {
			// A code block: go on after the fence that ends it.
			for i++; !lines[i].shuts || lines[i].fence != l.fence || lines[i].run < l.run; i++ {
			}
			continue
		}
		switch l.text {
		case begin, brand.FormerMarkerBegin():
			if open >= 0 {
				return nil, 0, errMarkers
			}
			open = l.start
		case end, brand.FormerMarkerEnd():
			if open < 0 {
				return nil, 0, errMarkers
			}
			blocks = append(blocks, span{open, l.end})
			open = -1
		}
	}
	if open >= 0 {
		return nil, 0, errMarkers
	}
	if len(blocks) > 1 {
		first := inner(s, blocks[0])
		for _, b := range blocks[1:] {
			if inner(s, b) != first {
				return nil, 0, errBlocks
			}
		}
	}
	return blocks, fence, nil
}

// inner is the text between the marker lines of a block, with plain line endings.
func inner(s string, b span) string {
	text := strings.TrimSuffix(strings.ReplaceAll(s[b.start:b.end], "\r\n", "\n"), "\n")
	first, last := strings.IndexByte(text, '\n'), strings.LastIndexByte(text, '\n')
	if last <= first {
		return ""
	}
	return text[first+1 : last]
}

// addBlock returns old with block in it: replaced where a block already stands, else
// appended after one blank line. block has no final newline; the file's own line ending
// is used for it. dropped is how many further copies of the block were taken out.
//
// Whether the file ends with a newline is kept as it was. That is also what lets
// cutBlocks give back exactly the bytes that were there before.
func addBlock(old, block string) (out string, dropped int, err error) {
	blocks, fence, err := scanBlocks(old)
	if err != nil {
		return "", 0, err
	}
	nl := "\n"
	if strings.Contains(old, "\r\n") {
		nl = "\r\n"
	}
	text := strings.ReplaceAll(block, "\n", nl)
	if len(blocks) == 0 {
		if fence > 0 {
			return "", 0, &openFence{line: fence}
		}
		switch {
		case old == "" || old == bom:
			return old + text + nl, 0, nil
		case strings.HasSuffix(old, "\n"):
			return old + nl + text + nl, 0, nil
		default:
			return old + nl + nl + text, 0, nil
		}
	}
	// A second copy can appear when a tool merges instruction files. Keep the first one,
	// where its owner put it. Only copies get here: blocks that say different things are
	// not init's to choose between.
	old = cutBlocks(old, blocks[1:])
	dropped = len(blocks) - 1
	first := blocks[0]
	if first.end > len(old) {
		// The copy stood right behind it, at the end of the file and without a final
		// line ending; taking it out took the line ending between the two with it.
		first.end = len(old)
	}
	current := old[first.start:first.end]
	// A block that already says the same thing stays byte for byte, whichever line
	// ending it was written with.
	if strings.TrimSuffix(strings.ReplaceAll(current, "\r\n", "\n"), "\n") == block {
		return old, dropped, nil
	}
	if strings.HasSuffix(current, "\n") {
		text += nl
	}
	return old[:first.start] + text + old[first.end:], dropped, nil
}

// removeBlocks returns old without any block.
func removeBlocks(old string) (string, error) {
	blocks, err := findBlocks(old)
	if err != nil {
		return "", err
	}
	return cutBlocks(old, blocks), nil
}

// cutBlocks removes blocks from s, each together with the blank line that sets it apart.
//
// The blocks go one at a time, the last one first, each cut looking at the file as the
// cuts behind it have left it. The file is not copied once per block for that: head is
// what stands before the block in hand, the block included, and tail holds what is
// settled behind it, the piece nearest to head last.
func cutBlocks(s string, blocks []span) string {
	head := s
	var tail []string
	for i := len(blocks) - 1; i >= 0; i-- {
		b := blocks[i]
		if b.end > len(head) {
			// The cut behind this block took the line ending of its last line: the block
			// that went was the end of the file, right behind this one.
			b.end = len(head)
		}
		before, block, after := head[:b.start], head[b.start:b.end], head[b.end:]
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
		case before == "" || before == bom:
			// The block opened the file: the blank line that set it apart is behind it,
			// at the start of what follows.
			if after != "" {
				after = cutLeadingNewline(after)
			} else if n := len(tail); n > 0 {
				tail[n-1] = cutLeadingNewline(tail[n-1])
			}
		}
		if after != "" {
			tail = append(tail, after)
		}
		head = before
	}
	var out strings.Builder
	out.Grow(len(s))
	out.WriteString(head)
	for i := len(tail) - 1; i >= 0; i-- {
		out.WriteString(tail[i])
	}
	return out.String()
}

// cutLeadingNewline removes one line ending from the start of s, if there is one.
func cutLeadingNewline(s string) string {
	if t, ok := strings.CutPrefix(s, "\r\n"); ok {
		return t
	}
	s, _ = strings.CutPrefix(s, "\n")
	return s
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

// blank reports whether a file holds no text: nothing, or white space, after the mark
// an editor may have put first.
func blank(s string) bool {
	return strings.TrimSpace(strings.TrimPrefix(s, bom)) == ""
}
