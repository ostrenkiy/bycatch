package rank

import "strings"

// stem reduces an English word to its Porter stem: "failing", "fails" and "failed" all
// become "fail". It is the algorithm the full-text index applies (tokenize = 'porter …'
// in schema.sql), so two words are equal here exactly when a search treats them as equal;
// a test holds the two against each other. The input is lower-case.
func stem(w string) string {
	if len(w) < 3 || len(w) > 64 {
		return w
	}
	b := []byte(w)

	// Step 1a: plurals.
	if n := len(b); b[n-1] == 's' {
		switch {
		case n > 4 && ends(b, "sses"), n > 3 && ends(b, "ies"):
			b = b[:n-2]
		case b[n-2] != 's':
			b = b[:n-1]
		}
	}

	// Step 1b: -eed, -ed, -ing, and the tidying that follows a removed -ed or -ing.
	cut := false
	switch n := len(b); {
	case n > 3 && ends(b, "eed"):
		if measure(b[:n-3]) > 0 {
			b = b[:n-1]
		}
	case n > 2 && ends(b, "ed") && hasVowel(b[:n-2]):
		b, cut = b[:n-2], true
	case n > 3 && ends(b, "ing") && hasVowel(b[:n-3]):
		b, cut = b[:n-3], true
	}
	if cut {
		switch n := len(b); {
		case n > 2 && (ends(b, "at") || ends(b, "bl") || ends(b, "iz")):
			b = append(b, 'e') // conflat(ed) -> conflate
		case n > 1 && b[n-1] == b[n-2] && !strings.ContainsRune("aeioulsz", rune(b[n-1])):
			b = b[:n-1] // hopp(ing) -> hop
		case measure(b) == 1 && endsCVC(b):
			b = append(b, 'e') // fil(ing) -> file
		}
	}

	// Step 1c: a final y after a vowel-bearing stem becomes i.
	if n := len(b); b[n-1] == 'y' && hasVowel(b[:n-1]) {
		b[n-1] = 'i'
	}

	b = rewrite(b, step2, 0)
	b = rewrite(b, step3, 0)
	b = rewrite(b, step4, 1)

	// Step 5: a final e, and a doubled final l.
	if n := len(b); b[n-1] == 'e' {
		if m := measure(b[:n-1]); m > 1 || m == 1 && !endsCVC(b[:n-1]) {
			b = b[:n-1]
		}
	}
	if n := len(b); n > 1 && b[n-1] == 'l' && b[n-2] == 'l' && measure(b[:n-1]) > 1 {
		b = b[:n-1]
	}
	return string(b)
}

// The suffix rules of Porter's steps 2, 3 and 4 as "suffix:replacement". Within a step a
// longer suffix comes before any suffix it ends with.
var (
	step2 = rules("ational:ate tional:tion enci:ence anci:ance izer:ize logi:log bli:ble alli:al " +
		"entli:ent eli:e ousli:ous ization:ize ation:ate ator:ate alism:al iveness:ive " +
		"fulness:ful ousness:ous aliti:al iviti:ive biliti:ble")
	step3 = rules("icate:ic ative: alize:al iciti:ic ical:ic ful: ness:")
	step4 = rules("al: ance: ence: er: ic: able: ible: ant: ement: ment: ent: ion: ou: ism: ate: " +
		"iti: ous: ive: ize:")
)

func rules(s string) [][2]string {
	var out [][2]string
	for _, f := range strings.Fields(s) {
		suffix, repl, _ := strings.Cut(f, ":")
		out = append(out, [2]string{suffix, repl})
	}
	return out
}

// rewrite applies the first rule whose suffix b ends with, when the part before the
// suffix has a measure above min. Porter stops at the first suffix that fits even when
// the measure is too small, so no later rule is tried.
func rewrite(b []byte, rs [][2]string, min int) []byte {
	for _, r := range rs {
		n := len(b) - len(r[0])
		if n <= 0 || !ends(b, r[0]) {
			continue
		}
		if measure(b[:n]) > min && (r[0] != "ion" || b[n-1] == 's' || b[n-1] == 't') {
			return append(b[:n], r[1]...)
		}
		return b
	}
	return b
}

func ends(b []byte, suffix string) bool {
	return len(b) >= len(suffix) && string(b[len(b)-len(suffix):]) == suffix
}

// consonant reports whether b[i] is a consonant. A y is one unless it follows a consonant.
func consonant(b []byte, i int) bool {
	switch b[i] {
	case 'a', 'e', 'i', 'o', 'u':
		return false
	case 'y':
		return i == 0 || !consonant(b, i-1)
	}
	return true
}

// measure is Porter's m: the number of vowel-then-consonant sequences in b.
func measure(b []byte) int {
	m := 0
	for i := 1; i < len(b); i++ {
		if consonant(b, i) && !consonant(b, i-1) {
			m++
		}
	}
	return m
}

func hasVowel(b []byte) bool {
	for i := range b {
		if !consonant(b, i) {
			return true
		}
	}
	return false
}

// endsCVC reports whether b ends consonant, vowel, consonant, the last not w, x or y.
func endsCVC(b []byte) bool {
	n := len(b)
	return n >= 3 && consonant(b, n-3) && !consonant(b, n-2) && consonant(b, n-1) &&
		!strings.ContainsRune("wxy", rune(b[n-1]))
}
