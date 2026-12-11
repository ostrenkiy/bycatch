package rank

import (
	"reflect"
	"sort"
	"strings"
	"testing"
)

func words(toks []token) []string {
	out := make([]string, len(toks))
	for i, t := range toks {
		out[i] = t.word
	}
	return out
}

func TestTokenize(t *testing.T) {
	for in, want := range map[string]string{
		"Fix flaky login test":               "fix flaky login test",
		"loginHandler":                       "login handler",
		"TestParseConfig fails":              "test parse config fails",
		"HTTPServer and getURLs, IDs":        "http server and get urls ids",
		"snake_case, kebab-case, pkg/a/b.go": "snake case kebab case pkg a b go",
		"events(tenant_id, created_at)":      "events tenant id created at",
		"Bump lodash to 4.17.21 (v2)":        "bump lodash to 4.17.21 v2",
		"timeoutSeconds: 1s":                 "timeout seconds 1s",
		"café ÜBER nai\u0308ve":              "cafe uber naive",
		"OAuth2Client S3Bucket":              "o auth2 client s3 bucket",
		"...":                                "",
		"is 4,000 lines, break it up":        "is 4,000 lines break it up",
	} {
		if got := strings.Join(words(tokenize(in)), " "); got != want {
			t.Errorf("tokenize(%q) = %q, want %q", in, got, want)
		}
	}
	var glued, apart, ext []string
	for _, tok := range tokenize("rate-limit the login, handler.go (v2)") {
		if tok.glued {
			glued = append(glued, tok.word)
		}
		if tok.apart {
			apart = append(apart, tok.word)
		}
		if tok.ext {
			ext = append(ext, tok.word)
		}
	}
	if !reflect.DeepEqual(glued, []string{"limit", "go"}) || !reflect.DeepEqual(ext, []string{"go"}) ||
		!reflect.DeepEqual(apart, []string{"handler", "v2"}) {
		t.Errorf("glued = %v, ext = %v, apart = %v", glued, ext, apart)
	}
}

func TestAmericanSpelling(t *testing.T) {
	for in, want := range map[string]string{
		"organisation": "organization", "normalise": "normalize", "serialised": "serialized",
		"optimising": "optimizing", "initialiser": "initializer",
		"promise": "promise", "precise": "precise", "revised": "revised", "analysis": "analysis",
		"register": "register", "permission": "permission", "list": "list",
	} {
		if got := american(in); got != want {
			t.Errorf("american(%q) = %q, want %q", in, got, want)
		}
	}
}

// Either spelling of a word is looked for in the index, which stems them apart.
func TestSpellings(t *testing.T) {
	for in, want := range map[string]string{
		"organisation": "organization organisation", "organization": "organization organisation",
		"normalise": "normalize normalise", "serialized": "serialized serialised",
		"optimizer": "optimizer optimiser", "initialising": "initializing initialising",
		"size": "size", "promise": "promise", "organ": "organ", "citizen": "citizen", "horizon": "horizon",
		"login": "login", "4.17.21": "4.17.21",
	} {
		if got := strings.Join(spellings(in), " "); got != want {
			t.Errorf("spellings(%q) = %q, want %q", in, got, want)
		}
	}
	db := newStore(t)
	gb := addTask(t, db, testTask{Title: "Organisation settings page does not load"})
	us := addTask(t, db, testTask{Title: "Sort the organization list"})
	addTask(t, db, testTask{Title: "Replace the church organ sample"})
	for _, word := range []string{"organisation", "Organization", "organizations"} {
		tm := terms(word)[0]
		rows, err := db.Query(`SELECT rowid FROM task_search WHERE task_search MATCH ? ORDER BY rowid`, "{title tags} : ("+matchTerm(tm)+")")
		if err != nil {
			t.Fatal(err)
		}
		var found []int64
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				t.Fatal(err)
			}
			found = append(found, id)
		}
		rows.Close()
		if len(found) < 2 || found[0] != gb || found[1] != us {
			t.Errorf("the search for %q finds %v, want the tasks %d and %d that write it either way", word, found, gb, us)
		}
	}
}

// keys are the terms of a text, sorted.
func keys(text string) []string {
	var out []string
	for _, t := range terms(text) {
		out = append(out, t.key)
	}
	sort.Strings(out)
	return out
}

