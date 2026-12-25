package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/spf13/pflag"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/project"
	"github.com/ostrenkiy/bycatch/internal/rules"
)

func init() {
	register(&Command{
		Name:     "digest",
		Summary:  "what needs a person, then what was done; --push posts it",
		Help:     digestHelp,
		LoopHelp: digestLoopHelp,
		Flags: func(f *pflag.FlagSet) {
			f.String("since", "", "")
			f.Int("limit", 0, "")
			f.Bool("push", false, "")
			f.String("picture", "", "")
			f.String("caption", "", "")
		},
		Run: runDigest,
	})
}

const digestHelp = `usage: {cmd} digest [--since DURATION] [--limit N] [--push]

The summary a person reads. What needs them comes first: open questions
(NEEDS YOU) and tasks they filed that have no done-when (YOURS). Then what
happened in the window: finished work with its outcome (DONE), tasks the
retry cap holds (STUCK), tasks agents filed (NEW), merges and cancels
(GROOMED).

  --since DURATION   the window, ending now (default 24h): 36h, 3d, 1d12h
  --limit N          list at most N entries in each section
  --push             also POST the digest as JSON to the URL in
                     {env:WEBHOOK_URL}:
                     {"project","since","until","text","digest":{...}}

The webhook URL is read from the environment only: it is a secret, and
{file} is committed. "text" is what this command prints, with &, < and >
escaped as Slack asks, so that no title can mention people or disguise a
link; "digest" is the --json result. For a daily digest, run it from cron.
--picture and --caption are for a repository with {rules}.

examples:
  {cmd} digest --since 3d
  {cmd} digest --push
`

const digestLoopHelp = `usage: {cmd} digest [--since DURATION] [--picture FILE.png [--caption TEXT]]

What was caught lately, and what became of it: sent home, done on the spot,
dropped, or still in the net. The numbers are counts from the inbox of this
project. What an entry came to at its home is not known here.

  --since DURATION   how far back, from now (default 7d): 36h, 3d, 30d
  --picture FILE     draw a picture to share, 2400 by 1260 pixels: the net with
                     a mesh filled for each catch, and the numbers. No text of
                     a note is in it, and no name of the project. It is made
                     on this computer and sent nowhere. A file that is there
                     already is left alone
  --caption TEXT     a line of your own in the picture, up to 60 characters

{cmd} prime --caught counts the same and never writes a file.

examples:
  {cmd} digest
  {cmd} digest --since 30d --picture ~/december.png --caption "December"
`

func runDigest(c *Context) error {
	if cfg, err := c.Config(); err == nil && rules.Exists(cfg.Root) {
		return runCaughtDigest(c)
	}
	if c.Has("picture") || c.Has("caption") {
		return loopOff(c)
	}
	args := api.DigestArgs{Limit: c.Count("limit")}
	if c.Has("since") {
		window := c.Duration("since")
		if c.Err() == nil && window < time.Second {
			c.Fail(api.Errorf(api.CodeUsage, "--since has to be a length of time of at least a second, got %q", c.Str("since")).
				Hint("the window ends now and reaches that far back: --since 36h, --since 3d"))
		}
		args.SinceSeconds = int64(window / time.Second)
	}
	push := c.Bool("push")
	if err := c.Err(); err != nil {
		return err
	}

	// A push that cannot go anywhere is refused before the store is touched.
	var target *url.URL
	if push {
		cfg, err := c.Config()
		if err != nil {
			return err
		}
		if target, err = digestWebhook(cfg.WebhookURL); err != nil {
			return err
		}
	}

	var res api.DigestResult
	if err := c.Call(api.OpDigest, args, &res); err != nil {
		return err
	}
	now := res.Until
	if now.IsZero() {
		now = c.Now()
	}
	text := digestText(res, now)
	deliver := func() error {
		return digestPush(c.Context(), target, digestPayload{
			Project: res.Project,
			Since:   res.Since,
			Until:   res.Until,
			Text:    digestEscape.Replace(strings.TrimRight(text, "\n")),
			Digest:  res,
		})
	}

	if c.JSON {
		// One document says how it went: the result once it was delivered, or the error.
		if push {
			if err := deliver(); err != nil {
				return err
			}
		}
		return c.PrintJSON(res)
	}
	// The text is printed before the push: when the webhook is down, whoever reads this
	// run's output (the mail of a cron job, usually) still gets the digest.
	c.Printf("%s", text)
	if push {
		if err := deliver(); err != nil {
			return err
		}
		// Not on stdout: that carries the text that was posted, and nothing else.
		fmt.Fprintf(c.Stderr, "pushed to %s\n", digestHost(target))
	}
	return nil
}

