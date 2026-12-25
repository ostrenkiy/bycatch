// Package rank says which entries of a list are worded most like a text (Closest), and what a title is
// about (Words). It holds texts in memory and never says that two are the same work.
package rank

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// token is one word of a text.
type token struct {
	word  string // as written, lower-cased
	norm  string // word in American spelling
	stem  string // Porter stem of norm
	glued bool   // joined to the word before it: snake_case, kebab-case, a.b, a/b or camelCase
	apart bool   // parted from the word before it by a comma, colon, bracket or the like
	ext   bool   // follows a dot, as a file extension does
	tail  bool   // follows an apostrophe: the t of "don't", the s of "user's"
}

// tokenize splits text into lower-cased words. Identifiers and paths fall apart at every
// place a person might equally write a space: punctuation, and camelCase humps
// (loginHandler -> login, handler; HTTPServer -> http, server; getURLs -> get, urls).
func tokenize(text string) []token {
	var toks []token
	rs := []rune(fold(text))
	alnum := func(i int) bool { return unicode.IsLetter(rs[i]) || unicode.IsDigit(rs[i]) }
	digit := func(i int) bool { return i >= 0 && i < len(rs) && unicode.IsDigit(rs[i]) }
	hump := func(i int) bool { // does a new word start at rs[i], inside a run of letters?
		if !unicode.IsUpper(rs[i]) {
			return false
		}
		if !unicode.IsUpper(rs[i-1]) {
			return true // aB, 2B
		}
		if i+1 == len(rs) || !unicode.IsLower(rs[i+1]) {
			return false // inside or at the end of ABC
		}
		plural := rs[i+1] == 's' && (i+2 == len(rs) || !alnum(i+2))
		return !plural // ABc starts a word at B, but URLs is one word
	}
	end := 0 // where the word before ended
	for i := 0; i < len(rs); i++ {
		if !alnum(i) {
			continue
		}
		j := i + 1
		for j < len(rs) && (alnum(j) && !hump(j) || (rs[j] == '.' || rs[j] == ',') && digit(j-1) && digit(j+1)) {
			j++ // a number such as 4.17.21 or 4,000 stays whole
		}
		w, gap := strings.ToLower(string(rs[i:j])), string(rs[end:i])
		t := token{word: w, norm: american(w)}
		t.stem = stem(t.norm)
		t.glued = len(toks) > 0 && strings.Trim(gap, "-_./") == ""
		t.apart = !t.glued && strings.TrimSpace(gap) != ""
		t.ext = t.glued && strings.HasSuffix(gap, ".")
		t.tail = len(toks) > 0 && (gap == "'" || gap == "’")
		toks = append(toks, t)
		i, end = j-1, j
	}
	return toks
}

// accents lists, after each plain letter, the forms of it that carry an accent.
const accents = "a àáâãäåāăą c çćĉċč d ď e èéêëēĕėęě g ĝğġģ h ĥ i ìíîïĩīĭį j ĵ k ķ l ĺļľ n ñńņň " +
	"o òóôõöōŏő r ŕŗř s śŝşšș t ţťț u ùúûüũūŭůűų w ŵ y ýÿŷ z źżž"

// plain maps a lower-case letter with an accent to the letter without it.
var plain = map[rune]rune{}

func init() {
	fs := strings.Fields(accents)
	for i := 0; i < len(fs); i += 2 {
		for _, r := range fs[i+1] {
			plain[r] = rune(fs[i][0])
		}
	}
}

// fold writes text in plain letters: they lose their accents, whether written as one
// character or as a letter and a combining mark, and full-width letters and digits take
// their usual form. Case stays. So the same
// title typed twice is the same words however the keyboard or the clipboard encoded it.
// Bytes that are not valid text are kept as they are.
func fold(text string) string {
	clean := true
	for i := 0; i < len(text) && clean; i++ {
		clean = text[i] < utf8.RuneSelf
	}
	if clean {
		return text
	}
	var b strings.Builder
	for i := 0; i < len(text); {
		r, size := utf8.DecodeRuneInString(text[i:])
		switch {
		case r == utf8.RuneError && size == 1:
			b.WriteByte(text[i])
		case unicode.Is(unicode.Mn, r):
		case r >= 0xFF01 && r <= 0xFF5E:
			b.WriteRune(r - 0xFEE0)
		case plain[r] != 0:
			b.WriteRune(plain[r])
		case plain[unicode.ToLower(r)] != 0:
			b.WriteRune(unicode.ToUpper(plain[unicode.ToLower(r)]))
		default:
			b.WriteRune(r)
		}
		i += size
	}
	return b.String()
}

