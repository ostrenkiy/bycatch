// Package limit counts requests, so that one caller cannot keep a server busy for everybody. Both servers
// use it: the one with keys (package server) and the one with accounts (package account/web).
//
// It is no wall against a flood from many addresses. That has to end before the program, at the
// provider of the machine.
package limit

import (
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/ostrenkiy/bycatch/internal/clock"
)

// Rule is how often something may happen within a time.
type Rule struct {
	Name string
	Max  int
	Per  time.Duration
}

// The rules that both servers have.
var (
	// WrongKey counts for each address. Keys have 256 random bits and cannot be guessed; this keeps
	// somebody who tries from keeping the server busy.
	WrongKey = Rule{"wrong key", 30, 10 * time.Minute}
	// Requests counts what programs ask for: of all programs of an account together, or of an address.
	Requests = Rule{"request", 6000, 10 * time.Minute}
)

// maxCounted bounds the memory of the limiter, whatever number of addresses calls.
const maxCounted = 20_000

// Limiter counts who did what how often. It keeps everything in memory, so a restart forgets it.
type Limiter struct {
	clock clock.Clock
	mu    sync.Mutex
	seen  map[string]*count
	swept time.Time
}

type count struct {
	n     int
	until time.Time
}

// New returns a Limiter; a nil clock is the system's.
func New(c clock.Clock) *Limiter {
	if c == nil {
		c = clock.System()
	}
	return &Limiter{clock: c, seen: map[string]*count{}}
}

// Full reports whether who has used up a rule, without counting.
func (l *Limiter) Full(r Rule, who string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	c := l.seen[r.Name+" "+who]
	return c != nil && c.n >= r.Max && l.clock.Now().Before(c.until)
}

// Hit counts one more and reports whether it is still within the rule.
func (l *Limiter) Hit(r Rule, who string) bool {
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
	key := r.Name + " " + who
	c := l.seen[key]
	if c == nil || !now.Before(c.until) {
		if c == nil && len(l.seen) >= maxCounted {
			for k := range l.seen { // any one: a map begins somewhere else each time
				delete(l.seen, k)
				break
			}
		}
		c = &count{until: now.Add(r.Per)}
		l.seen[key] = c
	}
	if c.n >= r.Max {
		return false
	}
	c.n++
	return true
}

// Caller is the address a request comes from. Behind a reverse proxy on this machine it is the
// last one in X-Forwarded-For, which that proxy wrote; what stands before it is the caller's own
// text. From anywhere else the header counts for nothing.
func Caller(r *http.Request) netip.Addr {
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

// Network is the part of an address that one customer of a provider has: the limits count it, so
// that nobody gets around them with the many addresses of one IPv6 connection.
func Network(ip netip.Addr) string { return prefix(ip, 32, 64) }

// Rough is what the log says about where a request came from: enough to see a pattern, too little
// to point at one connection.
func Rough(ip netip.Addr) string { return prefix(ip, 24, 48) }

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