// ---------------------------------------------------------------------------------------
// Text
// ---------------------------------------------------------------------------------------

// digestText renders the digest:
//
//	NEEDS YOU 2  Q-7 "Keep v1 API?"  blocks 4 · on T-60
//	             Q-12 problem "T-52 bounced 3 times"  blocks 1 · on T-52
//	             answer with: bycatch answer Q-7 "..."
//	YOURS 1      T-90 "fix the footer overlap" has no done-when, 3 days
//	             add it with: bycatch update T-90 --done-when "..."
//	DONE 6       T-38 CSV export works
//	             T-35 Parser handles empty input   (+4 more)
//	STUCK 1      T-52 released 3 times · "Bump parser dependency" · Q-12
//	NEW 9        filed by agents, 2 urgent
//	GROOMED      3 merged, 1 canceled
//	bycatch digest · project myrepo-3fa9 · last 24h · 2026-01-05 14:10 UTC
//
// What needs the reader comes first, and every section is always there, zeros
// included: a digest in which nothing needs them says so in its first line. The last
// line says whose digest this is and what it covers, because the channel a webhook
// posts to may collect the digests of several projects. now is the end of the window;
// ages are measured from it, so the text is the same wherever it is rendered.
func digestText(res api.DigestResult, now time.Time) string {
	type section struct {
		label string
		lines []string
	}
	more := func(lines []string, total int) []string {
		if n := total - len(lines); n > 0 && len(lines) > 0 {
			lines[len(lines)-1] += fmt.Sprintf("   (+%d more)", n)
		}
		return lines
	}

	var needs []string
	for _, q := range res.NeedsYou {
		needs = append(needs, questionLine(q, readQuestionFacts(q, time.Time{})...))
	}
	needs = more(needs, res.NeedsYouTotal)
	if len(res.NeedsYou) > 0 {
		needs = append(needs, "answer with: "+brand.Cmd("answer", res.NeedsYou[0].ID, `"..."`))
	}

	var yours []string
	for _, t := range res.Unready {
		yours = append(yours, fmt.Sprintf("%s %s has no done-when, %s", t.ID, title(t.Title), readAgeWords(now, t.CreatedAt)))
	}
	yours = more(yours, res.UnreadyTotal)
	if len(res.Unready) > 0 {
		yours = append(yours, "add it with: "+brand.Cmd("update", res.Unready[0].ID, "--done-when", `"..."`))
	}

	var done []string
	for _, t := range res.Done {
		// The outcome is the line written for a person; a task closed without one is
		// still named.
		what := readPlain(t.Outcome)
		if what == "" {
			what = title(t.Title)
		}
		done = append(done, t.ID+" "+what)
	}
	done = more(done, res.DoneTotal)

	var stuck []string
	for _, s := range res.Stuck {
		// The reason alone ("released 3 times") means little to a person who does not
		// know the id by heart, so the title follows it, and then the question that
		// holds the task.
		name := ""
		if s.Task.Title != "" {
			name = title(s.Task.Title)
		}
		stuck = append(stuck, facts(strings.TrimSpace(s.Task.ID+" "+readPlain(s.Reason)), name, s.Question))
	}
	stuck = more(stuck, res.StuckTotal)

	sections := []section{
		{fmt.Sprintf("NEEDS YOU %d", res.NeedsYouTotal), needs},
		{fmt.Sprintf("YOURS %d", res.UnreadyTotal), yours},
		{fmt.Sprintf("DONE %d", res.DoneTotal), done},
		{fmt.Sprintf("STUCK %d", res.StuckTotal), stuck},
		{fmt.Sprintf("NEW %d", res.NewByAgents), []string{fmt.Sprintf("filed by agents, %d urgent", res.NewUrgent)}},
		{"GROOMED", []string{fmt.Sprintf("%d merged, %d canceled", res.Merged, res.Canceled)}},
	}
	width := 0
	for _, s := range sections {
		width = max(width, utf8.RuneCountInString(s.label)+2)
	}

	var b strings.Builder
	for _, s := range sections {
		if len(s.lines) == 0 {
			b.WriteString(s.label + "\n")
			continue
		}
		for i, line := range s.lines {
			label := ""
			if i == 0 {
				label = s.label
			}
			b.WriteString(padRight(label, width) + line + "\n")
		}
	}

	window := ""
	if !res.Since.IsZero() && res.Until.After(res.Since) {
		window = "last " + digestWindow(res.Until.Sub(res.Since))
	}
	b.WriteString(facts(
		brand.Name+" digest",
		"project "+res.Project,
		window,
		now.UTC().Format("2006-01-02 15:04")+" UTC",
	) + "\n")
	return b.String()
}

