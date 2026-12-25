package cli

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
)

// proofFile keeps, on this computer, which homes a test note was read back from. No project can
// have the name. Losing it costs a repeated test and nothing else.
const proofFile = ".homes.json"

func proofPath(dataDir string) string { return filepath.Join(dataDir, proofFile) }

// proofKey says what was tested. A home that is named otherwise is another one.
type proofKey struct {
	Home    string `json:"home"`
	Spot    string `json:"spot,omitempty"`
	Project string `json:"project,omitempty"` // for a home inside a project
	Agent   string `json:"agent,omitempty"`   // for a tool that this agent reaches
}

// proof says that a test note was read back from a home.
type proof struct {
	Key  proofKey  `json:"key"`
	Site string    `json:"site"`           // what was reached, by its own name
	At   string    `json:"at"`             // where the note was
	Left string    `json:"left,omitempty"` // what is left of it, in words
	When time.Time `json:"when"`
}

// asked is a test that an agent was told to make.
type asked struct {
	Key  proofKey  `json:"key"`
	Code string    `json:"code"`
	At   time.Time `json:"at"`
}

type proofs struct {
	Proofs []proof `json:"proofs"`
	Asked  []asked `json:"asked,omitempty"`
}

// askedFor is how long the code of a test counts.
const askedFor = 24 * time.Hour

func readProofs(path string) (p proofs) {
	if data, err := os.ReadFile(path); err == nil {
		if json.Unmarshal(data, &p) != nil {
			return proofs{}
		}
	}
	return p
}

func (p *proofs) find(key proofKey) *proof {
	for i := range p.Proofs {
		if p.Proofs[i].Key == key {
			return &p.Proofs[i]
		}
	}
	return nil
}

// byAnother finds the newest proof of the same home by another agent.
func (p *proofs) byAnother(key proofKey) (found *proof) {
	for i := range p.Proofs {
		q := &p.Proofs[i]
		same := q.Key
		same.Agent = key.Agent
		if key.Agent != "" && q.Key.Agent != key.Agent && same == key && (found == nil || q.When.After(found.When)) {
			found = q
		}
	}
	return found
}

func (p *proofs) drop(key proofKey) {
	p.Proofs = slices.DeleteFunc(p.Proofs, func(q proof) bool { return q.Key == key })
}

func (p *proofs) add(q proof) {
	p.drop(q.Key)
	p.Proofs = append(p.Proofs, q)
	p.Asked = slices.DeleteFunc(p.Asked, func(a asked) bool { return a.Key == q.Key })
}

func (p *proofs) ask(a asked) {
	p.Asked = slices.DeleteFunc(p.Asked, func(b asked) bool { return b.Key == a.Key || a.At.Sub(b.At) > askedFor })
	p.Asked = append(p.Asked, a)
}

// asked finds the test whose code a title has.
func (p *proofs) asked(title string, now time.Time) *asked {
	words := strings.FieldsFunc(title, func(r rune) bool { return !strings.ContainsRune(codeLetters, r) })
	for i, a := range p.Asked {
		if slices.Contains(words, a.Code) && now.Sub(a.At) <= askedFor {
			return &p.Asked[i]
		}
	}
	return nil
}

func (p *proofs) write(path string) error {
	if path == "" {
		return nil // no place of one's own on this machine: the result is told and not kept
	}
	failed := func(err error) error {
		return api.Errorf(api.CodeUnavailable, "the result of the test cannot be kept in %s: %v", flat(path), err)
	}
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return failed(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return failed(err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), proofFile+"-*")
	if err != nil {
		return failed(err)
	}
	_, err = tmp.Write(append(data, '\n'))
	if err = errors.Join(err, tmp.Close()); err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		os.Remove(tmp.Name())
		return failed(err)
	}
	return nil
}

// codeLetters are capitals and digits that nobody takes for one another.
const codeLetters = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

// proofCode is what tells one test note from every other.
func proofCode() string {
	b := make([]byte, 6)
	rand.Read(b)
	for i := range b {
		b[i] = codeLetters[int(b[i])%len(codeLetters)]
	}
	return string(b)
}