func TestTermsSayTheSameThing(t *testing.T) {
	// Each line holds texts that must reduce to the same set of terms.
	for _, same := range [][]string{
		{"Fix flaky login test", "Login test fails randomly", "login tests are intermittent", "Sign-in test is non-deterministic"},
		{"parser crashes on empty input", "Parser panics on blank input", "segfault in the parser: empty input"},
		{"search is slow", "Search latency", "search performance", "speed up search"},
		{"remove the v1 endpoint", "Delete v1 route", "drop the /v1 endpoint", "get rid of the v1 endpoint"},
		{"export times out", "export timeout", "Export timed out", "export time-out"},
		{"e-mail notification", "email notifications", "notify by mail"},
		{"normalise the colour", "Normalize color"},
		{"rate-limit uploads", "rate limiting for uploads", "ratelimit uploads", "throttle upload"},
		{"upgrade the DB", "bump postgres", "Update the database"},
		{"dark mode toggle", "night mode setting", "dark-theme option"},
		{"handlers.go", "handlers"},
		{"follow-up: retry the webhook", "retries for web hooks", "Webhook back-off"},
		{"split handlers by resource", "handlers: break it up by resource", "break up the handlers per resource"},
		{"clean up temp files", "temp files: clean them up", "delete temporary files"},
		{"stale price cache", "invalidate the price cache", "cache invalidation for prices"},
		{"iOS crash", "iphone crashes"},
		{"prod deploys of the repo", "production deployment of the repository"},
		{"PR was sent twice", "duplicate pull requests are sent"},
	} {
		want := keys(same[0])
		for _, text := range same[1:] {
			if got := keys(text); !reflect.DeepEqual(got, want) {
				t.Errorf("terms(%q) = %v, but terms(%q) = %v", text, got, same[0], want)
			}
		}
	}
}

func TestTermsKeepApart(t *testing.T) {
	// Words that share a Porter stem or a spelling but not a meaning.
	for _, pair := range [][2]string{
		{"a sync job", "async job"},
		{"https redirect", "http redirect"},
		{"response contains the id", "container id"},
		{"speed up load time", "upload time"},
		{"cache miss", "missing cache"},
		{"ad banner", "added banner"},
		{"local build", "locale build"},
		{"depends on the clock", "clock dependency"},
		{"access log", "accessibility log"},
		{"live sockets", "liveness sockets"},
		{"optional field", "option field"},
		{"go version", "version.go"},
		{"production deploy", "product deploy"},
		{"invalid cache key", "invalidate the cache key"},
		{"platform-specific build", "platform specification build"},
	} {
		if a, b := keys(pair[0]), keys(pair[1]); reflect.DeepEqual(a, b) {
			t.Errorf("terms(%q) and terms(%q) are both %v", pair[0], pair[1], a)
		}
	}
	if got := keys("Fix the bug: it should not fail when we add a new one"); len(got) != 0 {
		t.Errorf("filing words left terms: %v", got)
	}
	// A phrase does not reach across punctuation: these lines do not break.
	if got := keys("4,000 lines, break it up"); !reflect.DeepEqual(got, []string{"4,000", "=split", "line"}) {
		t.Errorf("phrase across a comma: %v", got)
	}
}

func TestTermsWrittenTogetherOrApart(t *testing.T) {
	for _, pair := range [][2]string{
		{"web socket reconnect", "Websocket reconnect"},
		{"GitHub token", "github token"},
		{"file name too long", "filename too long"},
		{"PostgreSQL upgrade", "postgresql upgrade"},
		{"user_profile cache", "userprofile cache"},
	} {
		a, b := newDoc(pair[0], ""), newDoc(pair[1], "")
		for _, x := range [][2]doc{{a, b}, {b, a}} {
			for _, term := range x[0].title {
				if !x[1].has(term) {
					t.Errorf("%q does not find %q of %q", pair[1], term.text, pair[0])
				}
			}
		}
	}
	if a, b := newDoc("speed up load time", ""), newDoc("upload time", ""); a.has(b.title[0]) {
		t.Error(`"speed up load" was read as "upload"`)
	}
}

func TestTermsWithCombiningPrefix(t *testing.T) {
	for _, pair := range [][2]string{
		{"autosave", "save"}, {"subtask", "job"}, {"misconfigured", "settings"},
		{"nonblocking", "async"}, {"multitenant", "tenants"}, {"autoscaling", "scale"},
	} {
		a, b := newDoc(pair[0], ""), newDoc(pair[1], "")
		if !b.has(a.title[0]) || !a.has(b.title[0]) {
			t.Errorf("%q and %q must find each other", pair[0], pair[1])
		}
	}
	for _, pair := range [][2]string{{"author", "hor"}, {"submit", "mit"}, {"mistake", "take"}, {"remove", "move"}, {"review", "view"}} {
		if a, b := newDoc(pair[0], ""), newDoc(pair[1]+" x", ""); len(b.title) > 0 && a.has(b.title[0]) {
			t.Errorf("%q must not be read as %q", pair[0], pair[1])
		}
	}
}

