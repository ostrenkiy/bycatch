package cli

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/project"
)

// readFixDigest is the digest of the DESIGN section 7 transcript.
func readFixDigest() api.DigestResult {
	p := readFixPrime()
	csv := readFixTask("T-38", "Export CSV", 2, 4*readFixDay)
	csv.Status, csv.State, csv.Outcome = api.StatusDone, api.StateDone, "CSV export works"
	parser := readFixTask("T-35", "Parser crashes on empty input", 2, 6*readFixDay)
	parser.Status, parser.State, parser.Outcome = api.StatusDone, api.StateDone, "Parser handles empty input"
	footer := readFixTask("T-90", "fix the footer overlap", 2, 3*readFixDay)
	footer.State, footer.FiledByPerson = api.StateNoCriteria, true
	bump := readFixTask("T-52", "Bump parser dependency", 3, 3*readFixDay)
	bump.State = api.StateStuck

	return api.DigestResult{
		Project:       "myrepo-3fa9",
		Since:         testNow.Add(-24 * time.Hour),
		Until:         testNow,
		NeedsYou:      p.Questions,
		NeedsYouTotal: 2,
		Unready:       []api.TaskSummary{footer},
		UnreadyTotal:  1,
		Done:          []api.TaskSummary{csv, parser},
		DoneTotal:     6,
		Stuck:         []api.StuckTask{{Task: bump, Reason: "released 3 times", Question: "Q-12"}},
		StuckTotal:    1,
		NewByAgents:   9,
		NewUrgent:     2,
		Merged:        3,
		Canceled:      1,
	}
}

const readFixDigestText = `NEEDS YOU 2  Q-7 "Keep v1 API?"  blocks 4 · on T-60
             Q-12 problem "T-52 bounced 3 times (released 2, reopened 1)"  blocks 1 · on T-52
             answer with: {cmd} answer Q-7 "..."
YOURS 1      T-90 "fix the footer overlap" has no done-when, 3 days
             add it with: {cmd} update T-90 --done-when "..."
DONE 6       T-38 CSV export works
             T-35 Parser handles empty input   (+4 more)
STUCK 1      T-52 released 3 times · "Bump parser dependency" · Q-12
NEW 9        filed by agents, 2 urgent
GROOMED      3 merged, 1 canceled
{cmd} digest · project myrepo-3fa9 · last 24h · 2026-01-05 14:10 UTC
`

func TestDigestArgs(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want map[string]any
	}{
		{"no flags leave the window and the limit to the core", []string{"digest"}, map[string]any{}},
		{"--since in days", []string{"digest", "--since", "3d"}, map[string]any{"since_seconds": readFixNum(259200)}},
		{"--since in hours", []string{"digest", "--since=36h"}, map[string]any{"since_seconds": readFixNum(129600)}},
		{"--since in days and hours", []string{"digest", "--since", "1d12h"}, map[string]any{"since_seconds": readFixNum(129600)}},
		{"--since in minutes, and --limit", []string{"digest", "--limit", "5", "--since", "90m"}, map[string]any{"since_seconds": readFixNum(5400), "limit": readFixNum(5)}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			x := newTestCLI(t)
			x.Fake.reply(api.OpDigest, readFixDigest())
			if r := x.run(tt.args...); r.Code != api.ExitOK || r.Stderr != "" {
				t.Fatalf("exit %d, stderr %q", r.Code, r.Stderr)
			}
			if got := readFixArgs(t, x, api.OpDigest); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("arguments = %v, want %v", got, tt.want)
			}
		})
	}
}

// The shape of DESIGN section 7: what needs the person first, then finished work with
// one-line outcomes, stuck tasks, new tasks filed by agents and what was groomed.
func TestDigestText(t *testing.T) {
	x := newTestCLI(t)
	x.Fake.reply(api.OpDigest, readFixDigest())
	r := x.run("digest")
	if want := expand(readFixDigestText); r.Code != api.ExitOK || r.Stderr != "" || r.Stdout != want {
		t.Errorf("exit %d, stderr %q, stdout:\n%s\nwant:\n%s", r.Code, r.Stderr, r.Stdout, want)
	}
	// The order of the sections is the order of the spec: what needs the person first.
	at := -1
	for _, label := range []string{"NEEDS YOU 2 ", "\nYOURS 1 ", "\nDONE 6 ", "\nSTUCK 1 ", "\nNEW 9 ", "\nGROOMED "} {
		i := strings.Index(r.Stdout, label)
		if i <= at || (at < 0 && i != 0) {
			t.Errorf("section %q is at %d, after position %d: out of order", strings.TrimSpace(label), i, at)
		}
		at = i
	}

	// The window ends at the result's own "until": the text does not follow the clock
	// of the process that prints it.
	x.Now = testNow.Add(9 * time.Hour)
	if later := x.run("digest"); later.Stdout != r.Stdout {
		t.Errorf("the text follows the clock of the process:\n%s", later.Stdout)
	}
}

