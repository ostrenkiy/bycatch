// Command run is the corpus runner: it takes a list of public repositories, makes a
// shallow, sparse clone of each (only the backlog folders are checked out), runs the
// health check on it and writes one result per repository and an aggregate.
//
//	go run ./corpus/run -list corpus/local/repos.tsv -out corpus/local/run-1
//
// The list has one repository per line: the store, a tab, owner/name. Further columns
// and lines that start with # are ignored. Clones and per-repository results hold other
// people's content and stay under corpus/local, which git ignores; the aggregate holds
// numbers only and names no repository.
//
// Ages are counted to the day of each repository's last commit, not to today: a backlog
// is judged as it stood when someone last worked in the repository.
//
// This is the only code here that starts a process (git) and, through it, uses the
// network. The check itself does neither.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/ostrenkiy/bycatch/corpus/embed"
	"github.com/ostrenkiy/bycatch/internal/health"
	"github.com/ostrenkiy/bycatch/internal/health/backlogmd"
	"github.com/ostrenkiy/bycatch/internal/health/beads"
	"github.com/ostrenkiy/bycatch/internal/rank"
)

// repo is one line of the list.
type repo struct {
	Store string
	Name  string // owner/name
}

// result is what is kept of one repository.
type result struct {
	N      int            `json:"n"`    // position in the list: the name the aggregate side uses
	Repo   string         `json:"repo"` // owner/name; never copied into the aggregate
	Store  string         `json:"store"`
	Commit string         `json:"commit,omitempty"`
	Error  string         `json:"error,omitempty"`
	Report *health.Report `json:"report,omitempty"`
}

// sparse is what a clone checks out: the folders a backlog can be in.
// Of a Beads folder only the export is taken: some repositories commit a database beside it.
var sparse = []string{"/backlog/", "/.backlog/", "/.beads/issues.jsonl", "/backlog.config.yml"}

func main() {
	list := flag.String("list", "", "the list of repositories: store, tab, owner/name per line")
	out := flag.String("out", "", "directory for the results")
	clones := flag.String("clones", filepath.Join("corpus", "local", "clones"), "directory for the clones")
	limit := flag.Int("limit", 0, "take only the first N repositories of the list")
	minItems := flag.Int("min-items", 20, "a repository counts in the aggregate from this many items")
	minOpen := flag.Int("min-open", 10, "and from this many open items")
	pause := flag.Duration("pause", 2*time.Second, "wait between two clones")
	discard := flag.Bool("discard", false, "delete each clone once its result is written, to save disk space")
	ranker := flag.String("ranker", "lexical", "the duplicate ranker: lexical (the check's own) or embed (an embeddings model, for the comparison)")
	embedURL := flag.String("embed-url", "http://127.0.0.1:11434/api/embed", "with -ranker embed: the embeddings endpoint (Ollama's)")
	embedModel := flag.String("embed-model", "nomic-embed-text", "with -ranker embed: the model")
	embedPrefix := flag.String("embed-prefix", "clustering: ", "with -ranker embed: what the model wants before a text that is compared with others")
	embedStrong := flag.Float64("embed-strong", 0.9, "with -ranker embed: cosine from which two items are strongly alike")
	embedBody := flag.Int("embed-body", 0, "with -ranker embed: runes of the description embedded after the title; 0 is the title alone")
	flag.Parse()
	if *list == "" || *out == "" {
		flag.Usage()
		os.Exit(2)
	}
	repos, err := readList(*list)
	if err != nil {
		fail(err)
	}
	if *limit > 0 && len(repos) > *limit {
		repos = repos[:*limit]
	}
	for _, dir := range []string{*out, filepath.Join(*out, "repos"), *clones} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			fail(err)
		}
	}

	var emb *embed.Ranker
	switch *ranker {
	case "lexical":
	case "embed":
		emb = &embed.Ranker{URL: *embedURL, Model: *embedModel, Prefix: *embedPrefix, Strong: *embedStrong,
			Floor: 0.6, Top: 15, Body: *embedBody,
			Cache: filepath.Join(filepath.Dir(*clones), "embed-cache", strings.NewReplacer("/", "_", ":", "_").Replace(*embedModel)+".jsonl")}
	default:
		fail(fmt.Errorf("no ranker %q: lexical or embed", *ranker))
	}

	ctx := context.Background()
	var results []result
	for i, r := range repos {
		res := result{N: i + 1, Repo: r.Name, Store: r.Store}
		dir := filepath.Join(*clones, strings.ReplaceAll(r.Name, "/", "__"))
		fresh, err := clone(ctx, r.Name, dir)
		if err == nil {
			res.Commit, res.Report, err = check(ctx, r.Store, dir, emb)
		}
		if err != nil {
			res.Error = err.Error()
		}
		results = append(results, res)
		if err := writeJSON(filepath.Join(*out, "repos", fmt.Sprintf("%03d.json", res.N)), res); err != nil {
			fail(err)
		}
		fmt.Fprintln(os.Stderr, line(res))
		if *discard {
			// Only ever a directory this run named itself, under the clones directory.
			os.RemoveAll(dir)
		}
		if fresh && i+1 < len(repos) {
			time.Sleep(*pause)
		}
	}

	agg := aggregate(results, *minItems, *minOpen)
	// The same numbers for each store alone: stores differ more than repositories do.
	stores := map[string][]result{}
	for _, r := range results {
		stores[r.Store] = append(stores[r.Store], r)
	}
	if len(stores) > 1 {
		agg.ByStore = map[string]aggregateDoc{}
		for name, rs := range stores {
			agg.ByStore[name] = aggregate(rs, *minItems, *minOpen)
		}
	}
	if err := writeJSON(filepath.Join(*out, "aggregate.json"), agg); err != nil {
		fail(err)
	}
	if err := os.WriteFile(filepath.Join(*out, "summary.tsv"), []byte(summary(results)), 0o644); err != nil {
		fail(err)
	}
	fmt.Print(agg.text())
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "corpus:", err)
	os.Exit(1)
}

