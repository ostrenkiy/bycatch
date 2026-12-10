package setup

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// This file reads JSON while remembering where every value sits in the source, and
// changes a document by cutting and inserting bytes at those places.
//
// init adds a few entries to settings files that people and other tools also write.
// Decoding such a file into Go values and encoding it again would reorder its keys and
// reflow its layout, and a later --remove could not give the original bytes back. Editing
// in place leaves every byte that is not ours where it was.

type jsonKind uint8

const (
	jsonObject jsonKind = iota + 1
	jsonArray
	jsonString
	jsonScalar // a number, true, false or null
)

// jsonNode is one value of a parsed document.
type jsonNode struct {
	kind   jsonKind
	start  int         // offset of its first byte
	end    int         // offset just past its last byte
	text   string      // strings: the decoded value
	keys   []jsonKey   // objects: one per member, in source order
	kids   []*jsonNode // objects: the members' values; arrays: the elements
	parent *jsonNode
	index  int // position among the parent's kids
}

type jsonKey struct {
	name  string
	start int // offset of the opening quote
}

// childStart is where child i begins: at its key for a member, at the value for an element.
func (n *jsonNode) childStart(i int) int {
	if n.kind == jsonObject {
		return n.keys[i].start
	}
	return n.kids[i].start
}

// find returns the value of the member called key, or nil when there is none. A key that
// appears twice is an error: readers disagree about which one counts, so neither is a
// safe place to add to.
func (n *jsonNode) find(key string) (*jsonNode, error) {
	found := n.all(key)
	switch len(found) {
	case 0:
		return nil, nil
	case 1:
		return found[0], nil
	}
	return nil, doubledKey(key)
}

// all returns the value of every member called key, in source order. An object holds a
// key once as a rule; a search that must not miss anything looks at all of them.
func (n *jsonNode) all(key string) []*jsonNode {
	var found []*jsonNode
	for i, k := range n.keys {
		if k.name == key {
			found = append(found, n.kids[i])
		}
	}
	return found
}

// doubledKey is the error for a key that an object holds more than once.
func doubledKey(key string) error {
	return &jsonShapeError{fmt.Sprintf("the key %q appears twice in one object", key)}
}

// jsonSyntaxError says where a file stops being strict JSON. Comments and trailing commas
// count: the harnesses' own parsers reject them, so a file that has them is not one init
// should guess its way through.
type jsonSyntaxError struct {
	line, col int
	msg       string
}

func (e *jsonSyntaxError) Error() string {
	return fmt.Sprintf("line %d, column %d: %s", e.line, e.col, e.msg)
}

// jsonShapeError says that a file is valid JSON but not laid out the way the entries need,
// for example a string where the list of hooks should be.
type jsonShapeError struct{ msg string }

func (e *jsonShapeError) Error() string { return e.msg }

// Deeper than any settings file; the limit keeps a hostile file from exhausting the stack.
const jsonMaxDepth = 200

type jsonParser struct {
	src []byte
	pos int
}

// parseJSON reads one document. It accepts exactly RFC 8259.
func parseJSON(src []byte) (*jsonNode, error) {
	p := &jsonParser{src: src}
	if bytes.HasPrefix(src, []byte("\xef\xbb\xbf")) {
		return nil, p.fail("the file starts with a byte-order mark, which JSON does not allow")
	}
	p.space()
	if p.pos == len(src) {
		return nil, p.fail("the file is empty")
	}
	root, err := p.value(0)
	if err != nil {
		return nil, err
	}
	p.space()
	if p.pos < len(src) {
		return nil, p.unexpected("the end of the file")
	}
	return root, nil
}

func (p *jsonParser) fail(msg string) error {
	line, col := 1, 1
	for _, c := range p.src[:min(p.pos, len(p.src))] {
		if c == '\n' {
			line++
			col = 1
		} else {
			col++
		}
	}
	return &jsonSyntaxError{line: line, col: col, msg: msg}
}

