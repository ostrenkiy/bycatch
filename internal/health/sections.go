package health

import "strings"

// criteriaHeading reports whether a heading opens a section that says when the task is
// done: "Acceptance Criteria" and what people write in its place.
func criteriaHeading(h string) bool {
	for _, lead := range []string{"acceptance", "dod", "done when", "done criteria", "success criteria", "exit criteria", "completion criteria"} {
		if h == lead || strings.HasPrefix(h, lead+" ") || strings.HasPrefix(h, lead+":") {
			return true
		}
	}
	return false
}

// Sections splits the Markdown written about an item into what is written about it and its completion
// criteria, the same way for every store whose items are written in Markdown. Headings,
// comment markers and a "Definition of Done" section are left out: that section is a
// project's standing checklist, copied into every task, and says nothing about this
// one. In a criteria section each list item is a criterion; a section written as prose
// is read line by line.
func Sections(body string) (text string, criteria []string) {
	const (
		prose = iota
		acceptance
		doneDef
	)
	in := prose
	fenced := false
	var b strings.Builder
	var listed, lines []string // of the criteria section being read
	closeSection := func() {
		if len(listed) > 0 {
			criteria = append(criteria, listed...)
		} else {
			criteria = append(criteria, lines...)
		}
		listed, lines = nil, nil
	}
	for _, line := range strings.Split(body, "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~") {
			fenced = !fenced
			continue
		}
		if !fenced && strings.HasPrefix(t, "#") {
			closeSection()
			h := strings.ToLower(strings.TrimSpace(strings.TrimLeft(t, "#")))
			switch {
			case strings.HasPrefix(h, "definition of done"):
				in = doneDef
			case criteriaHeading(h):
				in = acceptance
			default:
				in = prose
			}
			continue
		}
		if strings.HasPrefix(t, "<!--") && strings.HasSuffix(t, "-->") {
			continue
		}
		switch in {
		case acceptance:
			if c := bullet(t); c != "" {
				listed = append(listed, c)
			} else if t != "" {
				lines = append(lines, t)
			}
		case prose:
			if t != "" {
				b.WriteString(t)
				b.WriteByte('\n')
			}
		}
	}
	closeSection()
	return strings.TrimSpace(b.String()), criteria
}

// bullet reads one criterion: "- [ ] #1 text", "- [x] text", "- text", "1. text". A
// line that is not a list item is not a criterion.
func bullet(t string) string {
	rest := ""
	switch {
	case strings.HasPrefix(t, "- "), strings.HasPrefix(t, "* "), strings.HasPrefix(t, "+ "):
		rest = t[2:]
	default:
		i := 0
		for i < len(t) && t[i] >= '0' && t[i] <= '9' {
			i++
		}
		if i == 0 || i+1 >= len(t) || (t[i] != '.' && t[i] != ')') || t[i+1] != ' ' {
			return ""
		}
		rest = t[i+2:]
	}
	rest = strings.TrimSpace(rest)
	for _, box := range []string{"[ ]", "[x]", "[X]", "[]"} {
		if r, ok := strings.CutPrefix(rest, box); ok {
			rest = strings.TrimSpace(r)
			break
		}
	}
	// The tool numbers its criteria: "#1 text".
	if strings.HasPrefix(rest, "#") {
		i := 1
		for i < len(rest) && rest[i] >= '0' && rest[i] <= '9' {
			i++
		}
		if i > 1 && (i == len(rest) || rest[i] == ' ') {
			rest = strings.TrimSpace(rest[i:])
		}
	}
	return rest
}
