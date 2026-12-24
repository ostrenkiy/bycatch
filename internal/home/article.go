package home

import "strings"

// WithArticle puts "a" or "an" before the name of a kind, for a sentence: "a task", "an
// idea". A repository names kinds of its own, so the article goes by how a word starts
// and not by a list of kinds: by its first letter, except where the letter misleads (a
// user-story, a one-off, an hour), and as letters are read out in a word without a vowel
// (an rfc). A kind is a lower-case word (package rules).
func WithArticle(kind string) string {
	if startsWithVowelSound(kind) {
		return "an " + kind
	}
	return "a " + kind
}

func startsWithVowelSound(word string) bool {
	hasPrefix := func(prefixes ...string) bool {
		for _, p := range prefixes {
			if strings.HasPrefix(word, p) {
				return true
			}
		}
		return false
	}
	first, _, _ := strings.Cut(word, "-")
	switch {
	case word == "":
		return false
	case !strings.ContainsAny(first, "aeiouy"):
		return strings.ContainsRune("fhlmnrsx", rune(word[0]))
	case hasPrefix("hour", "honest", "honor", "honour", "heir"):
		return true
	case first == "one", hasPrefix("eu", "use", "usa", "usu", "uti"):
		return false
	case hasPrefix("uni"): // a unit, but an unimportant one
		return hasPrefix("unin", "unim")
	}
	return strings.ContainsRune("aeiou", rune(word[0]))
}