// unexpected reports what stands where want was expected, and names the two things that
// most often make a settings file not JSON.
func (p *jsonParser) unexpected(want string) error {
	if p.pos >= len(p.src) {
		return p.fail("the file ends where " + want + " was expected")
	}
	c := p.src[p.pos]
	if c == '/' {
		return p.fail("comments are not part of JSON")
	}
	return p.fail(fmt.Sprintf("found %s where %s was expected", strconv.QuoteRune(rune(c)), want))
}

func (p *jsonParser) space() {
	for p.pos < len(p.src) {
		switch p.src[p.pos] {
		case ' ', '\t', '\n', '\r':
			p.pos++
		default:
			return
		}
	}
}

func (p *jsonParser) peek() byte {
	if p.pos < len(p.src) {
		return p.src[p.pos]
	}
	return 0
}

func (p *jsonParser) value(depth int) (*jsonNode, error) {
	if depth > jsonMaxDepth {
		return nil, p.fail("nested too deeply")
	}
	switch c := p.peek(); {
	case c == '{':
		return p.container(depth, jsonObject, '}')
	case c == '[':
		return p.container(depth, jsonArray, ']')
	case c == '"':
		return p.str()
	case c == '-' || (c >= '0' && c <= '9'):
		return p.number()
	case c == 't':
		return p.word("true")
	case c == 'f':
		return p.word("false")
	case c == 'n':
		return p.word("null")
	}
	return nil, p.unexpected("a value")
}

func (p *jsonParser) container(depth int, kind jsonKind, closer byte) (*jsonNode, error) {
	n := &jsonNode{kind: kind, start: p.pos}
	p.pos++
	p.space()
	if p.peek() == closer {
		p.pos++
		n.end = p.pos
		return n, nil
	}
	for {
		if kind == jsonObject {
			if p.peek() != '"' {
				return nil, p.unexpected("a quoted key")
			}
			key, err := p.str()
			if err != nil {
				return nil, err
			}
			n.keys = append(n.keys, jsonKey{name: key.text, start: key.start})
			p.space()
			if p.peek() != ':' {
				return nil, p.unexpected("':'")
			}
			p.pos++
			p.space()
		}
		v, err := p.value(depth + 1)
		if err != nil {
			return nil, err
		}
		v.parent, v.index = n, len(n.kids)
		n.kids = append(n.kids, v)
		p.space()
		switch p.peek() {
		case ',':
			p.pos++
			p.space()
			if p.peek() == closer {
				return nil, p.fail("a comma before " + strconv.QuoteRune(rune(closer)) + " is not JSON")
			}
		case closer:
			p.pos++
			n.end = p.pos
			return n, nil
		default:
			return nil, p.unexpected("',' or " + strconv.QuoteRune(rune(closer)))
		}
	}
}

func (p *jsonParser) str() (*jsonNode, error) {
	n := &jsonNode{kind: jsonString, start: p.pos}
	p.pos++
	var text []byte
	for {
		if p.pos >= len(p.src) {
			return nil, p.fail("a string is not closed")
		}
		c := p.src[p.pos]
		switch {
		case c == '"':
			p.pos++
			n.end = p.pos
			n.text = string(text)
			return n, nil
		case c < 0x20:
			return nil, p.fail("a string holds a raw control character")
		case c != '\\':
			text = append(text, c)
			p.pos++
		default:
			p.pos++
			r, err := p.escape()
			if err != nil {
				return nil, err
			}
			text = utf8.AppendRune(text, r)
		}
	}
}

// escape reads what follows a backslash inside a string.
func (p *jsonParser) escape() (rune, error) {
	if p.pos >= len(p.src) {
		return 0, p.fail("a string is not closed")
	}
	c := p.src[p.pos]
	p.pos++
	switch c {
	case '"', '\\', '/':
		return rune(c), nil
	case 'b':
		return '\b', nil
	case 'f':
		return '\f', nil
	case 'n':
		return '\n', nil
	case 'r':
		return '\r', nil
	case 't':
		return '\t', nil
	case 'u':
		r, err := p.hex4()
		if err != nil {
			return 0, err
		}
		if !utf16.IsSurrogate(r) {
			return r, nil
		}
		// A character outside the basic plane is written as two escapes.
		if p.pos+1 < len(p.src) && p.src[p.pos] == '\\' && p.src[p.pos+1] == 'u' {
			save := p.pos
			p.pos += 2
			low, err := p.hex4()
			if err != nil {
				return 0, err
			}
			if pair := utf16.DecodeRune(r, low); pair != utf8.RuneError {
				return pair, nil
			}
			p.pos = save
		}
		return utf8.RuneError, nil
	}
	p.pos--
	return 0, p.fail("a string holds an escape that JSON does not have")
}

