package limit

import (
	"fmt"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/clock"
)

func TestTheLimiterStaysSmall(t *testing.T) {
	l := New(clock.Fixed(time.Unix(1e9, 0)))
	for i := range maxCounted + 500 {
		l.Hit(WrongKey, fmt.Sprint(i))
	}
	if len(l.seen) > maxCounted {
		t.Error(len(l.seen))
	}
}

func TestCaller(t *testing.T) {
	for _, c := range []struct{ remote, forwarded, want string }{
		{"192.0.2.7:1", "", "192.0.2.7"},
		{"192.0.2.7:1", "198.51.100.1", "192.0.2.7"}, // not from our proxy
		{"127.0.0.1:1", "10.9.9.9, 198.51.100.1", "198.51.100.1"},
		{"[::1]:1", "::ffff:198.51.100.1", "198.51.100.1"},
		{"127.0.0.1:1", "nonsense", "127.0.0.1"},
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = c.remote
		if c.forwarded != "" {
			r.Header.Set("X-Forwarded-For", c.forwarded)
		}
		if got := Caller(r).String(); got != c.want {
			t.Errorf("%+v: %s", c, got)
		}
	}
}
