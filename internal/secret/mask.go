package secret

import (
	"regexp"
	"strings"
	"unicode"
)

// Hidden stands where a secret was.
const Hidden = "[hidden]"

// A place is where a secret can stand in a text: the group of the expression that holds it.
// Everything else of the match stays.
type place struct {
	re    *regexp.Regexp
	group int
	is    func(string) bool // nil: always
	named bool              // only where one of names is
}

var places = []place{
	{regexp.MustCompile(`(?s)-----BEGIN [A-Z ]*PRIVATE KEY(?: BLOCK)?-----.*?(?:-----END [A-Z ]*PRIVATE KEY(?: BLOCK)?-----|$)`), 0, nil, false},
	{regexp.MustCompile(`(?i)https://(?:hooks\.slack\.com/(?:services|workflows)|(?:\w+\.)?discord(?:app)?\.com/api/webhooks)/(\S+)`), 1, nil, false},
	{regexp.MustCompile(`(?i)\b[a-z][a-z0-9+.-]*://([^\s/@"'<>]+)@`), 1, nil, false},
	// Keys that say by their first letters what they are.
	{regexp.MustCompile(`\b(?:sk[-_]|rk_|pk_live_|gh[pousr]_|github_pat_|glpat-|xox[a-z]-|xapp-|npm_|pypi-|AKIA|ASIA|AIza|ya29\.|hf_|lin_api_|lin_oauth_|ntn_|secret_|dop_v1_|SG\.|shpat_|whsec_|figd_|ATATT|eyJ)[A-Za-z0-9_\-./+=]{10,}`), 0, hasDigit, false},
	{regexp.MustCompile(`\b[0-9]{8,10}:[A-Za-z0-9_-]{35}\b`), 0, nil, false},
	{regexp.MustCompile(`(?i)\b(?:bearer|basic)\s+([a-z0-9._~+/=-]{12,})`), 1, nil, false},
	// Words that are a secret together: only the line's end says where they stop.
	{regexp.MustCompile(`(?i)\b(?:passphrase|seed phrase|recovery (?:phrase|key|codes?)|mnemonic)["']?\s*(?::|=|\bis\b)\s*([^\n]+)`), 1, nil, false},
	// Behind a name for one: a quoted text with everything in it, or one word.
	{regexp.MustCompile(`(?i)(?:` + names + `)[\w-]*["'` + "`" + `]*\s*(?::=|=>|=|:|\bis\b|\bwas\b|\blautet\b|\bist\b|это|\bes\b|\best\b)\s*("[^"\n]+"|'[^'\n]+'|` + "`[^`\\n]+`" + `)`), 1, nil, true},
	{named, 1, value, true},
	{flagged, 1, value, true},
	{regexp.MustCompile(`\b[0-9a-fA-F]{32,}\b`), 0, nil, false},
	{regexp.MustCompile(`[A-Za-z0-9_+/=-]{20,}`), 0, mixed, false},
	{run, 0, random, false},
}

// Mask is for a reader who needs the rest of the text: it puts Hidden in the place of every secret
// that it recognises. It also returns the secrets, so that a caller with more texts of the same
// origin can hide them there too.
//
// An expression can be wrong about where a secret ends. So what is left is looked at once more as
// Likely does, and a line that still looks like one goes as a whole.
func Mask(text string) (masked string, found []string) {
	if alone := strings.TrimSpace(text); typedAlone(alone) {
		return Hidden, []string{alone}
	}
	name := hasName(text)
	for _, p := range places {
		if p.named && !name {
			continue
		}
		text = p.hide(text, func(s string) { found = append(found, s) })
	}
	if !stillLikely(text) {
		return text, found
	}
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		if stillLikely(line) {
			lines[i] = Hidden
			found = append(found, strings.TrimSpace(line))
		}
	}
	if text = strings.Join(lines, "\n"); stillLikely(text) {
		return Hidden, append(found, strings.TrimSpace(text))
	}
	return text, found
}

// stillLikely is Likely for a text in which secrets are hidden already.
func stillLikely(text string) bool { return Likely(strings.ReplaceAll(text, Hidden, "$")) }

func (p place) hide(text string, found func(string)) string {
	var b strings.Builder
	done := 0
	for _, m := range p.re.FindAllStringSubmatchIndex(text, -1) {
		from, to := m[2*p.group], m[2*p.group+1]
		if from < done {
			continue
		}
		whole := text[from:to]
		// Quotes and the full stop or bracket behind a word belong to the sentence.
		s := strings.TrimLeft(strings.TrimRight(whole, "\"'`.,;:)]}"), "\"'`")
		if s == "" || strings.Contains(s, Hidden) || p.is != nil && !p.is(whole) {
			continue
		}
		at := from + strings.Index(whole, s)
		b.WriteString(text[done:at])
		b.WriteString(Hidden)
		done = at + len(s)
		found(s)
	}
	if done == 0 {
		return text
	}
	b.WriteString(text[done:])
	return b.String()
}

// Elsewhere hides secrets that were recognised in one text wherever they stand in another. Short
// ones and plain words are left alone: they would take ordinary text with them.
func Elsewhere(text string, found []string) (masked string, hidden int) {
	for _, s := range found {
		if len(s) < 6 || !looksChosen(s) {
			continue
		}
		if n := strings.Count(text, s); n > 0 {
			text, hidden = strings.ReplaceAll(text, s, Hidden), hidden+n
		}
	}
	return text, hidden
}

func hasDigit(s string) bool { return strings.ContainsAny(s, "0123456789") }

type classes struct{ lower, upper, digit, symbol, strong bool }

func classesOf(s string) (c classes) {
	for _, r := range s {
		switch {
		case unicode.IsDigit(r):
			c.digit = true
		case unicode.IsUpper(r):
			c.upper = true
		case unicode.IsLetter(r):
			c.lower = true
		default:
			c.symbol = true
			c.strong = c.strong || !strings.ContainsRune(`-.,_:;()'"`, r)
		}
	}
	return c
}

// looksChosen tells a password from the next word of a sentence ("the password is wrong").
func looksChosen(s string) bool {
	s = strings.TrimRight(s, ".,;:!?)]}")
	if len(s) < 4 {
		return false
	}
	c := classesOf(s)
	return c.digit || c.strong || c.lower && c.upper && s != strings.ToUpper(s[:1])+strings.ToLower(s[1:])
}

// mixed counts how often a run changes between small letters, capitals and digits, as random
// does, for runs that can also be a path, a date or the id of a session.
func mixed(s string) bool {
	c := classesOf(s)
	if !c.lower || !c.upper || !c.digit {
		return false
	}
	class := func(b byte) int {
		switch {
		case b >= '0' && b <= '9':
			return 1
		case b >= 'A' && b <= 'Z':
			return 2
		case b >= 'a' && b <= 'z':
			return 3
		}
		return 0
	}
	changes := 0
	for i := 1; i < len(s); i++ {
		if a, b := class(s[i-1]), class(s[i]); a != 0 && b != 0 && a != b {
			changes++
		}
	}
	return changes*10 >= len(s)*3
}

// typedAlone is a message that is one word, and a word that nobody writes: what a person
// sends who was asked for a password.
func typedAlone(s string) bool {
	if len(s) < 8 || len(s) > 128 || strings.ContainsAny(s, " \t\n/\\") || strings.ContainsAny(s[:1], "@#") || strings.Contains(s, Hidden) {
		return false
	}
	c := classesOf(s)
	return c.lower && c.digit && (c.upper || c.strong)
}