func (p *jsonParser) hex4() (rune, error) {
	if p.pos+4 > len(p.src) {
		return 0, p.fail("a \\u escape is cut short")
	}
	v, err := strconv.ParseUint(string(p.src[p.pos:p.pos+4]), 16, 16)
	if err != nil {
		return 0, p.fail("a \\u escape is not four hexadecimal digits")
	}
	p.pos += 4
	return rune(v), nil
}

func (p *jsonParser) number() (*jsonNode, error) {
	n := &jsonNode{kind: jsonScalar, start: p.pos}
	digits := func() bool {
		from := p.pos
		for c := p.peek(); c >= '0' && c <= '9'; c = p.peek() {
			p.pos++
		}
		return p.pos > from
	}
	if p.peek() == '-' {
		p.pos++
	}
	switch c := p.peek(); {
	case c == '0':
		p.pos++
	case c >= '1' && c <= '9':
		digits()
	default:
		return nil, p.unexpected("a digit")
	}
	if p.peek() == '.' {
		p.pos++
		if !digits() {
			return nil, p.unexpected("a digit")
		}
	}
	if c := p.peek(); c == 'e' || c == 'E' {
		p.pos++
		if c := p.peek(); c == '+' || c == '-' {
			p.pos++
		}
		if !digits() {
			return nil, p.unexpected("a digit")
		}
	}
	n.end = p.pos
	return n, nil
}

func (p *jsonParser) word(w string) (*jsonNode, error) {
	if !bytes.HasPrefix(p.src[p.pos:], []byte(w)) {
		return nil, p.unexpected("a value")
	}
	n := &jsonNode{kind: jsonScalar, start: p.pos}
	p.pos += len(w)
	n.end = p.pos
	return n, nil
}

// jsonFields is an object whose members keep the order they are written in. A Go map
// would not, and the files init writes would then differ from run to run.
type jsonFields []jsonField

type jsonField struct {
	key   string
	value any // jsonFields, []any, string or int
}

// renderJSON writes a value of ours. With multiline set, every member and element gets its
// own line, indented one unit deeper than indent, which is the indentation of the line
// the value starts on. Otherwise the value is written on one line.
func renderJSON(b *strings.Builder, v any, indent, unit, nl string, multiline bool) {
	open := func(c byte, n int) bool {
		b.WriteByte(c)
		return n > 0
	}
	item := func(i int) {
		if i > 0 {
			b.WriteByte(',')
			if !multiline {
				b.WriteByte(' ')
			}
		}
		if multiline {
			b.WriteString(nl)
			b.WriteString(indent)
			b.WriteString(unit)
		}
	}
	end := func(c byte, n int) {
		if multiline && n > 0 {
			b.WriteString(nl)
			b.WriteString(indent)
		}
		b.WriteByte(c)
	}
	switch v := v.(type) {
	case string:
		b.WriteString(quoteJSON(v))
	case int:
		b.WriteString(strconv.Itoa(v))
	case jsonFields:
		if open('{', len(v)) {
			for i, f := range v {
				item(i)
				b.WriteString(quoteJSON(f.key))
				b.WriteString(": ")
				renderJSON(b, f.value, indent+unit, unit, nl, multiline)
			}
		}
		end('}', len(v))
	case []any:
		if open('[', len(v)) {
			for i, e := range v {
				item(i)
				renderJSON(b, e, indent+unit, unit, nl, multiline)
			}
		}
		end(']', len(v))
	default:
		panic(fmt.Sprintf("setup: cannot write a %T as JSON", v))
	}
}