// digestWindow renders the length of the window the way it was asked for: whole hours
// up to two days read as hours ("24h", "36h"), anything else in its two largest units.
func digestWindow(d time.Duration) string {
	if d > 0 && d < 48*time.Hour && d%time.Hour == 0 {
		return fmt.Sprintf("%dh", int(d/time.Hour))
	}
	return span(d)
}

// ---------------------------------------------------------------------------------------
// Push
// ---------------------------------------------------------------------------------------

// digestPayload is what --push sends: the generic JSON POST of DECISIONS.md. "text" is
// the digest as printed and escaped (digestEscape), which is all a Slack-style incoming
// webhook needs; "digest" is the typed result for a receiver that wants to format it itself.
type digestPayload struct {
	Project string           `json:"project"`
	Since   time.Time        `json:"since"`
	Until   time.Time        `json:"until"`
	Text    string           `json:"text"`
	Digest  api.DigestResult `json:"digest"`
}

// digestEscape takes the markup out of a text for Slack, which reads <!channel> as a
// mention of everyone and <URL|label> as a link under another name. Titles and outcomes
// come from other sessions and from what those have read. These are the three characters
// that Slack's formatting rules ask a sender to escape, and it shows them as they were.
var digestEscape = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

// digestPushTimeout bounds the whole push, connection included: a digest usually runs
// from cron, where a hung webhook would otherwise hang every run after it. A variable
// so that a test can shorten it.
var digestPushTimeout = 10 * time.Second

// digestErrorBody is how much of a refusal is read: enough for the one line most
// webhooks answer with, and no more of an error page than that.
const digestErrorBody = 512

// digestWebhook checks the webhook address. Error messages never show it: the whole
// URL is the secret.
func digestWebhook(raw string) (*url.URL, error) {
	if raw == "" {
		return nil, api.Errorf(api.CodeUsage, "--push has nowhere to post: %s is not set", project.EnvWebhookURL).
			Hint("set %s in the environment to the URL that receives the digest; it is not read from %s, which is committed", project.EnvWebhookURL, brand.ProjectFile())
	}
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, api.Errorf(api.CodeUsage, "%s does not hold a web address", project.EnvWebhookURL).
			Hint("set it to the whole URL of the webhook, starting with https://")
	}
	return u, nil
}

// digestHost is the part of the webhook address that is safe to print.
func digestHost(u *url.URL) string { return u.Scheme + "://" + u.Host }

