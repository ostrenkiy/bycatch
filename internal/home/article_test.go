package home

import "testing"

func TestWithArticle(t *testing.T) {
	for word, want := range map[string]string{
		// The eight kinds of the preset.
		"task": "a task", "question": "a question", "idea": "an idea", "decision": "a decision",
		"rule": "a rule", "procedure": "a procedure", "fact": "a fact", "plan": "a plan",
		// Kinds a repository may add.
		"experiment": "an experiment", "adr": "an adr", "open-question": "an open-question",
		"user-story": "a user-story", "unit": "a unit", "unimportant": "an unimportant",
		"update": "an update", "utility": "a utility", "one-off": "a one-off", "onething": "an onething",
		"hour": "an hour", "hypothesis": "a hypothesis", "rfc": "an rfc", "tbd": "a tbd", "rfc-idea": "an rfc-idea",
		"style": "a style", "eu-rule": "a eu-rule",
	} {
		if got := WithArticle(word); got != want {
			t.Errorf("WithArticle(%q) = %q, want %q", word, got, want)
		}
	}
}
