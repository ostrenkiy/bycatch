package seed

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/ostrenkiy/bycatch/internal/api"
)

// The words a seeded backlog is written in. They are plain engineering vocabulary, so
// that titles, notes and lessons share words the way a real backlog's do and the
// full-text tables have something to rank.

var verbs = []string{"Fix", "Add", "Remove", "Speed up", "Document", "Refactor", "Investigate", "Handle", "Validate",
	"Retry", "Cache", "Log", "Migrate", "Test", "Simplify", "Guard", "Rewrite", "Paginate", "Deprecate", "Unify"}

var things = []string{"login", "logout", "session token", "password reset", "CSV export", "JSON import", "search index",
	"ranking", "file upload", "thumbnail cache", "invoice", "refund", "webhook signature", "rate limit", "pagination",
	"schema migration", "nightly backup", "restore", "metrics", "trace sampling", "alert routing", "dashboard chart",
	"tooltip", "footer", "sidebar", "modal form", "locale fallback", "time zone", "currency rounding", "deadlock",
	"data race", "memory leak", "config flag", "secret rotation", "certificate renewal", "proxy redirect", "cookie",
	"permission check", "audit log", "release notes", "retry queue", "worker pool", "scheduler", "email invite",
	"billing address", "tax report", "feature flag", "health check", "connection pool", "cache eviction",
	"image resize", "markdown preview", "keyboard shortcut", "dark mode", "onboarding tour", "API key", "rate card",
	"sync job", "index rebuild", "log rotation"}

var qualifiers = []string{"on slow networks", "for empty input", "in the admin view", "after a restart", "under load",
	"for large files", "when the cache is cold", "on mobile", "in CI", "for new accounts", "with unicode names",
	"across time zones", "behind the proxy", "on first run", "for read-only users", "during a deploy",
	"when the disk is full", "with two tabs open", "after a failed payment", "for archived projects"}

var areas = []string{"auth", "billing", "export", "search", "ui", "infra", "docs", "api", "ci", "data", "mobile", "ops"}

var kinds = []string{"bug", "chore", "perf", "flaky", "security", "ux"}

var problems = []string{"fails randomly", "times out", "returns stale data", "loses the last item", "double-counts",
	"ignores the setting", "crashes", "is slow", "shows the wrong total", "drops the header"}

var actions = []string{"bisected to the last deploy", "reproduced it locally", "added a failing test", "read the logs",
	"narrowed it to one handler", "ruled out the cache", "confirmed with a trace", "wrote a minimal case",
	"checked the staging data", "compared with last week"}

var nexts = []string{"revert the suspect commit", "pin the clock in the test", "add the missing index",
	"split the handler in two", "guard the nil case", "raise the timeout", "move the check before the write",
	"cover the empty case", "ask whether the old path is still needed", "measure before changing more"}

var cautions = []string{"the fixture shares state between tests", "staging has different limits",
	"the job runs twice on Mondays", "the cache hides the first failure", "the flag defaults to off in CI",
	"the API paginates at 100", "timestamps are in local time there", "the mock skips validation"}

var people = []string{"maria", "olga", "sam"}

var hookReasons = []string{"prompt_input_exit", "other", "logout", "clear", "other"}

// short abbreviates a session id exactly as the core does in event summaries: ids of
// at most twelve characters stay whole, longer ones are cut to their first eight.
func short(session string) string {
	if utf8.RuneCountInString(session) <= 12 {
		return session
	}
	n := 0
	for i := range session {
		if n == 8 {
			return session[:i]
		}
		n++
	}
	return session
}

// span writes a duration the way the core does: 28800 is "8h", 5400 is "1h30m".
func span(sec int64) string {
	if sec <= 0 {
		return "0s"
	}
	var b strings.Builder
	for _, u := range []struct {
		n    int64
		unit string
	}{{86400, "d"}, {3600, "h"}, {60, "m"}, {1, "s"}} {
		if q := sec / u.n; q > 0 {
			fmt.Fprintf(&b, "%d%s", q, u.unit)
			sec -= q * u.n
		}
	}
	return b.String()
}

// line folds text into one line of at most max characters, as the core folds every
// event summary before it stores it.
func line(s string, max int) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || r == 0x85 || r == 0x2028 || r == 0x2029 {
			return ' '
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	n := 0
	for i := range s {
		if n == max-1 {
			return strings.TrimRight(s[:i], " \t\n\r") + "…"
		}
		n++
	}
	return s
}

func quoted(s string, max int) string { return `"` + line(s, max) + `"` }

func ref(id int64) string  { return api.TaskID(id) }
func qref(id int64) string { return api.QuestionID(id) }
func lref(id int64) string { return api.LessonID(id) }

func upperFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
