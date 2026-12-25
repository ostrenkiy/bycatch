// Package embed is a duplicate ranker that compares what tasks mean, not which words
// they use: each open task is turned into a vector by an embeddings model behind a local
// HTTP endpoint (Ollama's /api/embed), and two tasks are alike as far as their vectors
// point the same way.
//
// It exists for the comparison on the duplicate benchmark and is used by the corpus
// runner only. The health check's own ranker is the lexical one: the check makes no
// network call, and nothing under internal/health may import this package.
package embed

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/ostrenkiy/bycatch/internal/rank"
)

// Ranker implements rank.Ranker over an embeddings endpoint.
type Ranker struct {
	URL    string  // the endpoint, for example http://127.0.0.1:11434/api/embed
	Model  string  // the model's name at that endpoint
	Prefix string  // what the model wants before a text to be compared with others, or ""
	Strong float64 // cosine from which two tasks are called strongly alike
	Floor  float64 // candidates below this cosine are not returned
	Top    int     // at most this many candidates per task, best first
	Body   int     // runes of the description embedded after the title; 0 is the title alone
	Cache  string  // a file that keeps vectors between runs, or "" for none

	mu     sync.Mutex
	loaded bool
	known  map[string][]float32 // hash of a text → its vector, unit length
	last   rank.Queryer         // the database rows was read from
	rows   []row
}

type row struct {
	id  int64
	vec []float32
}

// Name says which model and which line a run was made with, for the run's records.
func (r *Ranker) Name() string {
	what := "title"
	if r.Body > 0 {
		what = fmt.Sprintf("title+%d", r.Body)
	}
	return fmt.Sprintf("%s(%s)@%.2f", r.Model, what, r.Strong)
}

// text is what is embedded of a task.
func (r *Ranker) text(title, body string) string {
	t := strings.TrimSpace(title)
	if b := []rune(strings.TrimSpace(body)); r.Body > 0 && len(b) > 0 {
		t += "\n\n" + string(b[:min(len(b), r.Body)])
	}
	return r.Prefix + t
}

// Duplicates returns the open tasks whose vectors are closest to d's, best first.
func (r *Ranker) Duplicates(ctx context.Context, q rank.Queryer, d rank.Draft, _ time.Time) ([]rank.Match, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.read(ctx, q); err != nil {
		return nil, err
	}
	var mine []float32
	for _, x := range r.rows {
		if x.id == d.Exclude {
			mine = x.vec
		}
	}
	if mine == nil {
		vecs, err := r.vectors(ctx, []string{r.text(d.Title, d.Why)})
		if err != nil {
			return nil, err
		}
		mine = vecs[0]
	}
	var out []rank.Match
	for _, x := range r.rows {
		if x.id == d.Exclude {
			continue
		}
		if s := dot(mine, x.vec); s >= r.Floor {
			out = append(out, rank.Match{TaskID: x.id, Score: s, Strong: s >= r.Strong,
				Reasons: []string{fmt.Sprintf("alike in meaning: %.2f", s)}})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		return out[i].TaskID < out[j].TaskID
	})
	if r.Top > 0 && len(out) > r.Top {
		// Every strong candidate stays: the pair rule counts them.
		n := r.Top
		for n < len(out) && out[n].Strong {
			n++
		}
		out = out[:n]
	}
	return out, nil
}

// Reset forgets the backlog that was read last. The corpus runner calls it between two
// repositories: a database is known by its address, and a new one may get the address
// of one that was closed.
func (r *Ranker) Reset() {
	r.mu.Lock()
	r.last, r.rows = nil, nil
	r.mu.Unlock()
}

// Lessons is not what this ranker is for.
func (r *Ranker) Lessons(context.Context, rank.Queryer, rank.Draft, int) ([]int64, error) {
	return nil, nil
}

// read loads the open tasks of q and their vectors, once per database.
func (r *Ranker) read(ctx context.Context, q rank.Queryer) error {
	if r.last == q && r.rows != nil {
		return nil
	}
	rs, err := q.QueryContext(ctx, `SELECT id, title, why FROM task WHERE status IN ('open','active') ORDER BY id`)
	if err != nil {
		return err
	}
	var ids []int64
	var texts []string
	for rs.Next() {
		var id int64
		var title, why string
		if err := rs.Scan(&id, &title, &why); err != nil {
			rs.Close()
			return err
		}
		ids = append(ids, id)
		texts = append(texts, r.text(title, why))
	}
	if err := rs.Close(); err != nil {
		return err
	}
	vecs, err := r.vectors(ctx, texts)
	if err != nil {
		return err
	}
	r.rows = make([]row, len(ids))
	for i := range ids {
		r.rows[i] = row{ids[i], vecs[i]}
	}
	r.last = q
	return nil
}

