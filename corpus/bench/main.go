// Command bench builds the duplicate benchmark from a corpus run.
//
//	go run ./corpus/bench -run corpus/local/bench-run -out corpus/local/bench
//
// A benchmark that holds only what the detector flagged can measure false alarms and
// never misses. So the pool of pairs is filled from several sides, each pair of two
// open items of one repository:
//
//	strong     pairs the duplicate ranker calls strong: what the check reports
//	weak       pairs the ranker proposed below that line, in three bands of its score
//	sibling    two children of one parent that the ranker did not propose
//	trigram    titles that share most of their letter triples (another lexical method)
//	body       descriptions that are close by weighted word overlap (no titles involved)
//	random     pairs nobody proposed
//
// A seeded sample is drawn from each side, spread over the repositories, and written
// twice: pairs.jsonl says where each pair came from, and sheet.jsonl is what a labeler
// sees: both items in random order, pairs in random order, and nothing about which
// method proposed a pair or what the ranker made of it.
//
// Everything written here holds other people's backlog content and stays under
// corpus/local, which git ignores.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"

	"github.com/ostrenkiy/bycatch/internal/health"
	"github.com/ostrenkiy/bycatch/internal/health/backlogmd"
	"github.com/ostrenkiy/bycatch/internal/health/beads"
)

// The quotas of the sample and how many pairs one repository may give to a stratum.
var strata = []struct {
	name    string
	quota   int
	perRepo int
}{
	{"strong", 1 << 20, 1 << 20}, // every one: what the check reports is measured whole, not sampled
	{"weak-high", 40, 6},         // ranker score from 0.30 up to the strong line
	{"weak-mid", 35, 6},          // 0.15 to 0.30
	{"weak-low", 25, 6},          // below 0.15
	{"sibling", 30, 4},
	{"trigram", 40, 6},
	{"body", 40, 6},
	{"random", 60, 4},
}

const (
	trigramFloor = 0.5 // Jaccard of title trigrams from which a pair is proposed
	bodyFloor    = 0.6 // cosine of weighted body words from which a pair is proposed
	bodyMinWords = 20  // a body shorter than this says too little to compare
	perMethod    = 300 // pairs one method may propose in one repository, best first
)

// pair is one candidate with everything known about where it came from.
type pair struct {
	ID      string   `json:"pair,omitempty"`
	RepoN   int      `json:"repo_n"`
	Repo    string   `json:"repo"`
	A       string   `json:"a"`
	B       string   `json:"b"`
	Stratum string   `json:"stratum"`
	Sources []string `json:"sources"`
	Score   float64  `json:"ranker_score"`
	Strong  bool     `json:"ranker_strong"`
	Trigram float64  `json:"trigram,omitempty"`
	Body    float64  `json:"body_cosine,omitempty"`
	Sibling bool     `json:"sibling,omitempty"`

	ia, ib int // positions of the two items in the repository's list
}

// shown is one item as a labeler sees it.
type shown struct {
	ID       string   `json:"id"`
	Title    string   `json:"title"`
	Status   string   `json:"status"`
	Parent   string   `json:"parent,omitempty"`
	Created  string   `json:"created,omitempty"`
	Labels   []string `json:"labels,omitempty"`
	Body     string   `json:"body,omitempty"`
	Criteria []string `json:"criteria,omitempty"`
}

type sheetRow struct {
	Pair string `json:"pair"`
	A    shown  `json:"a"`
	B    shown  `json:"b"`
}

type runResult struct {
	N      int            `json:"n"`
	Repo   string         `json:"repo"`
	Store  string         `json:"store"`
	Report *health.Report `json:"report"`
}

