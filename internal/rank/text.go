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
	hump  bool   // joined to it with nothing in between: the next hump of a camelCase word
	apart bool   // parted from the word before it by a comma, colon, bracket or the like
	ext   bool   // follows a dot, as a file extension does
	caps  bool   // written in capitals throughout: US, IT, A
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
		raw, gap := string(rs[i:j]), string(rs[end:i])
		w := strings.ToLower(raw)
		t := token{word: w, norm: american(w), caps: raw != w && raw == strings.ToUpper(raw)}
		t.stem = stem(t.norm)
		t.glued = len(toks) > 0 && strings.Trim(gap, "-_./") == ""
		t.hump = len(toks) > 0 && gap == ""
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

// fold writes text the way the full-text index reads it, and a little further: letters
// lose their accents, whether written as one character or as a letter and a combining
// mark, and full-width letters and digits take their usual form. Case stays. So the same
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

// indexStems are the words of a text as the full-text index holds them. The index parts
// words at punctuation only and stems each as written, where tokenize also parts
// camelCase, keeps a number whole with its points and stems the American spelling.
func indexStems(toks []token) []string {
	out := make([]string, 0, len(toks))
	for i := 0; i < len(toks); i++ {
		t := toks[i]
		if (i+1 == len(toks) || !toks[i+1].hump) && t.norm == t.word && !strings.ContainsAny(t.word, ".,") {
			out = append(out, t.stem)
			continue
		}
		word := t.word
		for ; i+1 < len(toks) && toks[i+1].hump; i++ {
			word += toks[i+1].word
		}
		for _, part := range strings.FieldsFunc(word, func(r rune) bool { return r == '.' || r == ',' }) {
			out = append(out, stem(part))
		}
	}
	return out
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

// british undoes american: organization gives organisation. It is applied to words in
// American spelling to find how else a stored task may have written them.
func british(w string) string {
	i := strings.LastIndex(w, "iz")
	if i < 5 {
		return w
	}
	switch w[i+2:] {
	case "e", "ed", "es", "ing", "er", "ers", "ation", "ations":
		return w[:i] + "is" + w[i+2:]
	}
	return w
}

// spellings are the words to look for in the index in place of one word: the word in
// American spelling and, where that is another word, in British. The index stems each
// to a stem of its own, and both are the same term here.
func spellings(word string) []string {
	us := american(word)
	if gb := british(us); gb != us {
		return []string{us, gb}
	}
	return []string{us}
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
	concepts  = map[string]string{}     // stem -> its concept
	exact     = map[string]string{}     // word as written -> its concept, for "!" entries
	phrases   = map[string]string{}     // stem of the joined words of a phrase -> its concept
	forms     = map[string][]string{}   // concept -> the ways the table writes it, for search
	formStems = map[string][][]string{} // concept -> the same as the index holds them (indexStems)
	stops     = map[string]bool{}       // words and stems that are dropped
	grammar   = map[string]bool{}       // those of them that are grammar: the first paragraph of stopWords
	adding    = map[string]bool{}       // those that say to bring something about: the last paragraph
)

func init() {
	for i, paragraph := range strings.Split(strings.TrimSpace(stopWords), "\n\n") {
		class := []map[string]bool{grammar, {}, adding}[i]
		for _, w := range strings.Fields(paragraph) {
			if exact, ok := strings.CutSuffix(w, "!"); ok {
				stops[exact], class[exact] = true, true
			} else {
				stops[w], stops[stem(w)] = true, true
				class[w], class[stem(w)] = true, true
			}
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
		seen := map[string]bool{}
		for _, e := range entries {
			toks := tokenize(e)
			key := stem(joined(toks))
			switch {
			case strings.HasSuffix(e, "!"):
				exact[toks[0].norm] = name
			case len(toks) > 1 && adding[head.word]:
				phrases[key] = addMark // dropped, and marked as its head is: "turn on" is "enable"
			case len(toks) > 1:
				phrases[key] = name
			default:
				concepts[key] = name
			}
			// The index stems word by word: one entry stands for its inflections, but
			// "time out" and "timeout" are two different things to search for.
			stems := indexStems(toks)
			if search := strings.Join(stems, " "); !seen[search] {
				seen[search] = true
				forms[name] = append(forms[name], strings.TrimSuffix(e, "!"))
				formStems[name] = append(formStems[name], stems)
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
func reading(norm string) string { return readingOf(norm, stem(norm)) }

// readingOf is reading for a word whose stem is at hand.
func readingOf(norm, stemmed string) string {
	if c, ok := concept(norm, stemmed); ok {
		return c
	}
	return stemmed
}

// term is one unit of meaning in a text: a concept from the table, or else a stemmed word.
type term struct {
	key  string   // the concept ("=flaky"), or the stem
	text string   // the word or phrase as written, lower-cased
	alts []string // what else the word may be read as: see terms
	mark bool     // a dropped word that still marks its place: see marked
}

// addMark is the mark of every word that says to bring something about (add, enable,
// allow, support: the last paragraph of stopWords). They are one mark because they are
// one thing to say; what stands in their place in another title is not.
const addMark = "+add"

// undoes are the terms that say to end or reverse something: to stop it, to undo it
// (revert, roll back) or to bring back what was there (restore, recover). A title that
// says so is other work than one that does not (apart in lexical.go).
var undoes = map[string]bool{"=stop": true, "=revert": true, "=restore": true}

// tokenLimit is the number of words read from a title. No title comes near it; one that
// does is cut off there, so that the work done for one report stays bounded.
const tokenLimit = 96

// prefixes are the combining prefixes that leave the subject of a word unchanged.
var prefixes = []string{"auto", "mis", "multi", "non", "sub"}

// terms turns text into its terms, in order. At each position it reads the longest phrase
// the concept table knows (up to three words, within one clause), else maps the word to
// its concept when it has one, and drops stop words, single characters and source file
// extensions.
//
// A word also gets alternative readings, which count when the other task uses them:
// the word run together with a neighbour ("web socket" is websocket, "GitHub" is github),
// and the base of a word built on a combining prefix (autosave is a save).
func terms(text string) []term {
	var out []term
	for _, t := range termsOf(tokenize(text)) {
		if !t.mark {
			out = append(out, t)
		}
	}
	return out
}

// termsOf is terms for a text that is tokenized already, with the marks left by some of
// the words it drops (marked) at their places among the terms.
func termsOf(toks []token) []term {
	mixed := false // not a title in capitals throughout
	for _, t := range toks {
		mixed = mixed || !t.caps && strings.ToUpper(t.word) != t.word
	}
	var out []term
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
				words := make([]string, n)
				for k, t := range run {
					words[k] = t.word
				}
				if c != "" {
					out = append(out, term{key: c, text: strings.Join(words, " "), mark: c == addMark})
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
			inName := tok.glued || i+1 < len(toks) && toks[i+1].glued
			if m := marked(tok, inName, mixed && (i > 0 || len(tok.word) > 1)); m != "" {
				out = append(out, term{key: m, text: tok.word, mark: true})
			}
			continue
		}
		t := term{key: readingOf(tok.norm, tok.stem), text: tok.word}
		if t.key == "" || t.key == addMark {
			continue
		}
		for _, j := range []int{i - 1, i + 1} {
			if j < 0 || j >= len(toks) {
				continue
			}
			// Not with a neighbour that is a stop word on its own: "speed up load" is not
			// "upload".
			pair, other := toks[min(i, j):max(i, j)+1], toks[j]
			if gluedTogether(pair) || oneClause(pair) && !stops[other.word] && !stops[other.stem] && len(other.word) > 1 {
				t.alts = append(t.alts, reading(joined(pair)))
			}
		}
		for _, p := range prefixes {
			if base, ok := strings.CutPrefix(tok.norm, p); ok && len(base) > 3 && !stops[base] && !stops[stem(base)] {
				t.alts = append(t.alts, reading(base))
			}
		}
		out = append(out, t)
	}
	return out
}

// marked is the mark a dropped word leaves at its place in a title, or "" when it leaves
// none. A mark weighs nothing: it does not make two titles more alike or less. It is
// there for the question whether two titles are other work on the same thing (apart in
// lexical.go: what they say at the same place, which numbers they name, what they say
// to add), which a word can answer although it says nothing about how much they have in
// common:
//
//   - a word that says to bring something about (addMark): "Enable tracing" and "Disable
//     tracing" differ in nothing else;
//   - a word that is plainly a name where it stands: a lone digit or letter (phase 1,
//     shard B), a grammar word in capitals in a title that is not in capitals throughout
//     (the US region, shard A; capitalsTell, which a lone letter that begins the title
//     does not), and any word inside an identifier or a path (inName: TestGetUser is not
//     TestCreateUser).
//
// The other dropped words leave none: "Fix", "Investigate" and "the" are said of any work.
func marked(tok token, inName, capitalsTell bool) string {
	switch {
	case tok.ext && sourceExt[tok.word]:
		return ""
	case inName, tok.caps && capitalsTell && grammar[tok.word]:
		return tok.stem
	case grammar[tok.word]:
		return ""
	case adding[tok.word] || adding[tok.stem]:
		return addMark
	case len(tok.stem) < 2:
		return tok.stem
	}
	return ""
}
