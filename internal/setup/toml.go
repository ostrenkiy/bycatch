package setup

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

// This file reads TOML: the project file and the Codex config file, which init looks
// into and never writes. Both may come from anyone, and the reader has to get through
// whatever they hold in time and memory that grow with the size of the file and no
// faster.
//
// The TOML library this program uses elsewhere does not: for every key it builds the
// whole path of names that leads to the key, so a table with a long name and many keys,
// keys with many parts, and inline tables inside one another all cost the square of what
// they measure. A hundred kilobytes of any of them take gigabytes of memory, and no count
// of brackets or dots that an ordinary file passes keeps such a file out. So init reads
// these two files itself.
//
// The reader takes the whole syntax, TOML 1.0 and what 1.1 adds to it (line breaks and a
// last comma in an inline table, the escapes \e and \x, a time without seconds), so that
// it reads what Codex reads. It keeps text as text and every other value as it is
// written, since init asks for nothing but names, tables and text. Every byte is looked
// at a bounded number of times, a table is found by walking down from the top and never
// by spelling its path, and nothing recurses deeper than tomlMaxDepth. Where it is unsure
// whether TOML allows something it allows it: a file that Codex refuses stops Codex, and
// one that Codex reads must not be a blank to init.

// The two things a file may not have more of than any real file does. Values inside one
// another are read by a function that calls itself, and a table is made for every part of
// a key.
const (
	tomlMaxDepth = 100 // arrays and inline tables inside one another
	tomlMaxParts = 100 // the parts of one key or table name
)

// tomlBound is a TOML file beyond one of those bounds: it was not read to the end.
type tomlBound struct{ what string }

func (e *tomlBound) Error() string {
	return "it " + e.what + ", far more than a file of its kind has"
}

var (
	errTOMLDepth = &tomlBound{fmt.Sprintf("holds values more than %d deep inside one another", tomlMaxDepth)}
	errTOMLParts = &tomlBound{fmt.Sprintf("has a key of more than %d parts", tomlMaxParts)}
)

// unreadTOML reports whether a file was given up on for its size in one of those
// measures, which says nothing about whether it is TOML.
func unreadTOML(err error) bool {
	var bound *tomlBound
	return errors.As(err, &bound)
}

// tomlError is where a file stops being TOML as this reader knows it. The message never
// repeats what the file says, so it is as short as it looks.
type tomlError struct {
	line int
	msg  string
}

func (e *tomlError) Error() string { return fmt.Sprintf("line %d: %s", e.line, e.msg) }

// How a table came to be, which decides what may still be added to it.
type tomlKind uint8

const (
	tomlImplicit tomlKind = iota // on the way to a table that a header names
	tomlHeader                   // named by a header, or the document itself
	tomlDotted                   // by a key with a dot in it
	tomlInline                   // written out as a value: complete as it stands
)

// tomlTable is one table. A value in it is text (string), another kind of value as it
// is written (tomlScalar), an array ([]any), a table (*tomlTable) or an array of tables
// (*tomlTables). The methods take a nil table as an empty one, so a path through a
// document can be followed without asking at every step.
type tomlTable struct {
	kind tomlKind
	vals map[string]any
}

// tomlTables is an array of tables: what [[name]] headers add to.
type tomlTables struct{ items []*tomlTable }

// tomlScalar is a number, a truth value, a date or a time, as the file writes it.
type tomlScalar string

func (t *tomlTable) set(key string, v any) {
	if t.vals == nil {
		t.vals = map[string]any{}
	}
	t.vals[key] = v
}

// has reports whether the table has the key.
func (t *tomlTable) has(key string) bool {
	if t == nil {
		return false
	}
	_, ok := t.vals[key]
	return ok
}

// text returns the value of key when it is text.
func (t *tomlTable) text(key string) (string, bool) {
	if t == nil {
		return "", false
	}
	s, ok := t.vals[key].(string)
	return s, ok
}

// on reports whether a key is there and true.
func (t *tomlTable) on(key string) bool {
	if t == nil {
		return false
	}
	return t.vals[key] == tomlScalar("true")
}

// table returns the table under key, or nil.
func (t *tomlTable) table(key string) *tomlTable {
	if t == nil {
		return nil
	}
	sub, _ := t.vals[key].(*tomlTable)
	return sub
}

// list returns the items under key: of an array, or of an array of tables.
func (t *tomlTable) list(key string) []any {
	if t == nil {
		return nil
	}
	switch v := t.vals[key].(type) {
	case []any:
		return v
	case *tomlTables:
		out := make([]any, len(v.items))
		for i, item := range v.items {
			out[i] = item
		}
		return out
	}
	return nil
}

