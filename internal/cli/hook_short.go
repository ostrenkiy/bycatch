package cli

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// Asked "What comes first?", some agents answer from the brief alone and use no tool. Then the first answer is
// all there is, and the question about what was only told brought the same once more in two of six chats, and
// once the agent's own advice as a new note (issue 428). hook_reading.go looks for a command of Bycatch and finds none there, so
// what the person wrote tells (docs/decisions/2026-12-28-a-short-question-gets-one-answer.md).

const (
	// shortQuestion is how long a question of the person is at most, in characters, that brings no look back
	// where the agent used no tool, and shortAnswer the same for the answer. A longer answer can hold
	// ideas that stand nowhere else.
	shortQuestion = 100
	shortAnswer   = 500
)

// notOnlyAsked matches what makes a message more than one question: a second sentence or a part of one, which
// can hold a wish or a decision, as in "We never deliver on Sundays, right?".
var notOnlyAsked = regexp.MustCompile(`[\n,;:，、；：。]|[.!?…]\s|[-–—]\s`)

// onlyAsks reports whether a message of the person is one short question.
func onlyAsks(said string) bool {
	said = strings.TrimSpace(said)
	return utf8.RuneCountInString(said) <= shortQuestion && !notOnlyAsked.MatchString(said) &&
		(strings.HasSuffix(said, "?") || strings.HasSuffix(said, "？") || strings.HasSuffix(said, "؟"))
}

// onlyAnswered reports whether the last turn in a session's record was one short question of the person that
// got a short reply, without any tool.
func onlyAnswered(file, reply string) bool {
	if utf8.RuneCountInString(reply) >= shortAnswer {
		return false
	}
	quick, tool := false, false
	read := eachStep(file, func(said string) { quick, tool = onlyAsks(said), false }, func(string, bool) { tool = true })
	return read && quick && !tool
}