func readList(path string) ([]repo, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []repo
	seen := map[string]bool{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		cells := strings.Split(sc.Text(), "\t")
		if len(cells) < 2 || strings.HasPrefix(cells[0], "#") || cells[0] == "store" {
			continue
		}
		r := repo{Store: strings.TrimSpace(cells[0]), Name: strings.TrimSpace(cells[1])}
		if !validName(r.Name) {
			return nil, fmt.Errorf("%s: %q is not owner/name", path, r.Name)
		}
		if !seen[r.Store+" "+r.Name] {
			seen[r.Store+" "+r.Name] = true
			out = append(out, r)
		}
	}
	return out, sc.Err()
}

// validName holds a repository name to what a host allows, so that a line of the list
// can never be read as an option or a path by git.
func validName(s string) bool {
	owner, name, ok := strings.Cut(s, "/")
	if !ok || owner == "" || name == "" || strings.HasPrefix(owner, "-") || strings.HasPrefix(name, ".") && strings.Trim(name, ".") == "" {
		return false
	}
	for _, r := range owner + name {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '.') {
			return false
		}
	}
	return true
}

// git runs git with settings that keep a repository someone else wrote from doing
// anything but being copied: no hooks, no prompts, no large-file download, no links.
func git(ctx context.Context, dir string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	base := []string{"-c", "core.hooksPath=/dev/null", "-c", "core.symlinks=false", "-c", "protocol.file.allow=never", "-c", "advice.detachedHead=false"}
	cmd := exec.CommandContext(ctx, "git", append(base, args...)...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_LFS_SKIP_SMUDGE=1", "GIT_ASKPASS=true")
	outb, err := cmd.CombinedOutput()
	if err != nil {
		text := strings.TrimSpace(string(outb))
		if len(text) > 300 {
			text = text[len(text)-300:]
		}
		return "", fmt.Errorf("git %s: %v: %s", args[0], err, text)
	}
	return strings.TrimSpace(string(outb)), nil
}

// clone makes the shallow, sparse clone unless it is there already.
func clone(ctx context.Context, name, dir string) (fresh bool, err error) {
	if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
		return false, nil
	}
	if _, err := git(ctx, "", "clone", "--quiet", "--depth", "1", "--single-branch", "--no-tags",
		"--filter=blob:none", "--sparse", "https://github.com/"+name+".git", dir); err != nil {
		os.RemoveAll(dir)
		return true, err
	}
	if _, err := git(ctx, dir, append([]string{"sparse-checkout", "set", "--no-cone"}, sparse...)...); err != nil {
		return true, err
	}
	return true, nil
}