func main() {
	run := flag.String("run", "", "directory of a corpus run (its repos/ folder is read)")
	clones := flag.String("clones", filepath.Join("corpus", "local", "clones"), "directory of the clones")
	out := flag.String("out", "", "directory for the benchmark")
	seed := flag.Uint64("seed", 20261215, "seed of the sample")
	only := flag.String("only", "", "write only these strata (comma separated), for a sample that asks one thing")
	full := flag.String("full", "", "strata (comma separated) of which every pair is taken, as of strong")
	start := flag.Int("start", 1, "number of the first pair, so that two samples do not share ids")
	features := flag.String("features", "", "instead of sampling: for every pair of this benchmark.jsonl that the run holds, print what a detector could know about it, tab separated")
	more := flag.String("more", "", "after a first sample: write every pair of these strata (comma separated) that pairs.jsonl does not hold yet to more-pairs.jsonl and more-sheet.jsonl")
	unlabeled := flag.String("unlabeled", "", "for a run of another detector: write every pair the run reports that these benchmark.jsonl files (comma separated) do not hold to pairs.jsonl and sheet.jsonl of -out")
	flag.Parse()
	if *run == "" || *out == "" {
		flag.Usage()
		os.Exit(2)
	}
	files, err := filepath.Glob(filepath.Join(*run, "repos", "*.json"))
	if err != nil || len(files) == 0 {
		fail(fmt.Errorf("no results under %s", filepath.Join(*run, "repos")))
	}
	sort.Strings(files)
	if err := os.MkdirAll(*out, 0o755); err != nil {
		fail(err)
	}

	if *features != "" {
		if err := writeFeatures(*features, files, *clones); err != nil {
			fail(err)
		}
		return
	}
	rng := rand.New(rand.NewPCG(*seed, *seed^0x9e3779b97f4a7c15))
	pool := map[string][][]pair{} // stratum → one shuffled list per repository
	items := map[int][]health.Item{}
	available := map[string]int{}
	reported := map[string]bool{} // repository, a, b of every pair a run reports
	for _, f := range files {
		var r runResult
		data, err := os.ReadFile(f)
		if err != nil {
			fail(err)
		}
		if err := json.Unmarshal(data, &r); err != nil {
			fail(fmt.Errorf("%s: %v", f, err))
		}
		if r.Report == nil || adapterFor(r.Store) == nil {
			continue
		}
		dir := filepath.Join(*clones, strings.ReplaceAll(r.Repo, "/", "__"))
		b, err := adapterFor(r.Store).Load(context.Background(), dir)
		if err != nil {
			fmt.Fprintf(os.Stderr, "%d: %v\n", r.N, err)
			continue
		}
		its := b.Items
		sort.SliceStable(its, func(i, j int) bool { return health.LessID(its[i].ID, its[j].ID) })
		items[r.N] = its
		for _, c := range r.Report.Candidates {
			if c.Reported() {
				reported[pairKey(r.N, c.A, c.B)] = true
			}
		}
		for stratum, ps := range propose(r, its, rng) {
			available[stratum] += len(ps)
			rng.Shuffle(len(ps), func(i, j int) { ps[i], ps[j] = ps[j], ps[i] })
			pool[stratum] = append(pool[stratum], ps)
		}
	}

	if *more != "" {
		if err := writeMore(*out, strings.Split(*more, ","), pool, items, rng); err != nil {
			fail(err)
		}
		return
	}
	if *unlabeled != "" {
		if err := writeUnlabeled(*out, strings.Split(*unlabeled, ","), reported, pool["strong"], items, *start, rng); err != nil {
			fail(err)
		}
		return
	}

	// Draw: one pair from each repository in turn, so that no repository fills a
	// stratum, and no pair is drawn twice.
	var sample []pair
	taken := map[string]bool{}
	drawn := map[string]int{}
	wanted := map[string]bool{}
	for _, name := range strings.Split(*only, ",") {
		if name = strings.TrimSpace(name); name != "" {
			wanted[name] = true
		}
	}
	whole := map[string]bool{"strong": true}
	for _, name := range strings.Split(*full, ",") {
		whole[strings.TrimSpace(name)] = true
	}
	for _, s := range strata {
		if whole[s.name] {
			s.quota, s.perRepo = 1<<20, 1<<20
		}
		if len(wanted) > 0 && !wanted[s.name] {
			drawn[s.name] = len(sample)
			continue
		}
		lists := pool[s.name]
		rng.Shuffle(len(lists), func(i, j int) { lists[i], lists[j] = lists[j], lists[i] })
		gave := make([]int, len(lists))
		series := map[string]int{}
		for n := 0; n < s.quota; {
			took := false
			for i := range lists {
				if n >= s.quota {
					break
				}
				for len(lists[i]) > 0 && gave[i] < s.perRepo {
					p := lists[i][0]
					lists[i] = lists[i][1:]
					key := fmt.Sprintf("%d\x00%s\x00%s", p.RepoN, p.A, p.B)
					// One series of tasks cut from a template would otherwise be
					// most of a stratum: at most three pairs that begin alike.
					lead := fmt.Sprintf("%d\x00%s", p.RepoN, leadWords(items[p.RepoN][p.ia].Title, 3))
					if taken[key] || (!whole[s.name] && series[lead] >= 3) {
						continue
					}
					taken[key] = true
					series[lead]++
					p.Stratum = s.name
					sample = append(sample, p)
					gave[i]++
					n++
					took = true
					break
				}
			}
			if !took {
				break
			}
		}
		drawn[s.name] = len(sample)
	}

	rng.Shuffle(len(sample), func(i, j int) { sample[i], sample[j] = sample[j], sample[i] })
	var sheet []sheetRow
	for i := range sample {
		p := &sample[i]
		p.ID = fmt.Sprintf("p%03d", *start+i)
		a, b := show(items[p.RepoN][p.ia]), show(items[p.RepoN][p.ib])
		if rng.IntN(2) == 1 {
			a, b = b, a
		}
		sheet = append(sheet, sheetRow{Pair: p.ID, A: a, B: b})
	}
	if err := writeLines(filepath.Join(*out, "pairs.jsonl"), sample); err != nil {
		fail(err)
	}
	if err := writeLines(filepath.Join(*out, "sheet.jsonl"), sheet); err != nil {
		fail(err)
	}

	fmt.Printf("%d repositories, seed %d\n%-10s %9s %7s\n", len(items), *seed, "stratum", "available", "sampled")
	prev := 0
	for _, s := range strata {
		fmt.Printf("%-10s %9d %7d\n", s.name, available[s.name], drawn[s.name]-prev)
		prev = drawn[s.name]
	}
	repos := map[int]bool{}
	for _, p := range sample {
		repos[p.RepoN] = true
	}
	fmt.Printf("%d pairs from %d repositories\n", len(sample), len(repos))
}

