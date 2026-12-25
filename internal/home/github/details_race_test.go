package github

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"regexp"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/home"
)

// turns is GitHub with one issue, for sessions that all write to it at once. It lets one of them go
// on at a time, chosen by a seed, so that every order of reads and writes can come up and one that
// fails comes up again.
type turns struct {
	ask    chan turn
	bodies []string // the versions of the description, oldest first
	log    []string
}

type turn struct {
	who  int
	call home.Call
	ran  chan home.Ran
}

// session is the runner of one of them.
type session struct {
	*turns
	who int
}

func (session) Has(string) bool { return true }

func (s session) Run(_ context.Context, c home.Call) (home.Ran, error) {
	t := turn{s.who, c, make(chan home.Ran)}
	s.ask <- t
	return <-t.ran, nil
}

var asksForRepository = regexp.MustCompile(`^repo view `)

func (g *turns) answer(t turn) home.Ran {
	type object = map[string]any
	joined := strings.Join(t.call.Args, " ")
	var out any = object{}
	switch {
	case strings.Contains(joined, "--method PATCH"):
		var in map[string]string
		if err := json.Unmarshal([]byte(t.call.Stdin), &in); err != nil {
			return home.Ran{Exit: 1, Stderr: err.Error()}
		}
		g.log = append(g.log, fmt.Sprintf("%d writes %q", t.who, in["body"]))
		g.bodies = append(g.bodies, in["body"])
	case strings.Contains(joined, "issue(number: $number)"):
		g.log = append(g.log, fmt.Sprintf("%d reads", t.who))
		edits := []object{}
		for i := len(g.bodies) - 1; i >= 0 && len(g.bodies) > 1 && len(edits) < 30; i-- {
			edits = append(edits, object{"diff": g.bodies[i]})
		}
		out = object{"data": object{"repository": object{"nameWithOwner": "example/repo", "issue": object{
			"url": "https://github.com/example/repo/issues/12", "title": "Log in again", "body": g.bodies[len(g.bodies)-1],
			"viewerCanUpdate": true, "userContentEdits": object{"nodes": edits},
		}}}}
	default:
		return home.Ran{Stdout: "https://github.com/example/repo\n"}
	}
	data, _ := json.Marshal(out)
	return home.Ran{Stdout: string(data)}
}

// The requirement of issue 40 in every order that comes up: "two sessions must not overwrite each
// other's line."
func TestDetailsArriveInAnyOrderOfWrites(t *testing.T) {
	const sessions = 6
	for seed := range uint64(3000) {
		g := &turns{ask: make(chan turn), bodies: []string{"Old.\n"}}
		rnd := rand.New(rand.NewPCG(seed, 1))
		done := make(chan error)
		for i := range sessions {
			go func() {
				h := &Home{Dir: ".", Run: session{g, i}}
				_, err := h.AddDetail(context.Background(), "12", detail(fmt.Sprintf("Number %d.", i)))
				done <- err
			}()
		}
		var waiting []turn
		for busy := sessions; busy > 0; {
			for len(waiting) < busy { // each of the others is about to ask for something or to end
				select {
				case t := <-g.ask:
					waiting = append(waiting, t)
				case err := <-done:
					busy--
					if err != nil {
						t.Errorf("seed %d: %v", seed, err)
					}
				}
			}
			if busy == 0 {
				break
			}
			// In an order of their own, for the same choice the next time.
			at := 0
			for pick := rnd.IntN(sessions); ; pick = (pick + 1) % sessions {
				if at = indexOf(waiting, pick); at >= 0 {
					break
				}
			}
			next := waiting[at]
			waiting = append(waiting[:at], waiting[at+1:]...)
			next.ran <- g.answer(next)
		}
		got := g.bodies[len(g.bodies)-1]
		for i := range sessions {
			if n := strings.Count(got, fmt.Sprintf("Number %d.", i)); n != 1 {
				t.Fatalf("seed %d: detail %d stands there %d times\n%s", seed, i, n, strings.Join(g.log, "\n"))
			}
		}
	}
}

func indexOf(waiting []turn, who int) int {
	for i, t := range waiting {
		if t.who == who {
			return i
		}
	}
	return -1
}