func TestConceptTable(t *testing.T) {
	owner := map[string]string{}
	for _, line := range strings.Split(conceptTable, "\n") {
		if line == "" || line[0] == '#' {
			continue
		}
		entries := strings.Split(line, ", ")
		if len(entries) < 2 {
			t.Errorf("group %q has one entry", line)
		}
		if head := tokenize(entries[0]); len(head) != 1 {
			t.Errorf("group %q must start with a single word", entries[0])
		}
		for _, e := range entries {
			toks := tokenize(e)
			if len(toks) == 0 || len(toks) > 3 || e != strings.TrimSpace(e) {
				t.Errorf("entry %q of group %q: want one to three words", e, entries[0])
				continue
			}
			key := stem(joined(toks))
			switch {
			case strings.HasSuffix(e, "!"):
				key = "exact " + toks[0].norm
			case len(toks) > 1:
				key = "phrase " + key
			}
			if other, ok := owner[key]; ok && other != entries[0] {
				t.Errorf("%q is in the groups %q and %q", e, other, entries[0])
			}
			owner[key] = entries[0]
			if (stops[toks[0].word] || stops[key]) && len(toks) == 1 && !stops[tokenize(entries[0])[0].word] {
				t.Errorf("%q of group %q is a stop word and can never match", e, entries[0])
			}
		}
	}
	if len(owner) < 300 {
		t.Errorf("only %d entries parsed", len(owner))
	}
}

// TestEveryEntryIsSearched holds the search for a concept against the index: a task
// titled with any entry of a group must be found by the group's query. The index stems
// word by word, so "time out" and "timeout" are two things to look for.
func TestEveryEntryIsSearched(t *testing.T) {
	db := newStore(t)
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	type entry struct {
		text, concept string
		id            int64
	}
	var entries []entry
	for _, line := range strings.Split(conceptTable, "\n") {
		if line == "" || line[0] == '#' {
			continue
		}
		es := strings.Split(line, ", ")
		head := tokenize(es[0])[0].word
		if stops[head] {
			continue // phrases that are dropped, not searched
		}
		for _, e := range es {
			e = strings.TrimSuffix(e, "!")
			entries = append(entries, entry{e, "=" + head, addTask(t, tx, testTask{Title: e})})
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if len(entries) < 500 {
		t.Fatalf("only %d entries stored", len(entries))
	}
	for _, e := range entries {
		var found int
		query := "{title tags} : (" + matchTerm(term{key: e.concept}) + ")"
		if err := db.QueryRow(`SELECT count(*) FROM task_search WHERE rowid = ? AND task_search MATCH ?`, e.id, query).Scan(&found); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
		if found != 1 {
			t.Errorf("a task titled %q is not found by the search for %s", e.text, e.concept)
		}
	}
}

// marks are the marks of a title in order, as "key" and for the terms between them "_".
func marks(title string) string {
	var out []string
	for _, t := range termsOf(tokenize(title)) {
		if t.mark {
			out = append(out, t.key)
		} else {
			out = append(out, "_")
		}
	}
	return strings.Join(out, " ")
}

// Some dropped words still mark their place in a title (marked): the words that say to
// add something, all as one mark; a lone digit or letter; a grammar word in capitals;
// any word inside an identifier or a path. The words that say "this needs doing", plain
// grammar and the tail of a contraction leave nothing.
func TestMarks(t *testing.T) {
	for title, want := range map[string]string{
		"Add login page":                          "+add _ _",
		"Implement, create or support login":      "+add +add +add _",
		"Turn on request tracing":                 "+add _ _",
		"Fix the login page":                      "_ _",
		"Investigate why it fails, please":        "",
		"Phase 2 of the billing migration":        "_ 2 _ _",
		"Migrate shard A to the new cluster":      "_ _ a _",
		"A user cannot log in":                    "_ _",
		"Move the service to the US region":       "_ _ us _",
		"IT asks for it":                          "it _",
		"MOVE THE SERVICE TO THE US REGION":       "_ _ _",
		"TestGetUser and make_it_work":            "_ get _ make it work",
		"cmd/add/user.go":                         "_ add _",
		"Don't retry the user's request":          "_ _ _",
		"Serve the API over HTTP/2":               "_ _ _ 2",
		"N+1 queries":                             "n 1 _",
		"handlers.go is 4,000 lines; break it up": "_ _ _ _",
	} {
		if got := marks(title); got != want {
			t.Errorf("marks(%q) = %q, want %q", title, got, want)
		}
	}
}