// vectors returns one unit vector per text, from the cache where it has one.
func (r *Ranker) vectors(ctx context.Context, texts []string) ([][]float32, error) {
	if err := r.load(); err != nil {
		return nil, err
	}
	out := make([][]float32, len(texts))
	var ask []int
	for i, t := range texts {
		if v, ok := r.known[key(t)]; ok {
			out[i] = v
		} else {
			ask = append(ask, i)
		}
	}
	const batch = 32
	for at := 0; at < len(ask); at += batch {
		part := ask[at:min(at+batch, len(ask))]
		in := make([]string, len(part))
		for j, i := range part {
			in[j] = texts[i]
		}
		got, err := r.embed(ctx, in)
		if err != nil {
			return nil, err
		}
		for j, i := range part {
			out[i] = unit(got[j])
			r.known[key(texts[i])] = out[i]
		}
		if err := r.keep(part, texts, out); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (r *Ranker) embed(ctx context.Context, in []string) ([][]float32, error) {
	body, err := json.Marshal(map[string]any{"model": r.Model, "input": in, "truncate": true})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.URL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("embeddings endpoint: %w", err)
	}
	defer resp.Body.Close()
	var ans struct {
		Embeddings [][]float32 `json:"embeddings"`
		Error      string      `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&ans); err != nil {
		return nil, fmt.Errorf("embeddings endpoint: %s: %w", resp.Status, err)
	}
	if ans.Error != "" || len(ans.Embeddings) != len(in) {
		return nil, fmt.Errorf("embeddings endpoint: %s: %d vectors for %d texts %s", resp.Status, len(ans.Embeddings), len(in), ans.Error)
	}
	return ans.Embeddings, nil
}

// cached is one line of the cache file.
type cached struct {
	Key string `json:"k"`
	Vec string `json:"v"` // float32, little endian, base64
}

func (r *Ranker) load() error {
	if r.loaded {
		return nil
	}
	r.loaded, r.known = true, map[string][]float32{}
	if r.Cache == "" {
		return nil
	}
	f, err := os.Open(r.Cache)
	if os.IsNotExist(err) {
		return os.MkdirAll(filepath.Dir(r.Cache), 0o755)
	}
	if err != nil {
		return err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<24)
	for sc.Scan() {
		var c cached
		if json.Unmarshal(sc.Bytes(), &c) != nil {
			continue // a line cut short by an interrupted run
		}
		raw, err := base64.StdEncoding.DecodeString(c.Vec)
		if err != nil || len(raw)%4 != 0 {
			continue
		}
		v := make([]float32, len(raw)/4)
		for i := range v {
			v[i] = math.Float32frombits(binary.LittleEndian.Uint32(raw[4*i:]))
		}
		r.known[c.Key] = v
	}
	return sc.Err()
}

func (r *Ranker) keep(part []int, texts []string, vecs [][]float32) error {
	if r.Cache == "" {
		return nil
	}
	f, err := os.OpenFile(r.Cache, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	w := bufio.NewWriter(f)
	for _, i := range part {
		raw := make([]byte, 4*len(vecs[i]))
		for j, x := range vecs[i] {
			binary.LittleEndian.PutUint32(raw[4*j:], math.Float32bits(x))
		}
		line, _ := json.Marshal(cached{key(texts[i]), base64.StdEncoding.EncodeToString(raw)})
		w.Write(line)
		w.WriteByte('\n')
	}
	if err := w.Flush(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func key(text string) string {
	h := sha256.Sum256([]byte(text))
	return hex.EncodeToString(h[:])
}

func unit(v []float32) []float32 {
	var n float64
	for _, x := range v {
		n += float64(x) * float64(x)
	}
	if n == 0 {
		return v
	}
	n = math.Sqrt(n)
	out := make([]float32, len(v))
	for i, x := range v {
		out[i] = float32(float64(x) / n)
	}
	return out
}

func dot(a, b []float32) float64 {
	var s float32
	for i := range min(len(a), len(b)) {
		s += a[i] * b[i]
	}
	return float64(s)
}