// adapterFor names the adapter that reads a store of the corpus list, nil for a store
// that is not read.
func adapterFor(store string) health.Adapter {
	switch store {
	case "backlogmd", "backlog.md":
		return backlogmd.Adapter{}
	case "beads":
		return beads.Adapter{}
	}
	return nil
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "bench:", err)
	os.Exit(1)
}

func writeLines[T any](path string, rows []T) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	w := bufio.NewWriter(f)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	for _, r := range rows {
		if err := enc.Encode(r); err != nil {
			f.Close()
			return err
		}
	}
	if err := w.Flush(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// propose fills every stratum for one repository.
func propose(r runResult, its []health.Item, rng *rand.Rand) map[string][]pair {
	at := map[string]int{}
	var live []int
	for i, it := range its {
		at[it.ID] = i
		if it.Status.Live() && !it.Shelved {
			live = append(live, i)
		}
	}
	type key struct{ a, b int }
	all := map[key]*pair{}
	get := func(i, j int) *pair {
		if i > j {
			i, j = j, i
		}
		p := all[key{i, j}]
		if p == nil {
			p = &pair{RepoN: r.N, Repo: r.Repo, A: its[i].ID, B: its[j].ID, ia: i, ib: j}
			all[key{i, j}] = p
		}
		return p
	}

	for _, c := range r.Report.Candidates {
		i, okA := at[c.A]
		j, okB := at[c.B]
		if !okA || !okB {
			continue
		}
		p := get(i, j)
		p.Score, p.Strong = c.Score, c.Strong
		p.Sources = append(p.Sources, "ranker")
	}

	// Siblings: children of one parent.
	kids := map[string][]int{}
	for _, i := range live {
		if par := its[i].Parent; par != "" {
			kids[par] = append(kids[par], i)
		}
	}
	for _, group := range kids {
		for x := 0; x < len(group); x++ {
			for y := x + 1; y < len(group); y++ {
				p := get(group[x], group[y])
				p.Sibling = true
				p.Sources = append(p.Sources, "sibling")
			}
		}
	}

	// Title trigrams.
	grams := make([]map[string]bool, len(its))
	for _, i := range live {
		grams[i] = trigrams(its[i].Title)
	}
	type scored struct {
		i, j int
		v    float64
	}
	var close []scored
	for x := 0; x < len(live); x++ {
		for y := x + 1; y < len(live); y++ {
			if v := jaccard(grams[live[x]], grams[live[y]]); v >= trigramFloor {
				close = append(close, scored{live[x], live[y], v})
			}
		}
	}
	sort.Slice(close, func(a, b int) bool {
		if close[a].v != close[b].v {
			return close[a].v > close[b].v
		}
		return close[a].i*len(its)+close[a].j < close[b].i*len(its)+close[b].j
	})
	for _, c := range close[:min(len(close), perMethod)] {
		p := get(c.i, c.j)
		p.Trigram = c.v
		p.Sources = append(p.Sources, "trigram")
	}

	// Body words, weighted by how rare a word is among the open items.
	vecs, norms := bodyVectors(its, live)
	var alike []scored
	for x := 0; x < len(live); x++ {
		if norms[live[x]] == 0 {
			continue
		}
		for y := x + 1; y < len(live); y++ {
			if norms[live[y]] == 0 {
				continue
			}
			if v := dot(vecs[live[x]], vecs[live[y]]) / (norms[live[x]] * norms[live[y]]); v >= bodyFloor {
				alike = append(alike, scored{live[x], live[y], v})
			}
		}
	}
	sort.Slice(alike, func(a, b int) bool {
		if alike[a].v != alike[b].v {
			return alike[a].v > alike[b].v
		}
		return alike[a].i*len(its)+alike[a].j < alike[b].i*len(its)+alike[b].j
	})
	for _, c := range alike[:min(len(alike), perMethod)] {
		p := get(c.i, c.j)
		p.Body = c.v
		p.Sources = append(p.Sources, "body")
	}

	// Random pairs that nobody proposed.
	tries := 40
	if n := len(live); n >= 2 {
		for range tries {
			i, j := live[rng.IntN(n)], live[rng.IntN(n)]
			if i == j {
				continue
			}
			if i > j {
				i, j = j, i
			}
			if all[key{i, j}] == nil {
				p := get(i, j)
				p.Sources = append(p.Sources, "random")
			}
		}
	}

	// Each pair goes to one stratum: what the ranker made of it first, and for pairs
	// the ranker did not propose, the method that did.
	out := map[string][]pair{}
	keys := make([]key, 0, len(all))
	for k := range all {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(a, b int) bool {
		if keys[a].a != keys[b].a {
			return keys[a].a < keys[b].a
		}
		return keys[a].b < keys[b].b
	})
	for _, k := range keys {
		p := all[k]
		ranked := len(p.Sources) > 0 && p.Sources[0] == "ranker"
		var s string
		switch {
		case p.Strong:
			s = "strong"
		// A pair another method found counts for that method even when the ranker
		// proposed it weakly: those are the pairs the ranker may be missing.
		case p.Trigram > 0:
			s = "trigram"
		case p.Body > 0:
			s = "body"
		case ranked && p.Score >= 0.30:
			s = "weak-high"
		case ranked && p.Score >= 0.15:
			s = "weak-mid"
		case ranked:
			s = "weak-low"
		case p.Sibling:
			s = "sibling"
		default:
			s = "random"
		}
		out[s] = append(out[s], *p)
	}
	return out
}

func leadWords(title string, n int) string {
	f := strings.Fields(strings.ToLower(title))
	return strings.Join(f[:min(n, len(f))], " ")
}

// plain is a text in lower case with everything but letters and digits made a space.
func plain(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		} else {
			b.WriteByte(' ')
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

func trigrams(title string) map[string]bool {
	r := []rune(" " + plain(title) + " ")
	out := map[string]bool{}
	for i := 0; i+3 <= len(r); i++ {
		out[string(r[i:i+3])] = true
	}
	return out
}

func jaccard(a, b map[string]bool) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	if len(a) > len(b) {
		a, b = b, a
	}
	both := 0
	for g := range a {
		if b[g] {
			both++
		}
	}
	return float64(both) / float64(len(a)+len(b)-both)
}

// bodyVectors weighs each word of a body by log(N/df) over the open items.
func bodyVectors(its []health.Item, live []int) (vecs []map[string]float64, norms []float64) {
	vecs, norms = make([]map[string]float64, len(its)), make([]float64, len(its))
	df := map[string]int{}
	words := map[int][]string{}
	for _, i := range live {
		w := strings.Fields(plain(its[i].Body))
		if len(w) < bodyMinWords {
			continue
		}
		words[i] = w
		seen := map[string]bool{}
		for _, t := range w {
			if len(t) >= 3 && !seen[t] {
				seen[t] = true
				df[t]++
			}
		}
	}
	n := float64(len(words))
	for i, w := range words {
		v := map[string]float64{}
		for _, t := range w {
			if len(t) >= 3 {
				v[t]++
			}
		}
		var sum float64
		for t, tf := range v {
			x := (1 + math.Log(tf)) * math.Log(n/float64(df[t]))
			v[t] = x
			sum += x * x
		}
		vecs[i], norms[i] = v, math.Sqrt(sum)
	}
	return vecs, norms
}

func dot(a, b map[string]float64) float64 {
	if len(a) > len(b) {
		a, b = b, a
	}
	var s float64
	for t, x := range a {
		s += x * b[t]
	}
	return s
}

func clip(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= n {
		return string(r)
	}
	return string(r[:n]) + " […]"
}

func show(it health.Item) shown {
	s := shown{ID: it.ID, Title: clip(it.Title, 200), Status: string(it.Status), Parent: it.Parent, Labels: it.Labels, Body: clip(it.Body, 600)}
	if !it.Created.IsZero() {
		s.Created = it.Created.Format("2006-01-02")
	}
	for i, c := range it.Criteria {
		if i == 5 {
			s.Criteria = append(s.Criteria, fmt.Sprintf("(%d more)", len(it.Criteria)-5))
			break
		}
		s.Criteria = append(s.Criteria, clip(c, 160))
	}
	return s
}

// writeMore writes, for the strata named, every pair of the pool that the first sample
// left out, numbered on from the first sample's last pair.
func writeMore(out string, names []string, pool map[string][][]pair, items map[int][]health.Item, rng *rand.Rand) error {
	have := map[string]bool{}
	f, err := os.Open(filepath.Join(out, "pairs.jsonl"))
	if err != nil {
		return err
	}
	n := 0
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		var p pair
		if err := json.Unmarshal(sc.Bytes(), &p); err != nil {
			f.Close()
			return err
		}
		have[fmt.Sprintf("%d\x00%s\x00%s", p.RepoN, p.A, p.B)] = true
		n++
	}
	f.Close()
	if err := sc.Err(); err != nil {
		return err
	}

	var rest []pair
	for _, name := range names {
		name = strings.TrimSpace(name)
		for _, list := range pool[name] {
			for _, p := range list {
				if !have[fmt.Sprintf("%d\x00%s\x00%s", p.RepoN, p.A, p.B)] {
					p.Stratum = name
					rest = append(rest, p)
				}
			}
		}
	}
	// A fixed order first, so that the shuffle does not depend on how the pool was built.
	sort.Slice(rest, func(i, j int) bool {
		a, b := rest[i], rest[j]
		if a.RepoN != b.RepoN {
			return a.RepoN < b.RepoN
		}
		if a.ia != b.ia {
			return a.ia < b.ia
		}
		return a.ib < b.ib
	})
	rng.Shuffle(len(rest), func(i, j int) { rest[i], rest[j] = rest[j], rest[i] })
	var sheet []sheetRow
	for i := range rest {
		p := &rest[i]
		p.ID = fmt.Sprintf("p%04d", n+i+1)
		a, b := show(items[p.RepoN][p.ia]), show(items[p.RepoN][p.ib])
		if rng.IntN(2) == 1 {
			a, b = b, a
		}
		sheet = append(sheet, sheetRow{Pair: p.ID, A: a, B: b})
	}
	if err := writeLines(filepath.Join(out, "more-pairs.jsonl"), rest); err != nil {
		return err
	}
	if err := writeLines(filepath.Join(out, "more-sheet.jsonl"), sheet); err != nil {
		return err
	}
	fmt.Printf("%d more pairs of %s\n", len(rest), strings.Join(names, ", "))
	return nil
}