// names returns the keys of the table, in no order.
func (t *tomlTable) names() []string {
	if t == nil {
		return nil
	}
	out := make([]string, 0, len(t.vals))
	for key := range t.vals {
		out = append(out, key)
	}
	return out
}

// decodeTOML reads a TOML document that may come from anyone.
func decodeTOML(data []byte) (doc *tomlTable, err error) {
	if !utf8.Valid(data) {
		return nil, &tomlError{line: 1 + bytes.Count(data[:validPrefix(data)], []byte("\n")), msg: "the file is not UTF-8 text"}
	}
	p := &tomlReader{src: bytes.TrimPrefix(data, []byte(bom)), root: &tomlTable{kind: tomlHeader}}
	defer func() {
		switch stop := recover().(type) {
		case nil:
		case tomlStop:
			doc, err = nil, stop.err
		default:
			panic(stop)
		}
	}()
	p.document()
	return p.root, nil
}

// validPrefix is how many bytes of data are UTF-8 before the first that is not.
func validPrefix(data []byte) int {
	for i := 0; i < len(data); {
		r, size := utf8.DecodeRune(data[i:])
		if r == utf8.RuneError && size == 1 {
			return i
		}
		i += size
	}
	return len(data)
}

type tomlReader struct {
	src   []byte
	pos   int
	depth int // how many arrays and inline tables the reader is inside
	root  *tomlTable
}

// tomlStop carries the reader's error up through its calls.
type tomlStop struct{ err error }

func (p *tomlReader) fail(msg string) {
	at := min(p.pos, len(p.src))
	panic(tomlStop{&tomlError{line: 1 + bytes.Count(p.src[:at], []byte("\n")), msg: msg}})
}

func (p *tomlReader) eof() bool { return p.pos >= len(p.src) }

// peek is the next byte, or 0 at the end of the file. A file holds no 0 byte anywhere
// that the reader would take it for the end: control characters are refused where they
// stand.
func (p *tomlReader) peek() byte {
	if p.pos < len(p.src) {
		return p.src[p.pos]
	}
	return 0
}

func (p *tomlReader) at(text string) bool {
	return bytes.HasPrefix(p.src[p.pos:], []byte(text))
}

// blank skips spaces and tabs.
func (p *tomlReader) blank() {
	for c := p.peek(); c == ' ' || c == '\t'; c = p.peek() {
		p.pos++
	}
}

// newline takes a line ending, if one is next.
func (p *tomlReader) newline() bool {
	switch {
	case p.peek() == '\n':
		p.pos++
	case p.at("\r\n"):
		p.pos += 2
	default:
		return false
	}
	return true
}

// control reports whether a byte is a control character that may stand nowhere in a file
// but as part of a line ending.
func control(c byte) bool { return c < 0x20 && c != '\t' || c == 0x7f }

// comment takes a comment, if one is next, up to the end of its line.
func (p *tomlReader) comment() {
	if p.peek() != '#' {
		return
	}
	for !p.eof() && p.peek() != '\n' && !p.at("\r\n") {
		if control(p.peek()) {
			p.fail("a comment holds a control character")
		}
		p.pos++
	}
}

// filler skips everything that may stand between the values of an array or the members
// of an inline table: space, line endings and comments.
func (p *tomlReader) filler() {
	for {
		p.blank()
		switch {
		case p.peek() == '#':
			p.comment()
		case !p.newline():
			return
		}
	}
}

// document reads the file: one header or one key with its value to a line.
func (p *tomlReader) document() {
	table := p.root
	for {
		p.blank()
		switch {
		case p.eof():
			return
		case p.newline():
			continue
		case p.peek() == '#':
		case p.peek() == '[':
			table = p.header()
		default:
			p.pair(table)
		}
		p.blank()
		p.comment()
		if !p.eof() && !p.newline() {
			p.fail("something follows where the line should end")
		}
	}
}

