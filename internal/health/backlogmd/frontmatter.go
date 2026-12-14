package backlogmd

import (
	"strings"
)

// front is the frontmatter of a task file: its top-level keys, each with one text value
// or a list of them. It is read by a small linear reader of its own. Task files come
// from repositories nobody here wrote, the frontmatter in them is a narrow part of YAML
// that one tool writes, and some of what that tool has written over the years is not
// YAML at all (assignee: @name). A general parser would refuse those files and brings
// more than is needed.
type front map[string][]string

// text is the single value of a key, "" when the key is missing or a list.
func (f front) text(key string) string {
	if v := f[key]; len(v) == 1 {
		return v[0]
	}
	return ""
}

// splitFront cuts a file into its frontmatter and its body. ok is false when the file
// does not begin with a frontmatter block.
func splitFront(src string) (head, body string, ok bool) {
	src = strings.TrimPrefix(src, "\xef\xbb\xbf")
	src = strings.ReplaceAll(src, "\r\n", "\n")
	rest := strings.TrimLeft(src, "\n")
	if !strings.HasPrefix(rest, "---") {
		return "", src, false
	}
	nl := strings.IndexByte(rest, '\n')
	if nl < 0 || strings.TrimSpace(rest[:nl]) != "---" {
		return "", src, false
	}
	rest = rest[nl+1:]
	for at := 0; at <= len(rest); {
		end := strings.IndexByte(rest[at:], '\n')
		line := rest[at:]
		next := len(rest) + 1
		if end >= 0 {
			line, next = rest[at:at+end], at+end+1
		}
		if t := strings.TrimRight(line, " \t"); t == "---" || t == "..." {
			return rest[:at], rest[min(next, len(rest)):], true
		}
		at = next
	}
	return "", src, false
}

// parseFront reads the keys of a frontmatter block. Nested mappings are passed over.
func parseFront(head string) front {
	f := front{}
	lines := strings.Split(head, "\n")
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		if line == "" || line[0] == ' ' || line[0] == '\t' || line[0] == '#' || line[0] == '-' {
			continue
		}
		colon := strings.IndexByte(line, ':')
		if colon <= 0 || (colon+1 < len(line) && line[colon+1] != ' ' && line[colon+1] != '\t') {
			continue
		}
		key := strings.TrimSpace(line[:colon])
		val := strings.TrimSpace(line[colon+1:])

		// What belongs to this key on the lines below: everything indented, and list
		// items, which the tool also writes at the key's own column.
		var under []string
		for i+1 < len(lines) {
			n := lines[i+1]
			if strings.TrimSpace(n) != "" && n[0] != ' ' && n[0] != '\t' && !strings.HasPrefix(n, "- ") && n != "-" {
				break
			}
			under = append(under, n)
			i++
		}

		switch {
		case val == "" || val == "[]":
			vals := []string{}
			for _, u := range under {
				u = strings.TrimSpace(u)
				if u == "-" {
					continue
				}
				if item, ok := strings.CutPrefix(u, "- "); ok {
					if s := scalar(item); s != "" {
						vals = append(vals, s)
					}
				}
			}
			f[key] = vals
		case val[0] == '[':
			f[key] = inlineList(val)
		case val[0] == '|' || val[0] == '>':
			// A block scalar: the tool's writer folds a long title this way.
			var parts []string
			for _, u := range under {
				if u = strings.TrimSpace(u); u != "" {
					parts = append(parts, u)
				}
			}
			sep := " "
			if val[0] == '|' {
				sep = "\n"
			}
			f[key] = []string{strings.Join(parts, sep)}
		default:
			// A plain or quoted scalar that runs on over indented lines.
			for _, u := range under {
				if u = strings.TrimSpace(u); u != "" && !strings.HasPrefix(u, "- ") {
					val += " " + u
				}
			}
			f[key] = []string{scalar(val)}
		}
	}
	return f
}

// scalar reads one value: quoted either way, or plain.
func scalar(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 {
		switch {
		case s[0] == '\'' && s[len(s)-1] == '\'':
			return strings.ReplaceAll(s[1:len(s)-1], "''", "'")
		case s[0] == '"' && s[len(s)-1] == '"':
			return unescape(s[1 : len(s)-1])
		}
	}
	// A comment after a plain value.
	if i := strings.Index(s, " #"); i >= 0 {
		s = strings.TrimSpace(s[:i])
	}
	if s == "null" || s == "~" {
		return ""
	}
	return s
}

func unescape(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' || i+1 == len(s) {
			b.WriteByte(s[i])
			continue
		}
		i++
		switch s[i] {
		case 'n':
			b.WriteByte('\n')
		case 't':
			b.WriteByte('\t')
		default: // \" and \\ and anything else: the character itself
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

// inlineList reads [a, "b, c", 'd'].
func inlineList(s string) []string {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "[")
	s = strings.TrimSuffix(s, "]")
	out := []string{}
	var quote byte
	start := 0
	add := func(part string) {
		if v := scalar(part); v != "" {
			out = append(out, v)
		}
	}
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case quote != 0:
			if c == '\\' && quote == '"' {
				i++
			} else if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == ',':
			add(s[start:i])
			start = i + 1
		}
	}
	add(s[start:])
	return out
}
