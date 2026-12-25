package health

import (
	"strings"
	"unicode"
)

// filler are English words that say nothing about what is to be done. Another language has no
// list, so there every word tells something, and fewer vague items are found.
var filler = func() map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.Fields(`a an the of to in on at for with and or from by as is are be it its this that these
		those some all any more other we i you my our your do does up out here there please
		stuff thing things something somehow etc misc todo`) {
		out[w] = true
	}
	return out
}()

// unspaced are scripts that put no space between words. Two characters are taken for a word there.
var unspaced = []*unicode.RangeTable{unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Thai, unicode.Lao, unicode.Khmer, unicode.Myanmar}

// telling counts the different words of an item that say something. A title that says it all needs
// no text beside it, and a text that repeats the title adds nothing.
func telling(texts ...string) int {
	seen := map[string]bool{}
	for _, text := range texts {
		var word []rune
		end := func() {
			if w := string(word); w != "" && !filler[w] {
				seen[w] = true
			}
			word = word[:0]
		}
		was := false // the word is of a script without spaces
		for _, r := range strings.ToLower(text) {
			if !unicode.IsLetter(r) && !unicode.IsDigit(r) && !(unicode.IsMark(r) && len(word) > 0) {
				end()
				continue
			}
			is := unicode.In(r, unspaced...)
			if is != was || is && len(word) == 2 {
				end()
			}
			was = is
			word = append(word, r)
		}
		end()
	}
	return len(seen)
}