// header reads [name] or [[name]] and returns the table that the lines below it fill.
func (p *tomlReader) header() *tomlTable {
	p.pos++
	array := p.peek() == '['
	if array {
		p.pos++
	}
	parts := p.key()
	if p.peek() != ']' || array && !p.at("]]") {
		p.fail("a table name is not closed")
	}
	p.pos++
	if array {
		p.pos++
	}

	t := p.root
	for _, part := range parts[:len(parts)-1] {
		switch next := t.vals[part].(type) {
		case nil:
			made := &tomlTable{kind: tomlImplicit}
			t.set(part, made)
			t = made
		case *tomlTable:
			if next.kind == tomlInline {
				p.fail("a table name leads into a table that was written out as a value")
			}
			t = next
		case *tomlTables:
			t = next.items[len(next.items)-1]
		default:
			p.fail("a table name leads through a key that is not a table")
		}
	}
	last := parts[len(parts)-1]
	switch there := t.vals[last].(type) {
	case nil:
		made := &tomlTable{kind: tomlHeader}
		if array {
			t.set(last, &tomlTables{items: []*tomlTable{made}})
		} else {
			t.set(last, made)
		}
		return made
	case *tomlTable:
		if array || there.kind != tomlImplicit {
			p.fail("a table is defined twice")
		}
		there.kind = tomlHeader
		return there
	case *tomlTables:
		if !array {
			p.fail("a table has the name of an array of tables")
		}
		made := &tomlTable{kind: tomlHeader}
		there.items = append(there.items, made)
		return made
	}
	p.fail("a table has the name of a key that is not a table")
	return nil
}

// pair reads `key = value` into a table. The parts of a dotted key lead through tables
// that such keys make; they do not reach into a table that has a header of its own, nor
// into one that was written out as a value.
func (p *tomlReader) pair(t *tomlTable) {
	parts := p.key()
	if p.peek() != '=' {
		p.fail("a key is not followed by '='")
	}
	p.pos++
	p.blank()
	v := p.value()
	for _, part := range parts[:len(parts)-1] {
		switch next := t.vals[part].(type) {
		case nil:
			made := &tomlTable{kind: tomlDotted}
			t.set(part, made)
			t = made
		case *tomlTable:
			if next.kind == tomlHeader || next.kind == tomlInline {
				p.fail("a key reaches into a table that is defined elsewhere")
			}
			t = next
		default:
			p.fail("a key leads through a key that is not a table")
		}
	}
	last := parts[len(parts)-1]
	if t.has(last) {
		p.fail("a key is defined twice")
	}
	t.set(last, v)
}

// key reads the parts of a key or a table name, and the space after it.
func (p *tomlReader) key() []string {
	var parts []string
	for {
		p.blank()
		if len(parts) == tomlMaxParts {
			panic(tomlStop{errTOMLParts})
		}
		switch c := p.peek(); {
		case p.at(`"""`) || p.at(`'''`):
			p.fail("a key is written as text of several lines")
		case c == '"':
			parts = append(parts, p.basic())
		case c == '\'':
			parts = append(parts, p.literal())
		default:
			from := p.pos
			for c := p.peek(); c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-'; c = p.peek() {
				p.pos++
			}
			if p.pos == from {
				p.fail("a key was expected")
			}
			parts = append(parts, string(p.src[from:p.pos]))
		}
		p.blank()
		if p.peek() != '.' {
			return parts
		}
		p.pos++
	}
}

// value reads one value.
func (p *tomlReader) value() any {
	switch c := p.peek(); {
	case p.at(`"""`):
		return p.basicLines()
	case c == '"':
		return p.basic()
	case p.at(`'''`):
		return p.literalLines()
	case c == '\'':
		return p.literal()
	case c == '[':
		return p.array()
	case c == '{':
		return p.inline()
	}
	return p.scalar()
}

// deeper counts one more array or inline table around what is read next.
func (p *tomlReader) deeper() {
	if p.depth++; p.depth > tomlMaxDepth {
		panic(tomlStop{errTOMLDepth})
	}
}

func (p *tomlReader) array() any {
	p.deeper()
	defer func() { p.depth-- }()
	p.pos++
	items := []any{}
	for {
		p.filler()
		if p.peek() == ']' {
			p.pos++
			return items
		}
		if p.eof() {
			p.fail("an array is not closed")
		}
		items = append(items, p.value())
		p.filler()
		switch p.peek() {
		case ',':
			p.pos++
		case ']':
		default:
			p.fail("the values of an array are not set apart by ','")
		}
	}
}

func (p *tomlReader) inline() any {
	p.deeper()
	defer func() { p.depth-- }()
	p.pos++
	t := &tomlTable{kind: tomlDotted}
	for {
		p.filler()
		if p.peek() == '}' {
			p.pos++
			// Nothing is added to it from here on, nor to the tables its keys made, which
			// can only be reached through it.
			t.kind = tomlInline
			return t
		}
		if p.eof() {
			p.fail("an inline table is not closed")
		}
		p.pair(t)
		p.filler()
		switch p.peek() {
		case ',':
			p.pos++
		case '}':
		default:
			p.fail("the members of an inline table are not set apart by ','")
		}
	}
}