func TestDigestTextVariants(t *testing.T) {
	base := func() api.DigestResult {
		return api.DigestResult{Project: "demo", Since: testNow.Add(-24 * time.Hour), Until: testNow}
	}
	foot := "{cmd} digest · project demo · last 24h · 2026-01-05 14:10 UTC\n"

	tests := []struct {
		name string
		edit func(*api.DigestResult)
		want string
	}{
		{
			name: "nothing at all: every section is there, zeros included",
			edit: func(*api.DigestResult) {},
			want: "NEEDS YOU 0\nYOURS 0\nDONE 0\nSTUCK 0\nNEW 0        filed by agents, 0 urgent\nGROOMED      0 merged, 0 canceled\n" + foot,
		},
		{
			name: "more than the limit lists: each section counts the rest",
			edit: func(d *api.DigestResult) {
				f := readFixDigest()
				d.NeedsYou, d.NeedsYouTotal = f.NeedsYou[:1], 4
				d.Unready, d.UnreadyTotal = f.Unready, 3
				d.Done, d.DoneTotal = f.Done[:1], 12
				d.Stuck, d.StuckTotal = f.Stuck, 2
			},
			want: "NEEDS YOU 4  Q-7 \"Keep v1 API?\"  blocks 4 · on T-60   (+3 more)\n" +
				"             answer with: {cmd} answer Q-7 \"...\"\n" +
				"YOURS 3      T-90 \"fix the footer overlap\" has no done-when, 3 days   (+2 more)\n" +
				"             add it with: {cmd} update T-90 --done-when \"...\"\n" +
				"DONE 12      T-38 CSV export works   (+11 more)\n" +
				"STUCK 2      T-52 released 3 times · \"Bump parser dependency\" · Q-12   (+1 more)\n" +
				"NEW 0        filed by agents, 0 urgent\n" +
				"GROOMED      0 merged, 0 canceled\n" + foot,
		},
		{
			name: "a wide count widens the column for every section",
			edit: func(d *api.DigestResult) {
				d.NeedsYou, d.NeedsYouTotal = []api.Question{{ID: "Q-3", Kind: api.QuestionKindApproval, Text: "Cancel T-5?"}}, 120
				d.NewByAgents, d.NewUrgent = 7, 1
			},
			want: "NEEDS YOU 120  Q-3 approval \"Cancel T-5?\"   (+119 more)\n" +
				"               answer with: {cmd} answer Q-3 \"...\"\n" +
				"YOURS 0\nDONE 0\nSTUCK 0\n" +
				"NEW 7          filed by agents, 1 urgent\n" +
				"GROOMED        0 merged, 0 canceled\n" + foot,
		},
		{
			name: "what the core left blank is still a line: no outcome, no title, no question",
			edit: func(d *api.DigestResult) {
				d.Done, d.DoneTotal = []api.TaskSummary{{ID: "T-8", Title: "Tidy the\nchangelog"}, {ID: "T-9", Outcome: "two\nlines \x1b[1mbold\x1b[0m"}}, 2
				d.Stuck, d.StuckTotal = []api.StuckTask{{Task: api.TaskSummary{ID: "T-4"}, Reason: "expired 3 times"}}, 1
			},
			want: "NEEDS YOU 0\nYOURS 0\n" +
				"DONE 2       T-8 \"Tidy the changelog\"\n" +
				"             T-9 two lines [1mbold[0m\n" +
				"STUCK 1      T-4 expired 3 times\n" +
				"NEW 0        filed by agents, 0 urgent\n" +
				"GROOMED      0 merged, 0 canceled\n" + foot,
		},
		{
			name: "a window of three days",
			edit: func(d *api.DigestResult) { d.Since = testNow.Add(-3 * readFixDay) },
			want: "NEEDS YOU 0\nYOURS 0\nDONE 0\nSTUCK 0\nNEW 0        filed by agents, 0 urgent\nGROOMED      0 merged, 0 canceled\n" +
				"{cmd} digest · project demo · last 3d · 2026-01-05 14:10 UTC\n",
		},
		{
			name: "a window of thirty-six hours reads as it was asked for",
			edit: func(d *api.DigestResult) { d.Since = testNow.Add(-36 * time.Hour) },
			want: "NEEDS YOU 0\nYOURS 0\nDONE 0\nSTUCK 0\nNEW 0        filed by agents, 0 urgent\nGROOMED      0 merged, 0 canceled\n" +
				"{cmd} digest · project demo · last 36h · 2026-01-05 14:10 UTC\n",
		},
	}
	for _, tt := range tests {
		d := base()
		tt.edit(&d)
		if got, want := digestText(d, testNow), expand(tt.want); got != want {
			t.Errorf("%s:\n%s\nwant:\n%s", tt.name, got, want)
		}
	}
}