func pairKey(repo int, a, b string) string {
	if b < a {
		a, b = b, a
	}
	return fmt.Sprintf("%d\x00%s\x00%s", repo, a, b)
}

// writeUnlabeled writes a sheet of the pairs a run reports that no benchmark file named
// holds: what a detector other than the one the pool was built with reports outside the
// pool. Its precision cannot be stated before they are labeled.
func writeUnlabeled(out string, benches []string, reported map[string]bool, strong [][]pair, items map[int][]health.Item, start int, rng *rand.Rand) error {
	have := map[string]bool{}
	for _, path := range benches {
		f, err := os.Open(strings.TrimSpace(path))
		if err != nil {
			return err
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 1<<20), 1<<20)
		for sc.Scan() {
			var l labeled
			if err := json.Unmarshal(sc.Bytes(), &l); err != nil {
				f.Close()
				return err
			}
			if l.Label != "" {
				have[pairKey(l.RepoN, l.A, l.B)] = true
			}
		}
		f.Close()
		if err := sc.Err(); err != nil {
			return err
		}
	}
	var rest []pair
	for _, list := range strong {
		for _, p := range list {
			if k := pairKey(p.RepoN, p.A, p.B); reported[k] && !have[k] {
				p.Stratum = "strong"
				rest = append(rest, p)
			}
		}
	}
	sort.Slice(rest, func(i, j int) bool {
		a, b := rest[i], rest[j]
		if a.RepoN != b.RepoN {
			return a.RepoN < b.RepoN
		}
		if a.ia != b.ia {
			return a.ia < b.ia
		}
		return a.ib < b.ib
	})
	rng.Shuffle(len(rest), func(i, j int) { rest[i], rest[j] = rest[j], rest[i] })
	var sheet []sheetRow
	for i := range rest {
		p := &rest[i]
		p.ID = fmt.Sprintf("p%04d", start+i)
		a, b := show(items[p.RepoN][p.ia]), show(items[p.RepoN][p.ib])
		if rng.IntN(2) == 1 {
			a, b = b, a
		}
		sheet = append(sheet, sheetRow{Pair: p.ID, A: a, B: b})
	}
	if err := writeLines(filepath.Join(out, "pairs.jsonl"), rest); err != nil {
		return err
	}
	if err := writeLines(filepath.Join(out, "sheet.jsonl"), sheet); err != nil {
		return err
	}
	fmt.Printf("%d reported pairs without a label\n", len(rest))
	return nil
}