// tomlMaxScalar is more bytes than a number or a date with a time is ever written in.
const tomlMaxScalar = 128

// scalar reads a value that is not text, an array or a table: a truth value, a number in
// one of its forms, a date, a time, or both.
func (p *tomlReader) scalar() any {
	from := p.pos
	word := func() {
		for c := p.peek(); c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '+' || c == '-' || c == '_' || c == '.' || c == ':'; c = p.peek() {
			if p.pos++; p.pos-from > tomlMaxScalar {
				p.pos = from
				p.fail("a value is neither text nor a number, a date, an array or a table")
			}
		}
	}
	word()
	// A date and a time may be set apart by one space.
	if p.pos-from == len("2006-01-02") && p.peek() == ' ' && p.pos+1 < len(p.src) && p.src[p.pos+1] >= '0' && p.src[p.pos+1] <= '9' {
		p.pos++
		word()
	}
	if p.pos == from {
		p.fail("a value was expected")
	}
	v := string(p.src[from:p.pos])
	if v != "true" && v != "false" && !tomlNumber(v) && !tomlDateTime(v) {
		p.pos = from
		p.fail("a value is neither text nor a number, a date, an array or a table")
	}
	return tomlScalar(v)
}

// tomlNumber reports whether a word has the form of a number. Whether the number fits a
// machine is not looked at; init does not use it.
func tomlNumber(s string) bool {
	body := strings.TrimLeft(s[:1], "+-") + s[1:]
	if body == "inf" || body == "nan" {
		return true
	}
	if body == s {
		for prefix, digits := range map[string]string{"0x": "0123456789abcdefABCDEF", "0o": "01234567", "0b": "01"} {
			if rest, ok := strings.CutPrefix(s, prefix); ok {
				return rest != "" && digitRun(rest, digits) == len(rest)
			}
		}
	}
	const decimal = "0123456789"
	n := digitRun(body, decimal)
	if n == 0 || n > 1 && body[0] == '0' {
		return false
	}
	body = body[n:]
	if strings.HasPrefix(body, ".") {
		if n = digitRun(body[1:], decimal); n == 0 {
			return false
		}
		body = body[1+n:]
	}
	if body != "" && (body[0] == 'e' || body[0] == 'E') {
		body = body[1:]
		if body != "" && (body[0] == '+' || body[0] == '-') {
			body = body[1:]
		}
		if n = digitRun(body, decimal); n == 0 {
			return false
		}
		body = body[n:]
	}
	return body == ""
}

// digitRun is how many bytes at the start of s are digits of a number: digits, with a
// single underscore allowed between two of them.
func digitRun(s, digits string) int {
	n := 0
	for i := 0; i < len(s); i++ {
		switch {
		case strings.IndexByte(digits, s[i]) >= 0:
			n = i + 1
		case s[i] == '_' && n == i && i > 0:
			// It counts only if a digit follows.
		default:
			return n
		}
	}
	return n
}

// tomlDateTime reports whether a word has the form of a date, a time, or a date and a
// time with or without an offset. Whether the day exists is not looked at.
func tomlDateTime(s string) bool {
	rest, dated := cutForm(s, "0000-00-00")
	if dated {
		if rest == "" {
			return true
		}
		if rest[0] != 'T' && rest[0] != 't' && rest[0] != ' ' {
			return false
		}
		rest = rest[1:]
	}
	rest, ok := cutForm(rest, "00:00")
	if !ok {
		return false
	}
	if seconds, ok := cutForm(rest, ":00"); ok {
		rest = seconds
		if strings.HasPrefix(rest, ".") {
			n := len(rest[1:]) - len(strings.TrimLeft(rest[1:], "0123456789"))
			if n == 0 {
				return false
			}
			rest = rest[1+n:]
		}
	}
	switch {
	case rest == "":
		return true
	case !dated:
		return false // a time of day has no offset
	case rest == "Z" || rest == "z":
		return true
	case rest[0] != '+' && rest[0] != '-':
		return false
	}
	rest, ok = cutForm(rest[1:], "00:00")
	return ok && rest == ""
}

// cutForm takes from the start of s what has the given form, in which a 0 stands for any
// digit and every other character for itself.
func cutForm(s, form string) (rest string, ok bool) {
	if len(s) < len(form) {
		return s, false
	}
	for i := 0; i < len(form); i++ {
		if form[i] == '0' && (s[i] < '0' || s[i] > '9') || form[i] != '0' && s[i] != form[i] {
			return s, false
		}
	}
	return s[len(form):], true
}