// check runs the health check on a clone, as of its last commit.
func check(ctx context.Context, store, dir string, emb *embed.Ranker) (commit string, rep *health.Report, err error) {
	stamp, err := git(ctx, dir, "log", "-1", "--format=%cI")
	if err != nil {
		return "", nil, err
	}
	at, err := time.Parse(time.RFC3339, stamp)
	if err != nil {
		return "", nil, fmt.Errorf("commit date %q: %v", stamp, err)
	}
	var adapter health.Adapter
	switch store {
	case "backlogmd", "backlog.md":
		adapter = backlogmd.Adapter{}
	case "beads":
		adapter = beads.Adapter{}
	default:
		return stamp, nil, fmt.Errorf("no adapter for store %q", store)
	}
	if !adapter.Find(dir) {
		return stamp, nil, fmt.Errorf("no %s backlog in the clone", adapter.Name())
	}
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("the check panicked: %v", p)
		}
	}()
	b, err := adapter.Load(ctx, dir)
	if err != nil {
		return stamp, nil, err
	}
	opt := health.Options{Now: at, Ranker: rank.Default()}
	if emb != nil {
		emb.Reset()
		opt.Ranker = emb
	}
	rep, err = health.Check(ctx, b, opt)
	if err == nil && emb != nil {
		// The rules are the check's; the ranker is not. A run says which one it used.
		rep.Version += "+" + emb.Name()
	}
	return stamp, rep, err
}

func writeJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o644)
}

func line(r result) string {
	if r.Error != "" {
		return fmt.Sprintf("%3d  %-40s  failed: %s", r.N, r.Repo, r.Error)
	}
	return fmt.Sprintf("%3d  %-40s  %4d items %4d open  score %3d", r.N, r.Repo, r.Report.Items, r.Report.Open, r.Report.Score)
}

// summary is one line per repository, with its name: for the person running the corpus,
// not for the report.
func summary(results []result) string {
	var b strings.Builder
	b.WriteString("n\trepo\tstore\tas_of\titems\topen\tscore")
	for _, k := range health.Formula().Kinds {
		b.WriteString("\t" + k.Kind + "\t" + k.Kind + "_rate")
	}
	b.WriteString("\tcandidates\tskipped\terror\n")
	for _, r := range results {
		if r.Report == nil {
			fmt.Fprintf(&b, "%d\t%s\t%s\t\t\t\t%s\t\t\t%s\n", r.N, r.Repo, r.Store, strings.Repeat("\t\t", len(health.Formula().Kinds)-1), r.Error)
			continue
		}
		rep := r.Report
		fmt.Fprintf(&b, "%d\t%s\t%s\t%s\t%d\t%d\t%d", r.N, r.Repo, r.Store, rep.AsOf, rep.Items, rep.Open, rep.Score)
		for _, k := range rep.Kinds {
			if !k.Checked {
				b.WriteString("\t\t")
				continue
			}
			fmt.Fprintf(&b, "\t%d\t%.3f", k.Findings, k.Rate)
		}
		fmt.Fprintf(&b, "\t%d\t%d\t\n", len(rep.Candidates), len(rep.Skipped))
	}
	return b.String()
}

// spread is the middle and the range of one number across repositories.
type spread struct {
	N      int     `json:"n"`
	Min    float64 `json:"min"`
	Q1     float64 `json:"q1"`
	Median float64 `json:"median"`
	Q3     float64 `json:"q3"`
	Max    float64 `json:"max"`
	// NonZero is how many repositories have any of it.
	NonZero int `json:"non_zero"`
}

func spreadOf(vals []float64) spread {
	s := spread{N: len(vals)}
	if len(vals) == 0 {
		return s
	}
	sort.Float64s(vals)
	at := func(q float64) float64 { // linear interpolation between neighbours
		pos := q * float64(len(vals)-1)
		lo, hi := int(math.Floor(pos)), int(math.Ceil(pos))
		return vals[lo] + (vals[hi]-vals[lo])*(pos-float64(lo))
	}
	s.Min, s.Q1, s.Median, s.Q3, s.Max = vals[0], at(0.25), at(0.5), at(0.75), vals[len(vals)-1]
	for _, v := range vals {
		if v > 0 {
			s.NonZero++
		}
	}
	return s
}

