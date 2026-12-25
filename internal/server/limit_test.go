package server

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/limit"
)

// setClock is a clock that a test moves.
type setClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *setClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *setClock) add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

// limited is a server as the guide sets it up, behind a proxy on the same machine that says who calls.
type limited struct {
	h     http.Handler
	core  *fakeCore
	clock *setClock
	log   []string
}

func newLimited(t *testing.T) *limited {
	t.Helper()
	l := &limited{core: &fakeCore{}, clock: &setClock{t: time.Unix(1e9, 0)}}
	h, err := NewHandler(Options{Inbox: l.core, Tokens: []string{testToken}, Loopback: true, Clock: l.clock,
		Updates: &Updates{Key: strings.Repeat("u", 40), Version: "v1.0.0", DataDir: t.TempDir()},
		Logf:    func(f string, a ...any) { l.log = append(l.log, fmt.Sprintf(f, a...)) }})
	if err != nil {
		t.Fatal(err)
	}
	l.h = h
	return l
}

// ask sends one request through the proxy and returns the answer. from may be empty: a proxy that does not say.
func (l *limited) ask(from, method, path, key string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "http://127.0.0.1:7878"+path, strings.NewReader(`{"meta":{"actor":"ana","kind":"person","session":"s"},"args":{}}`))
	r.RemoteAddr = "127.0.0.1:50000"
	r.Header.Set("Content-Type", "application/json")
	if from != "" {
		r.Header.Set("X-Forwarded-For", from)
	}
	if key != "" {
		r.Header.Set("Authorization", "Bearer "+key)
	}
	w := httptest.NewRecorder()
	l.h.ServeHTTP(w, r)
	return w
}

const op = "/v1/shop/" + opRead

func TestAnAddressThatTriesKeysIsRefused(t *testing.T) {
	l := newLimited(t)
	const bad, other = "203.0.113.7", "198.51.100.1"
	paths := []string{op, "/update"} // one count for both kinds of key
	for i := range limit.WrongKey.Max {
		if w := l.ask(bad, "POST", paths[i%2], fmt.Sprint("wrong-", i)); w.Code != http.StatusUnauthorized {
			t.Fatalf("try %d: %d", i, w.Code)
		}
	}
	for _, path := range paths {
		for _, key := range []string{"wrong", ""} {
			w := l.ask(bad, "POST", path, key)
			if w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") == "" || !strings.Contains(w.Body.String(), string(api.CodeUnavailable)) {
				t.Errorf("%s with %q after too many: %d %v %s", path, key, w.Code, w.Header(), w.Body)
			}
		}
	}
	// Somebody who shares the address and has the key works on, and so does everybody else.
	if w := l.ask(bad, "POST", op, testToken); w.Code != http.StatusOK {
		t.Errorf("a true key from that address: %d %s", w.Code, w.Body)
	}
	if w := l.ask(other, "POST", op, "wrong"); w.Code != http.StatusUnauthorized {
		t.Errorf("another address: %d", w.Code)
	}
	// What the caller writes into the header himself changes nothing.
	if w := l.ask("192.0.2.99, "+bad, "POST", op, "wrong"); w.Code != http.StatusTooManyRequests {
		t.Errorf("with a made-up address in front: %d", w.Code)
	}
	l.clock.add(limit.WrongKey.Per)
	if w := l.ask(bad, "POST", op, "wrong"); w.Code != http.StatusUnauthorized {
		t.Errorf("ten minutes later: %d", w.Code)
	}
}

func TestAnAddressThatFloodsIsRefused(t *testing.T) {
	l := newLimited(t)
	const flood = "2001:db8:1:2:%x::1" // one connection has all of these
	paths := []string{op, "/healthz", "/nothing"}
	for i := range limit.Requests.Max {
		if w := l.ask(fmt.Sprintf(flood, i%50), "POST", paths[i%3], testToken); w.Code == http.StatusTooManyRequests {
			t.Fatalf("request %d is refused already", i)
		}
	}
	before := l.core.count()
	for i := range 100 {
		if w := l.ask(fmt.Sprintf(flood, i), "POST", paths[i%3], testToken); w.Code != http.StatusTooManyRequests {
			t.Fatalf("request %d after the limit: %d", i, w.Code)
		}
	}
	if l.core.count() != before {
		t.Error("a refused request reached the inbox")
	}
	if w := l.ask("2001:db8:1:3::1", "POST", op, testToken); w.Code != http.StatusOK {
		t.Errorf("another connection: %d", w.Code)
	}
	// The log says it once, and not who it was.
	if len(l.log) != 1 || !strings.Contains(l.log[0], "2001:db8:1::/48") {
		t.Errorf("the log: %q", l.log)
	}
	l.clock.add(limit.Requests.Per)
	if w := l.ask(fmt.Sprintf(flood, 1), "POST", op, testToken); w.Code != http.StatusOK {
		t.Errorf("ten minutes later: %d", w.Code)
	}
}

// A server that nobody but this machine reaches, and one behind a proxy that does not say who calls, see one
// address for everybody. A limit there would let one caller lock out all.
func TestWithoutAnAddressNobodyIsLockedOut(t *testing.T) {
	l := newLimited(t)
	for range limit.WrongKey.Max + 5 {
		if w := l.ask("", "POST", op, "wrong"); w.Code != http.StatusUnauthorized {
			t.Fatal(w.Code)
		}
	}
	for range limit.Requests.Max + 5 {
		if w := l.ask("", "POST", op, testToken); w.Code != http.StatusOK {
			t.Fatal(w.Code)
		}
	}
}