// labeled is one line of benchmark.jsonl.
type labeled struct {
	Pair    string `json:"pair"`
	RepoN   int    `json:"repo_n"`
	A       string `json:"a"`
	B       string `json:"b"`
	Stratum string `json:"stratum"`
	Label   string `json:"label"`
}

// writeFeatures prints, for each labeled pair, the ranker's score and what else can be
// read off the backlog without knowing the label: how many other open items each of the
// two is alike to (a pair is two, a series cut from a template is many), how alike the
// titles and the bodies are, and how far apart the two were filed.
func writeFeatures(bench string, files []string, clones string) error {
	f, err := os.Open(bench)
	if err != nil {
		return err
	}
	byRepo := map[int][]labeled{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		var l labeled
		if err := json.Unmarshal(sc.Bytes(), &l); err != nil {
			f.Close()
			return err
		}
		byRepo[l.RepoN] = append(byRepo[l.RepoN], l)
	}
	f.Close()

	fmt.Println("pair\trepo_n\tstratum\tlabel\tscore\tstrong\tsame_title\ttrigram\tbody\tdeg30_a\tdeg30_b\tdeg50_a\tdeg50_b\ttdeg_a\ttdeg_b\tlead_a\tlead_b\tgap_days\topen")
	for _, file := range files {
		var r runResult
		data, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		if err := json.Unmarshal(data, &r); err != nil {
			return err
		}
		pairs := byRepo[r.N]
		if r.Report == nil || len(pairs) == 0 {
			continue
		}
		if adapterFor(r.Store) == nil {
			continue
		}
		b, err := adapterFor(r.Store).Load(context.Background(), filepath.Join(clones, strings.ReplaceAll(r.Repo, "/", "__")))
		if err != nil {
			return err
		}
		its := b.Items
		at := map[string]int{}
		var live []int
		for i, it := range its {
			at[it.ID] = i
			if it.Status.Live() && !it.Shelved {
				live = append(live, i)
			}
		}
		type sk struct{ a, b string }
		score := map[sk]health.Candidate{}
		deg30, deg50 := map[string]int{}, map[string]int{}
		for _, c := range r.Report.Candidates {
			score[sk{c.A, c.B}], score[sk{c.B, c.A}] = c, c
			if c.Score >= 0.30 {
				deg30[c.A]++
				deg30[c.B]++
			}
			if c.Strong {
				deg50[c.A]++
				deg50[c.B]++
			}
		}
		grams := map[int]map[string]bool{}
		lead := map[string]int{}
		for _, i := range live {
			grams[i] = trigrams(its[i].Title)
			lead[leadWords(its[i].Title, 3)]++
		}
		tdeg := map[int]int{}
		for x := 0; x < len(live); x++ {
			for y := x + 1; y < len(live); y++ {
				if jaccard(grams[live[x]], grams[live[y]]) >= trigramFloor {
					tdeg[live[x]]++
					tdeg[live[y]]++
				}
			}
		}
		vecs, norms := bodyVectors(its, live)
		for _, l := range pairs {
			i, okA := at[l.A]
			j, okB := at[l.B]
			if !okA || !okB {
				continue
			}
			c := score[sk{l.A, l.B}]
			body := 0.0
			if norms[i] > 0 && norms[j] > 0 {
				body = dot(vecs[i], vecs[j]) / (norms[i] * norms[j])
			}
			gap := -1
			if !its[i].Created.IsZero() && !its[j].Created.IsZero() {
				gap = int(math.Abs(its[i].Created.Sub(its[j].Created).Hours()) / 24)
			}
			same := 0
			if plain(its[i].Title) == plain(its[j].Title) {
				same = 1
			}
			strong := 0
			if c.Strong {
				strong = 1
			}
			fmt.Printf("%s\t%d\t%s\t%s\t%.3f\t%d\t%d\t%.3f\t%.3f\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\n",
				l.Pair, r.N, l.Stratum, l.Label, c.Score, strong, same, jaccard(trigrams(its[i].Title), trigrams(its[j].Title)), body,
				deg30[l.A], deg30[l.B], deg50[l.A], deg50[l.B], tdeg[i], tdeg[j],
				lead[leadWords(its[i].Title, 3)], lead[leadWords(its[j].Title, 3)], gap, len(live))
		}
	}
	return nil
}