// aggregateDoc is the part of a run that may leave the machine: numbers, no names.
type aggregateDoc struct {
	Version  string         `json:"version"`
	Listed   int            `json:"listed"`
	Checked  int            `json:"checked"` // read without an error
	Counted  int            `json:"counted"` // of those, large enough to count
	MinItems int            `json:"min_items"`
	MinOpen  int            `json:"min_open"`
	Stores   map[string]int `json:"stores"` // counted repositories per store
	Items    spread         `json:"items"`
	Open     spread         `json:"open"`
	Score    spread         `json:"score"`
	// Rates is, per kind of finding, the share of open items its findings touch.
	Rates map[string]spread `json:"rates"`
	// Totals pools all counted repositories: open items touched per kind, and all open
	// items. The spread above is the number to quote; this is for scale.
	Totals    map[string]int `json:"totals"`
	TotalOpen int            `json:"total_open"`
	// Candidates is how many pairs the ranker proposed in all, strong or not.
	Candidates       int `json:"candidates"`
	StrongCandidates int `json:"strong_candidates"`
	// Reported is how many of the strong pairs a check would name (health.Candidate.Reported).
	Reported int                     `json:"reported_pairs"`
	ByStore  map[string]aggregateDoc `json:"by_store,omitempty"`
}

func aggregate(results []result, minItems, minOpen int) aggregateDoc {
	agg := aggregateDoc{Version: health.Version, Listed: len(results), MinItems: minItems, MinOpen: minOpen,
		Stores: map[string]int{}, Rates: map[string]spread{}, Totals: map[string]int{}}
	var items, open, scores []float64
	rates := map[string][]float64{}
	for _, r := range results {
		if r.Report == nil {
			continue
		}
		agg.Checked++
		rep := r.Report
		if rep.Items < minItems || rep.Open < minOpen {
			continue
		}
		agg.Counted++
		agg.Stores[rep.Store]++
		items, open, scores = append(items, float64(rep.Items)), append(open, float64(rep.Open)), append(scores, float64(rep.Score))
		agg.TotalOpen += rep.Open
		for _, k := range rep.Kinds {
			if !k.Checked {
				continue
			}
			rates[k.Kind] = append(rates[k.Kind], k.Rate)
			agg.Totals[k.Kind] += k.Affected
		}
		for _, c := range rep.Candidates {
			agg.Candidates++
			if c.Strong {
				agg.StrongCandidates++
			}
			if c.Reported() {
				agg.Reported++
			}
		}
	}
	agg.Items, agg.Open, agg.Score = spreadOf(items), spreadOf(open), spreadOf(scores)
	for kind, vals := range rates {
		agg.Rates[kind] = spreadOf(vals)
	}
	return agg
}

func (a aggregateDoc) text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "\n%s · %d listed, %d read, %d counted (at least %d items and %d open)\n", a.Version, a.Listed, a.Checked, a.Counted, a.MinItems, a.MinOpen)
	row := func(name string, s spread, pct bool) {
		f := func(v float64) string {
			if pct {
				return fmt.Sprintf("%5.1f%%", v*100)
			}
			return fmt.Sprintf("%6.0f", v)
		}
		fmt.Fprintf(&b, "%-18s median %s   range %s to %s   quartiles %s to %s   in %d of %d\n", name, f(s.Median), f(s.Min), f(s.Max), f(s.Q1), f(s.Q3), s.NonZero, s.N)
	}
	row("items", a.Items, false)
	row("open items", a.Open, false)
	row("score", a.Score, false)
	b.WriteString("share of open items touched, per repository:\n")
	for _, k := range health.Formula().Kinds {
		if s, ok := a.Rates[k.Kind]; ok {
			row(k.Kind, s, true)
		}
	}
	fmt.Fprintf(&b, "candidate pairs: %d, of them strong: %d, reported: %d\n", a.Candidates, a.StrongCandidates, a.Reported)
	names := make([]string, 0, len(a.ByStore))
	for name := range a.ByStore {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		b.WriteString("\n== " + name + a.ByStore[name].text())
	}
	return b.String()
}