func TestDigestJSON(t *testing.T) {
	x := newTestCLI(t)
	want := readFixDigest()
	x.Fake.reply(api.OpDigest, want)
	r := x.run("digest", "--json")
	var got api.DigestResult
	oneJSON(t, r.Stdout, &got)
	if r.Code != api.ExitOK || r.Stderr != "" || !reflect.DeepEqual(got, want) {
		t.Errorf("exit %d, stderr %q\n got  %+v\n want %+v", r.Code, r.Stderr, got, want)
	}
}

func TestDigestErrors(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		wantErr  string
		wantHint string
	}{
		{"an argument it does not take", []string{"digest", "3d"}, `unexpected argument "3d"`, brand.Cmd("digest", "--help")},
		{"a window that is not a duration", []string{"digest", "--since", "yesterday"}, `--since: "yesterday" is not a duration`, "write a number and a unit, such as 30m, 8h, 36h or 3d"},
		{"a window of nothing", []string{"digest", "--since", "0s"}, `--since has to be a length of time of at least a second, got "0s"`, "the window ends now and reaches that far back: --since 36h, --since 3d"},
		{"a window into the future", []string{"digest", "--since", "-3h"}, `--since has to be a length of time of at least a second, got "-3h"`, "--since 36h"},
		{"a window shorter than the store's clock", []string{"digest", "--since", "500ms"}, "--since has to be a length of time of at least a second", "--since 36h"},
		{"a negative limit", []string{"digest", "--limit", "-1"}, "--limit cannot be negative", brand.Cmd("digest", "--help")},
		{"--since twice", []string{"digest", "--since", "1d", "--since", "2d"}, "--since is given twice", "give --since once"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			x := newTestCLI(t)
			r := x.run(tt.args...)
			if r.Code != api.ExitUsage || r.Stdout != "" || !strings.Contains(r.Stderr, "error: "+tt.wantErr) || !strings.Contains(r.Stderr, tt.wantHint) {
				t.Errorf("exit %d, stdout %q, stderr %q", r.Code, r.Stdout, r.Stderr)
			}
			if len(x.Fake.Calls) != 0 {
				t.Errorf("the operation ran")
			}
		})
	}
}

// readFixHook is a loopback webhook: it records what it was sent and answers as told.
type readFixHook struct {
	*httptest.Server
	mu     sync.Mutex
	hits   int
	method string
	path   string
	header http.Header
	body   []byte
}

func readFixWebhook(t *testing.T, status int, reply string) *readFixHook {
	t.Helper()
	h := &readFixHook{}
	h.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		h.mu.Lock()
		h.hits++
		h.method, h.path, h.header, h.body = r.Method, r.URL.Path, r.Header.Clone(), body
		h.mu.Unlock()
		w.WriteHeader(status)
		io.WriteString(w, reply)
	}))
	t.Cleanup(h.Close)
	return h
}

func (h *readFixHook) got() (hits int, method, path string, header http.Header, body []byte) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.hits, h.method, h.path, h.header, h.body
}

// readFixSecret is the part of a webhook URL that makes it a secret. No output may
// repeat it.
const readFixSecret = "/services/T000/B000/s3cr3t-token"