// digestRepeats reports whether a webhook's answer may repeat a secret part of its own
// address, as the error page of a web server does ("The requested URL /hooks/... was
// not found") or a service that names the key it was given ("invalid key ..."). Such an
// answer is not quoted. An address that carries credentials or a query is treated as
// always repeated: a user name, a password or a query value can come back in more
// spellings than a comparison can list, so nothing such a webhook says is printed.
// Otherwise the secret is the path: the whole of it and each of its segments, compared
// without regard to case. The start of a part is enough to count, because the answer
// may have been cut short in the middle of it; a part of fewer than four characters
// ("v1", "/") is no secret, and looking for it would find it in any answer.
func digestRepeats(answer string, u *url.URL) bool {
	if u.User != nil || u.RawQuery != "" {
		return true
	}
	answer = strings.ToLower(answer)
	parts := []string{u.EscapedPath(), u.Path}
	parts = append(parts, strings.Split(u.EscapedPath(), "/")...)
	parts = append(parts, strings.Split(u.Path, "/")...)
	for _, secret := range parts {
		if len(secret) < digestSecretMin {
			continue
		}
		if strings.Contains(answer, strings.ToLower(secret[:min(len(secret), 8)])) {
			return true
		}
	}
	return false
}

// digestSecretMin is the length from which a part of the webhook address counts as
// something an answer must not repeat.
const digestSecretMin = 4

// digestPush posts the digest. Anything but a 2xx answer is a failure: the caller
// asked for the digest to arrive, not for an attempt.
func digestPush(ctx context.Context, target *url.URL, payload digestPayload) error {
	body, err := encodeJSON(payload, "")
	if err != nil {
		return api.Errorf(api.CodeInternal, "cannot encode the digest: %v", err).
			Hint("this is a bug in %s: report it with the command that caused it", brand.Title)
	}
	host := digestHost(target)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target.String(), bytes.NewReader(body))
	if err != nil {
		return api.Errorf(api.CodeUsage, "%s does not hold a usable web address", project.EnvWebhookURL).
			Hint("set it to the whole URL of the webhook, starting with https://")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", brand.Name+"/"+Version)

	// A transport of its own, so that closing it drops this push's connection and no
	// one else's. Proxy settings come from the environment as usual.
	transport := &http.Transport{Proxy: http.ProxyFromEnvironment}
	if def, ok := http.DefaultTransport.(*http.Transport); ok {
		transport = def.Clone()
	}
	defer transport.CloseIdleConnections()
	hc := &http.Client{
		Transport: transport,
		Timeout:   digestPushTimeout,
		// A redirected POST arrives as a GET, or at a host that was never configured.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}

	resp, err := hc.Do(req)
	if err != nil {
		// The error of the HTTP client spells out the URL; only its cause is repeated.
		why := err.Error()
		var ue *url.Error
		if errors.As(err, &ue) {
			why = ue.Err.Error()
			if ue.Timeout() {
				why = "no answer within " + digestPushTimeout.String()
			}
		}
		return api.Errorf(api.CodeUnavailable, "the digest was not delivered: cannot reach the webhook at %s: %s", host, why).
			Hint("run %s again in a moment", brand.Cmd("digest", "--push")).
			Hint("check the address in %s", project.EnvWebhookURL)
	}
	defer resp.Body.Close()
	said, _ := io.ReadAll(io.LimitReader(resp.Body, digestErrorBody))
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}

	answer := resp.Status
	// Looked at as it arrived and as it would be printed: taking the control characters
	// out can put a secret together that was sent in pieces.
	if text := cut(readPlain(string(said)), 200); text != "" && !digestRepeats(string(said), target) && !digestRepeats(text, target) {
		answer += ": " + text
	}
	switch code := resp.StatusCode; {
	case code >= 500 || code == http.StatusTooManyRequests || code == http.StatusRequestTimeout:
		return api.Errorf(api.CodeUnavailable, "the digest was not delivered: the webhook at %s answered %s", host, answer).
			Hint("run %s again in a moment", brand.Cmd("digest", "--push"))
	case code >= 300 && code < 400:
		return api.Errorf(api.CodeUsage, "the digest was not delivered: the webhook at %s redirects (%s)", host, resp.Status).
			Hint("set %s to the address the webhook is at now; a redirect is not followed", project.EnvWebhookURL)
	default:
		return api.Errorf(api.CodeUsage, "the digest was not delivered: the webhook at %s answered %s", host, answer).
			Hint("check the URL in %s: it has to accept a JSON POST with a text field", project.EnvWebhookURL)
	}
}
