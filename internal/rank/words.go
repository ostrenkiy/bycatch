package rank

// Words returns what a title is about, each once and in order: its concepts and word stems,
// without the words that are said of any work. It is for whoever compares titles that are in
// no store.
func Words(title string) []string {
	var out []string
	seen := map[string]bool{}
	for _, t := range terms(title) {
		if !seen[t.key] {
			seen[t.key] = true
			out = append(out, t.key)
		}
	}
	return out
}
