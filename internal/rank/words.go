package rank

// Words returns what a title is about, each once and in order: its concepts and word stems,
// without the words that are said of any work.
func Words(title string) []string {
	var out []string
	seen := map[string]bool{}
	for _, w := range terms(tokenize(title)) {
		if !seen[w] {
			seen[w] = true
			out = append(out, w)
		}
	}
	return out
}