// basic reads "text" on one line, with its escapes.
func (p *tomlReader) basic() string {
	p.pos++
	var text []byte
	for {
		switch c := p.peek(); {
		case p.eof() || control(c):
			p.fail("text in double quotes is not closed on its line")
		case c == '"':
			p.pos++
			return string(text)
		case c == '\\':
			p.pos++
			text = utf8.AppendRune(text, p.escape())
		default:
			text = append(text, c)
			p.pos++
		}
	}
}

// literal reads 'text' on one line, which has no escapes.
func (p *tomlReader) literal() string {
	p.pos++
	from := p.pos
	for {
		switch c := p.peek(); {
		case p.eof() || control(c):
			p.fail("text in single quotes is not closed on its line")
		case c == '\'':
			p.pos++
			return string(p.src[from : p.pos-1])
		}
		p.pos++
	}
}

// quotes takes a run of the quote character inside text of several lines and reports
// whether the text ends with it: three end it, and up to two more before those are part
// of the text.
func (p *tomlReader) quotes(quote byte, text []byte) (rest []byte, closed bool) {
	n := 0
	for p.peek() == quote && n < 6 {
		p.pos++
		n++
	}
	switch {
	case n < 3:
		return append(text, bytes.Repeat([]byte{quote}, n)...), false
	case n > 5:
		p.fail("text of several lines ends with more quotes than close it")
	}
	return append(text, bytes.Repeat([]byte{quote}, n-3)...), true
}

// basicLines reads text of several lines in double quotes.
func (p *tomlReader) basicLines() string {
	p.pos += 3
	p.newline()
	var text []byte
	for {
		switch c := p.peek(); {
		case p.eof():
			p.fail("text of several lines is not closed")
		case c == '"':
			var closed bool
			if text, closed = p.quotes('"', text); closed {
				return string(text)
			}
		case c == '\\':
			p.pos++
			// A backslash at the end of a line takes the line ending and the white space
			// of the lines that follow with it.
			mark := p.pos
			p.blank()
			if p.newline() {
				for p.blank(); p.newline(); p.blank() {
				}
				continue
			}
			p.pos = mark
			text = utf8.AppendRune(text, p.escape())
		case p.at("\r\n"):
			text = append(text, '\r', '\n')
			p.pos += 2
		case c != '\n' && control(c):
			p.fail("text holds a control character")
		default:
			text = append(text, c)
			p.pos++
		}
	}
}

// literalLines reads text of several lines in single quotes, which has no escapes.
func (p *tomlReader) literalLines() string {
	p.pos += 3
	p.newline()
	var text []byte
	for {
		switch c := p.peek(); {
		case p.eof():
			p.fail("text of several lines is not closed")
		case c == '\'':
			var closed bool
			if text, closed = p.quotes('\'', text); closed {
				return string(text)
			}
		case p.at("\r\n"):
			text = append(text, '\r', '\n')
			p.pos += 2
		case c != '\n' && control(c):
			p.fail("text holds a control character")
		default:
			text = append(text, c)
			p.pos++
		}
	}
}

// escape reads what follows a backslash in text.
func (p *tomlReader) escape() rune {
	c := p.peek()
	p.pos++
	switch c {
	case 'b':
		return '\b'
	case 't':
		return '\t'
	case 'n':
		return '\n'
	case 'f':
		return '\f'
	case 'r':
		return '\r'
	case 'e':
		return 0x1b
	case '"', '\\':
		return rune(c)
	case 'x':
		return p.hex(2)
	case 'u':
		return p.hex(4)
	case 'U':
		return p.hex(8)
	}
	p.pos--
	p.fail("text holds an escape that TOML does not have")
	return 0
}

// hex reads the digits of a numbered escape.
func (p *tomlReader) hex(digits int) rune {
	var r rune
	for i := 0; i < digits; i++ {
		c := p.peek()
		switch {
		case c >= '0' && c <= '9':
			r = r<<4 | rune(c-'0')
		case c >= 'a' && c <= 'f':
			r = r<<4 | rune(c-'a'+10)
		case c >= 'A' && c <= 'F':
			r = r<<4 | rune(c-'A'+10)
		default:
			p.fail("a numbered escape is cut short")
		}
		p.pos++
	}
	if !utf8.ValidRune(r) {
		p.fail("a numbered escape names no character")
	}
	return r
}