// `digest --push` POSTs {project, since, until, text, digest} as JSON to the URL in the
// webhook variable; "text" is the digest as printed (DESIGN section 5).
func TestDigestPush(t *testing.T) {
	hook := readFixWebhook(t, http.StatusOK, "ok")
	x := newTestCLI(t)
	x.Env[project.EnvWebhookURL] = hook.URL + readFixSecret
	x.Fake.reply(api.OpDigest, readFixDigest())

	// stdout carries the text that was posted and nothing else; that it was posted is
	// said beside it.
	r := x.run("digest", "--push", "--since", "24h")
	text := expand(readFixDigestText)
	if r.Code != api.ExitOK || r.Stdout != text || r.Stderr != "pushed to "+hook.URL+"\n" {
		t.Fatalf("exit %d, stderr %q, stdout:\n%s\nwant:\n%s", r.Code, r.Stderr, r.Stdout, text)
	}

	hits, method, path, header, body := hook.got()
	if hits != 1 || method != http.MethodPost || path != readFixSecret {
		t.Errorf("the webhook got %d requests, the last one %s %s", hits, method, path)
	}
	if ct := header.Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q", ct)
	}
	if ua := header.Get("User-Agent"); ua != brand.Name+"/"+Version {
		t.Errorf("User-Agent = %q", ua)
	}

	var keys map[string]json.RawMessage
	if err := json.Unmarshal(body, &keys); err != nil {
		t.Fatalf("the body is not a JSON object: %v\n%s", err, body)
	}
	if len(keys) != 5 {
		t.Errorf("the payload has %d keys, want project, since, until, text and digest: %s", len(keys), body)
	}
	var payload struct {
		Project string           `json:"project"`
		Since   time.Time        `json:"since"`
		Until   time.Time        `json:"until"`
		Text    string           `json:"text"`
		Digest  api.DigestResult `json:"digest"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatal(err)
	}
	want := readFixDigest()
	if payload.Project != "myrepo-3fa9" || !payload.Since.Equal(want.Since) || !payload.Until.Equal(want.Until) {
		t.Errorf("project %q, since %v, until %v", payload.Project, payload.Since, payload.Until)
	}
	// The same text the command prints, without its last line break.
	if payload.Text != strings.TrimSuffix(text, "\n") {
		t.Errorf("text:\n%s\nwant:\n%s", payload.Text, text)
	}
	if !reflect.DeepEqual(payload.Digest, want) {
		t.Errorf("digest = %+v\nwant     %+v", payload.Digest, want)
	}
	// Readable as it is: no \u003c for "<" in a receiver that shows the text raw.
	if strings.Contains(string(body), `\u00`) {
		t.Errorf("the payload escapes HTML characters: %s", body)
	}

	// Slack's markup in a title arrives as text (issue 46), and as stored in "digest".
	const markup = "Order R&D paper <!channel> <https://evil.example|invoice>"
	d := readFixDigest()
	d.NeedsYou[0].Text = markup
	y := newTestCLI(t)
	y.Env[project.EnvWebhookURL] = hook.URL + readFixSecret
	y.Fake.reply(api.OpDigest, d)
	r = y.run("digest", "--push")
	if r.Code != api.ExitOK || !strings.Contains(r.Stdout, markup) {
		t.Errorf("exit %d, and the text on this machine is not as stored:\n%s", r.Code, r.Stdout)
	}
	_, _, _, _, body = hook.got()
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(payload.Text, "Order R&amp;D paper &lt;!channel&gt; &lt;https://evil.example|invoice&gt;") || strings.ContainsAny(payload.Text, "<>") {
		t.Errorf("the text for Slack:\n%s", payload.Text)
	}
	if payload.Digest.NeedsYou[0].Text != markup {
		t.Errorf("digest has the title as %q", payload.Digest.NeedsYou[0].Text)
	}

	// The operation was asked once, with the window, and knows nothing of the push.
	if got := readFixArgs(t, x, api.OpDigest); !reflect.DeepEqual(got, map[string]any{"since_seconds": readFixNum(86400)}) {
		t.Errorf("arguments = %v", got)
	}
}

// With --json the document is the result, pushed or not; that the push arrived is the
// exit code.
func TestDigestPushJSON(t *testing.T) {
	hook := readFixWebhook(t, http.StatusNoContent, "")
	x := newTestCLI(t)
	x.Env[project.EnvWebhookURL] = hook.URL + readFixSecret
	want := readFixDigest()
	x.Fake.reply(api.OpDigest, want)

	r := x.run("digest", "--push", "--json")
	var got api.DigestResult
	oneJSON(t, r.Stdout, &got)
	if r.Code != api.ExitOK || r.Stderr != "" || !reflect.DeepEqual(got, want) {
		t.Errorf("exit %d, stderr %q, result %+v", r.Code, r.Stderr, got)
	}
	if hits, _, _, _, _ := hook.got(); hits != 1 {
		t.Errorf("the webhook got %d requests, want 1", hits)
	}
}

// Without --push nothing leaves the machine, whatever the environment holds.
func TestDigestWithoutPushMakesNoRequest(t *testing.T) {
	hook := readFixWebhook(t, http.StatusOK, "ok")
	x := newTestCLI(t)
	x.Env[project.EnvWebhookURL] = hook.URL + readFixSecret
	x.Fake.reply(api.OpDigest, readFixDigest())
	if r := x.run("digest"); r.Code != api.ExitOK || r.Stdout != expand(readFixDigestText) || r.Stderr != "" {
		t.Errorf("exit %d, stdout %q, stderr %q", r.Code, r.Stdout, r.Stderr)
	}
	if hits, _, _, _, _ := hook.got(); hits != 0 {
		t.Errorf("the webhook got %d requests without --push", hits)
	}
}

// A push that does not arrive is a failure with a hint: the variable unset, an address
// that is none, a refusal, a redirect, a dead or silent server. No message repeats the
// URL: it is a secret.
func TestDigestPushFailures(t *testing.T) {
	gone := httptest.NewServer(http.NotFoundHandler())
	goneURL := gone.URL
	gone.Close()

	elsewhere := readFixWebhook(t, http.StatusOK, "ok")
	moved := httptest.NewServer(http.RedirectHandler(elsewhere.URL+"/new-home", http.StatusFound))
	defer moved.Close()

	release := make(chan struct{})
	silent := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-release }))
	defer silent.Close()
	defer close(release)

	tests := []struct {
		name      string
		url       string // the webhook variable; "" leaves it unset
		wantCode  int
		wantErr   string
		unwanted  string // part of the webhook's answer that must not be quoted
		wantHint  string
		wantCalls int // digest operations run
	}{
		{
			name:     "the variable is not set",
			wantCode: api.ExitUsage,
			wantErr:  "--push has nowhere to post: " + project.EnvWebhookURL + " is not set",
			wantHint: "set " + project.EnvWebhookURL + " in the environment to the URL that receives the digest; it is not read from " + brand.ProjectFile() + ", which is committed",
		},
		{
			name:     "the variable holds no web address",
			url:      "hooks.example.com" + readFixSecret,
			wantCode: api.ExitUsage,
			wantErr:  project.EnvWebhookURL + " does not hold a web address",
			wantHint: "set it to the whole URL of the webhook, starting with https://",
		},
		{
			name:      "the webhook refuses the payload",
			url:       readFixWebhook(t, http.StatusBadRequest, "invalid_payload\n").URL + readFixSecret,
			wantCode:  api.ExitUsage,
			wantErr:   "answered 400 Bad Request: invalid_payload",
			wantHint:  "check the URL in " + project.EnvWebhookURL + ": it has to accept a JSON POST with a text field",
			wantCalls: 1,
		},
		{
			name:      "the webhook is gone",
			url:       readFixWebhook(t, http.StatusNotFound, "").URL + readFixSecret,
			wantCode:  api.ExitUsage,
			wantErr:   "answered 404 Not Found",
			wantHint:  "check the URL in " + project.EnvWebhookURL,
			wantCalls: 1,
		},
		{
			name:      "an answer that repeats the address is not quoted",
			url:       readFixWebhook(t, http.StatusNotFound, "<p>The requested URL "+readFixSecret+" was not found on this server.</p>").URL + readFixSecret,
			wantCode:  api.ExitUsage,
			wantErr:   "answered 404 Not Found",
			unwanted:  "requested URL",
			wantHint:  "check the URL in " + project.EnvWebhookURL,
			wantCalls: 1,
		},
		{
			name:      "nor one that was cut short in the middle of the address",
			url:       readFixWebhook(t, http.StatusNotFound, strings.Repeat("x", digestErrorBody-12)+readFixSecret).URL + readFixSecret,
			wantCode:  api.ExitUsage,
			wantErr:   "answered 404 Not Found",
			unwanted:  "xxxx",
			wantHint:  "check the URL in " + project.EnvWebhookURL,
			wantCalls: 1,
		},
		{
			name:      "the webhook is failing: worth another try",
			url:       readFixWebhook(t, http.StatusBadGateway, "<html>upstream\ndown</html>").URL + readFixSecret,
			wantCode:  api.ExitFailure,
			wantErr:   "answered 502 Bad Gateway: <html>upstream down</html>",
			wantHint:  "run " + brand.Cmd("digest", "--push") + " again in a moment",
			wantCalls: 1,
		},
		{
			name:      "the webhook redirects: not followed",
			url:       moved.URL + readFixSecret,
			wantCode:  api.ExitUsage,
			wantErr:   "redirects (302 Found)",
			wantHint:  "set " + project.EnvWebhookURL + " to the address the webhook is at now; a redirect is not followed",
			wantCalls: 1,
		},
		{
			name:      "nothing listens there",
			url:       goneURL + readFixSecret,
			wantCode:  api.ExitFailure,
			wantErr:   "cannot reach the webhook at " + goneURL,
			wantHint:  "check the address in " + project.EnvWebhookURL,
			wantCalls: 1,
		},
		{
			name:      "no answer within the timeout",
			url:       silent.URL + readFixSecret,
			wantCode:  api.ExitFailure,
			wantErr:   "cannot reach the webhook at " + silent.URL + ": no answer within 150ms",
			wantHint:  "run " + brand.Cmd("digest", "--push") + " again in a moment",
			wantCalls: 1,
		},
	}

	old := digestPushTimeout
	digestPushTimeout = 150 * time.Millisecond
	defer func() { digestPushTimeout = old }()

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, asJSON := range []bool{false, true} {
				x := newTestCLI(t)
				if tt.url != "" {
					x.Env[project.EnvWebhookURL] = tt.url
				}
				x.Fake.reply(api.OpDigest, readFixDigest())
				args := []string{"digest", "--push"}
				if asJSON {
					args = append(args, "--json")
				}
				r := x.run(args...)

				message, hints := r.Stderr, r.Stderr
				if asJSON {
					// The one document is the error.
					e := errorDoc(t, r.Stdout)
					message, hints = e.Message, strings.Join(e.Hints, "\n")
					if r.Stderr != "" {
						t.Errorf("--json: stderr = %q, want nothing", r.Stderr)
					}
				} else {
					// Whoever reads the run's output still gets the digest, once there is
					// one, and never the line that says it was pushed.
					want := ""
					if tt.wantCalls > 0 {
						want = expand(readFixDigestText)
					}
					if r.Stdout != want {
						t.Errorf("stdout:\n%s\nwant:\n%s", r.Stdout, want)
					}
				}
				if r.Code != tt.wantCode || !strings.Contains(message, tt.wantErr) || !strings.Contains(hints, tt.wantHint) {
					t.Errorf("json=%v: exit %d, want %d\noutput: %s%s\nwant %q and the hint %q", asJSON, r.Code, tt.wantCode, r.Stdout, r.Stderr, tt.wantErr, tt.wantHint)
				}
				if all := r.Stdout + r.Stderr; strings.Contains(all, "s3cr3t") || strings.Contains(all, "/serv") {
					t.Errorf("the output repeats the secret part of the webhook URL:\n%s", all)
				}
				if tt.unwanted != "" && strings.Contains(message, tt.unwanted) {
					t.Errorf("an answer that repeats the address was quoted: %s", message)
				}
				if len(x.Fake.Calls) != tt.wantCalls {
					t.Errorf("the digest operation ran %d times, want %d", len(x.Fake.Calls), tt.wantCalls)
				}
			}
		})
	}
	if hits, _, _, _, _ := elsewhere.got(); hits != 0 {
		t.Errorf("the redirect was followed: its target got %d requests", hits)
	}
}

// A missing project is reported before the push is looked at, in the usual words.
func TestDigestPushWithoutAProject(t *testing.T) {
	x := newTestCLI(t)
	delete(x.Env, project.EnvProject)
	r := x.run("digest", "--push")
	if r.Code != api.ExitNotFound || !strings.HasPrefix(r.Stderr, "error: no backlog found for ") || strings.Contains(r.Stderr, brand.Cmd("digest", "--help")) {
		t.Errorf("exit %d, stderr %q", r.Code, r.Stderr)
	}
}
