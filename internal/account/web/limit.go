package web

import (
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/ostrenkiy/bycatch/internal/clock"
)

// rule is how often something may happen within a time.
type rule struct {
	name string
	max  int
	per  time.Duration
}

// The limits. The first four count for each address, the others for each account. Keys and codes
// have 256 random bits and cannot be guessed; these keep a program that runs wild, or a person
// who tries, from keeping the server busy.
var (
	limitSignIn    = rule{"signin", 30, 10 * time.Minute}
	limitCallback  = rule{"callback", 30, 10 * time.Minute}
	limitWrongKey  = rule{"wrong key", 30, 10 * time.Minute}
	limitWrongCode = rule{"wrong code", 30, 10 * time.Minute}
	limitNewKey    = rule{"new key", 30, time.Hour}
	limitRequests  = rule{"request", 6000, 10 * time.Minute} // of all programs of a space together
	limitExport    = rule{"export", 10, time.Hour}
)

// maxCounted bounds the memory of the limiter, whatever number of addresses calls.
const maxCounted = 20_000

type limiter struct {
	clock clock.Clock
	mu    sync.Mutex
	seen  map[string]*count
	swept time.Time
}

type count struct {
	n     int
	until time.Time
}

func newLimiter(c clock.Clock) *limiter { return &limiter{clock: c, seen: map[string]*count{}} }

// full reports whether who has used up a rule, without counting.
func (l *limiter) full(r rule, who string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	c := l.seen[r.name+" "+who]
	return c != nil && c.n >= r.max && l.clock.Now().Before(c.until)
}

// hit counts one more and reports whether it is still within the rule.
func (l *limiter) hit(r rule, who string) bool {
	now := l.clock.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	if now.Sub(l.swept) > time.Minute {
		for k, c := range l.seen {
			if !now.Before(c.until) {
				delete(l.seen, k)
			}
		}
		l.swept = now
	}
	key := r.name + " " + who
	c := l.seen[key]
	if c == nil || !now.Before(c.until) {
		if c == nil && len(l.seen) >= maxCounted {
			for k := range l.seen { // any one: a map begins somewhere else each time
				delete(l.seen, k)
				break
			}
		}
		c = &count{until: now.Add(r.per)}
		l.seen[key] = c
	}
	if c.n >= r.max {
		return false
	}
	c.n++
	return true
}

// caller is the address a request comes from. Behind a reverse proxy on this machine it is the
// last one in X-Forwarded-For, which that proxy wrote; what stands before it is the caller's own
// text. From anywhere else the header counts for nothing.
func caller(r *http.Request) netip.Addr {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip, _ := netip.ParseAddr(host)
	if ip.IsLoopback() {
		if f := r.Header.Values("X-Forwarded-For"); len(f) > 0 {
			last := f[len(f)-1]
			if fwd, err := netip.ParseAddr(strings.TrimSpace(last[strings.LastIndex(last, ",")+1:])); err == nil {
				ip = fwd
			}
		}
	}
	return ip.Unmap().WithZone("")
}

// network is the part of an address that one customer of a provider has: the limits count it, so
// that nobody gets around them with the many addresses of one IPv6 connection.
func network(ip netip.Addr) string { return prefix(ip, 32, 64) }

// rough is what the log says about where a request came from: enough to see a pattern, too little
// to point at one connection.
func rough(ip netip.Addr) string { return prefix(ip, 24, 48) }

func prefix(ip netip.Addr, v4, v6 int) string {
	if !ip.IsValid() {
		return "unknown"
	}
	bits := v6
	if ip.Is4() {
		bits = v4
	}
	p, err := ip.Prefix(bits)
	if err != nil {
		return "unknown"
	}
	return p.String()
}