// formatJSON is a whole document of ours: two spaces, one member per line, a final newline.
func formatJSON(v any) string {
	var b strings.Builder
	renderJSON(&b, v, "", "  ", "\n", true)
	b.WriteByte('\n')
	return b.String()
}

// quoteJSON writes a string the way a person would: only what JSON requires is escaped.
// encoding/json also escapes <, > and &, which would turn a hook's shell command into a
// row of >.
func quoteJSON(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if r < 0x20 {
				fmt.Fprintf(&b, `\u%04x`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

// jsonDoc is a document being edited, with the layout habits of whoever wrote it.
type jsonDoc struct {
	src  []byte
	root *jsonNode
	nl   string // its line ending
	unit string // one level of its indentation
}

// openJSON parses a document whose top level is an object.
func openJSON(src []byte) (*jsonDoc, error) {
	root, err := parseJSON(src)
	if err != nil {
		return nil, err
	}
	if root.kind != jsonObject {
		return nil, &jsonShapeError{"the top level is not an object"}
	}
	d := &jsonDoc{src: src, root: root, nl: "\n", unit: "  "}
	if bytes.Contains(src, []byte("\r\n")) {
		d.nl = "\r\n"
	}
	if len(root.kids) > 0 {
		if indent, ok := d.ownLine(root.childStart(0)); ok && indent != "" {
			d.unit = indent
		}
	}
	return d, nil
}

// ownLine reports whether only indentation stands between the start of the line and pos,
// and returns that indentation.
func (d *jsonDoc) ownLine(pos int) (string, bool) {
	from := pos
	for from > 0 && (d.src[from-1] == ' ' || d.src[from-1] == '\t') {
		from--
	}
	if from > 0 && d.src[from-1] != '\n' {
		return "", false
	}
	return string(d.src[from:pos]), true
}

// lineIndent is the indentation of the line that holds pos.
func (d *jsonDoc) lineIndent(pos int) string {
	from := bytes.LastIndexByte(d.src[:pos], '\n') + 1
	to := from
	for to < len(d.src) && (d.src[to] == ' ' || d.src[to] == '\t') {
		to++
	}
	return string(d.src[from:to])
}

// spread reports whether the document is written over several lines. An empty document
// counts: there is no habit to follow, and one member per line is what people expect.
func (d *jsonDoc) spread() bool {
	return len(d.root.kids) == 0 || bytes.IndexByte(d.src[d.root.start:d.root.end], '\n') >= 0
}

func (d *jsonDoc) render(v any, indent string, multiline bool) string {
	var b strings.Builder
	renderJSON(&b, v, indent, d.unit, d.nl, multiline)
	return b.String()
}

// splice replaces src[start:end] with text and parses the result again. Nodes obtained
// before the call describe the old bytes and must not be used after it. The parse is also
// the guard against ever writing a file that is not JSON.
func (d *jsonDoc) splice(start, end int, text string) error {
	out := make([]byte, 0, len(d.src)-(end-start)+len(text))
	out = append(out, d.src[:start]...)
	out = append(out, text...)
	out = append(out, d.src[end:]...)
	root, err := parseJSON(out)
	if err != nil {
		return fmt.Errorf("an edit would leave the file invalid (%w)", err)
	}
	d.src, d.root = out, root
	return nil
}

// appendChild adds a member (to an object, under key) or an element (to an array) after
// the last child of c, laid out like the children already there.
//
// The new text always goes directly behind the previous child: a comma, the separator,
// the value. removeChild deletes exactly that span, which is why --remove after init
// gives a file back byte for byte.
func (d *jsonDoc) appendChild(c *jsonNode, key string, value any) error {
	lead := ""
	if c.kind == jsonObject {
		lead = quoteJSON(key) + ": "
	}
	n := len(c.kids)
	if n == 0 {
		if !d.spread() {
			return d.splice(c.start+1, c.end-1, lead+d.render(value, "", false))
		}
		base := d.lineIndent(c.start)
		indent := base + d.unit
		return d.splice(c.start+1, c.end-1, d.nl+indent+lead+d.render(value, indent, true)+d.nl+base)
	}
	last := c.kids[n-1].end
	if bytes.IndexByte(d.src[c.start+1:c.childStart(0)], '\n') < 0 {
		return d.splice(last, last, ", "+lead+d.render(value, "", false))
	}
	indent, ok := d.ownLine(c.childStart(n - 1))
	if !ok {
		indent, ok = d.ownLine(c.childStart(0))
	}
	if !ok {
		indent = d.lineIndent(c.start) + d.unit
	}
	return d.splice(last, last, ","+d.nl+indent+lead+d.render(value, indent, true))
}

// removeChild takes child i out of c, which must have other children. The last child
// goes together with the comma and the space before it; any other child goes together
// with the comma and the space after it.
func (d *jsonDoc) removeChild(c *jsonNode, i int) error {
	if i == len(c.kids)-1 {
		return d.splice(c.kids[i-1].end, c.kids[i].end, "")
	}
	return d.splice(c.childStart(i), c.childStart(i+1), "")
}

// drop removes n, and with it every container that this leaves empty. An object or array
// that holds nothing but our entry was either put there by init or will mean nothing
// once the entry is gone. The top level is never removed: when it would be left empty,
// drop changes nothing and reports that, and the caller deletes the file instead.
//
// Which of the two it was, the file does not say: init fills a container that stands
// empty and creates one that is missing, and both come out as the same bytes. A list or
// an object that stood empty before init came therefore goes too, and so does a file that
// held nothing else. That is the one case in which removal does not give the earlier
// bytes back; what the file means to a harness is the same with and without them.
func (d *jsonDoc) drop(n *jsonNode) (emptied bool, err error) {
	for {
		p := n.parent
		if p == nil {
			return true, nil
		}
		if len(p.kids) > 1 {
			return false, d.removeChild(p, n.index)
		}
		n = p
	}
}

// ensure makes sure that the array reached through the object keys of path holds an
// element that has accepts, appending value when none does. Objects and the array itself
// are created where they are missing. has may refuse to say, with the reason, and then
// nothing is added.
func (d *jsonDoc) ensure(path []string, has func(*jsonNode) (bool, error), value any) (added bool, err error) {
	cur := d.root
	for i, key := range path {
		child, err := cur.find(key)
		if err != nil {
			return false, err
		}
		last := i == len(path)-1
		switch {
		case child == nil:
			var v any = []any{value}
			for j := len(path) - 1; j > i; j-- {
				v = jsonFields{{path[j], v}}
			}
			return true, d.appendChild(cur, key, v)
		case last && child.kind != jsonArray:
			return false, &jsonShapeError{fmt.Sprintf("%q is not a list", strings.Join(path, "."))}
		case last:
			for _, e := range child.kids {
				ok, err := has(e)
				if err != nil {
					return false, err
				}
				if ok {
					return false, nil
				}
			}
			return true, d.appendChild(child, "", value)
		case child.kind != jsonObject:
			return false, &jsonShapeError{fmt.Sprintf("%q is not an object", strings.Join(path[:i+1], "."))}
		}
		cur = child
	}
	return false, nil
}

// reach follows object keys from the top level and returns every value the path leads to:
// one as a rule, none when the path does not exist or passes through something that is
// not an object, and several when a key on the way appears more than once in its object.
// doubled is the first such key, or "".
//
// Which of two members of one name a reader takes is the reader's choice, so a search for
// what a file holds looks behind all of them, and what it finds behind a doubled key is
// never edited: removing an entry there could change which member the harness reads.
func (d *jsonDoc) reach(path ...string) (found []*jsonNode, doubled string) {
	found = []*jsonNode{d.root}
	for _, key := range path {
		var next []*jsonNode
		for _, n := range found {
			if n.kind != jsonObject {
				continue
			}
			members := n.all(key)
			if len(members) > 1 && doubled == "" {
				doubled = key
			}
			next = append(next, members...)
		}
		found = next
	}
	return found, doubled
}