// american rewrites the regular British -ise spellings (organisation, normalise,
// serialised) to -ize, so that both spellings give one word. Short words are left alone:
// "precise" and "revise" are not verbs in -ize.
func american(w string) string {
	i := strings.LastIndex(w, "is")
	if i < 5 {
		return w
	}
	switch w[i+2:] {
	case "e", "ed", "es", "ing", "er", "ers", "ation", "ations":
		return w[:i] + "iz" + w[i+2:]
	}
	return w
}

// joined writes adjacent words as one: the stems of all but the last, then the last word.
// "time out", "timed out" and "time-outs" all give "timeout" or a word with its stem.
func joined(toks []token) string {
	var b strings.Builder
	for _, t := range toks[:len(toks)-1] {
		b.WriteString(t.stem)
	}
	b.WriteString(toks[len(toks)-1].norm)
	return b.String()
}

// gluedTogether reports whether the words were written without a space between them.
func gluedTogether(toks []token) bool {
	for _, t := range toks[1:] {
		if !t.glued {
			return false
		}
	}
	return true
}

// oneClause reports whether no punctuation parts the words: a phrase does not reach
// across a comma.
func oneClause(toks []token) bool {
	for _, t := range toks[1:] {
		if t.apart {
			return false
		}
	}
	return true
}

// sourceExt are file extensions that say nothing about the work: handlers.go is handlers.
var sourceExt = map[string]bool{"go": true, "js": true, "jsx": true, "ts": true, "tsx": true,
	"py": true, "rb": true, "rs": true, "java": true, "kt": true, "swift": true, "cc": true,
	"cpp": true, "cs": true, "php": true, "sh": true, "md": true, "txt": true}

var (
	concepts = map[string]string{} // stem -> its concept
	exact    = map[string]string{} // word as written -> its concept, for "!" entries
	phrases  = map[string]string{} // stem of the joined words of a phrase -> its concept, or "" to drop it
	stops    = map[string]bool{}   // words and stems that are dropped
)

func init() {
	for _, w := range strings.Fields(stopWords) {
		if exact, ok := strings.CutSuffix(w, "!"); ok {
			stops[exact] = true
		} else {
			stops[w], stops[stem(w)] = true, true
		}
	}
	for _, line := range strings.Split(conceptTable, "\n") {
		if line == "" || line[0] == '#' {
			continue
		}
		entries := strings.Split(line, ", ")
		head := tokenize(entries[0])[0]
		name := "=" + head.word // apart from every stem, so that only listed words belong
		if stops[head.word] {
			name = "" // a group headed by a stop word lists phrases to drop: "follow up"
		}
		for _, e := range entries {
			toks := tokenize(e)
			key := stem(joined(toks))
			switch {
			case strings.HasSuffix(e, "!"):
				exact[toks[0].norm] = name
			case len(toks) > 1:
				phrases[key] = name
			default:
				concepts[key] = name
			}
		}
	}
}

// concept looks one word up in the table: as written first, then by its stem.
func concept(norm, stemmed string) (string, bool) {
	if c, ok := exact[norm]; ok {
		return c, true
	}
	c, ok := concepts[stemmed]
	return c, ok
}

// reading is the term one word stands for: its concept, or else its stem.
func reading(norm, stemmed string) string {
	if c, ok := concept(norm, stemmed); ok {
		return c
	}
	return stemmed
}

// terms turns words into units of meaning, in order: a concept of the table ("=flaky"), or else a
// stemmed word. At each position it reads the longest phrase the concept table knows (up to three
// words, within one clause), else maps the word to its concept when it has one, and drops stop
// words, single characters and source file extensions.
func terms(toks []token) []string {
	var out []string
next:
	for i := 0; i < len(toks); i++ {
		for n := min(3, len(toks)-i); n >= 2; n-- {
			run := toks[i : i+n]
			if !oneClause(run) {
				continue
			}
			whole := joined(run)
			stemmed := stem(whole)
			c, ok := phrases[stemmed]
			if !ok && gluedTogether(run) {
				c, ok = concept(whole, stemmed) // rate-limit, iOS: one word written in pieces
			}
			if !ok && n == 3 && strings.Contains(" it them this that ", " "+run[1].word+" ") {
				c, ok = phrases[stem(joined([]token{run[0], run[2]}))] // "break it up" is "break up"
			}
			if ok {
				if c != "" {
					out = append(out, c)
				}
				i += n - 1
				continue next
			}
		}
		tok := toks[i]
		if tok.tail && len(tok.word) <= 2 {
			continue // 't, 's, 're, 'll: grammar
		}
		if _, listed := exact[tok.norm]; !listed &&
			(stops[tok.word] || stops[tok.stem] || len(tok.stem) < 2 || tok.ext && sourceExt[tok.word]) {
			continue
		}
		if key := reading(tok.norm, tok.stem); key != "" {
			out = append(out, key)
		}
	}
	return out
}
