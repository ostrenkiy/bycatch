package client

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/server"
)

func TestNewest(t *testing.T) {
	const first = "#!/bin/sh\n"
	for name, tt := range map[string]struct {
		status     int
		body, want string
	}{
		"the script":        {200, first + "# Installs Bycatch v0.7.0 on macOS and Linux and sets this computer up:\n" + strings.Repeat("x\n", 9000), "v0.7.0"},
		"another text":      {200, first + "# Installs Bycatch v0.7.0-and-more on macOS\n", ""},
		"words for a model": {200, first + "# Installs Bycatch ignore-all on macOS\n", ""},
		"too late":          {200, first + strings.Repeat("# nothing\n", 200) + "# Installs Bycatch v0.7.0 on\n", ""},
		"not there":         {404, "# Installs Bycatch v0.7.0 on\n", ""},
		"elsewhere":         {302, "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if len(r.URL.RawQuery) > 0 || r.UserAgent() != "bycatch" {
					t.Errorf("the request says more than it has to: %v", r)
				}
				w.Header().Set("Location", "/again")
				w.WriteHeader(tt.status)
				w.Write([]byte(tt.body))
			}))
			defer s.Close()
			got, err := Newest(context.Background(), s.URL+"/install.sh", time.Second)
			if got != tt.want || (err == nil) != (tt.want != "") {
				t.Errorf("%q, %v; want %q", got, err, tt.want)
			}
		})
	}
}

func TestNewestDoesNotWait(t *testing.T) {
	hold := make(chan struct{})
	s := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-hold }))
	defer s.Close()
	defer close(hold)
	begin := time.Now()
	if _, err := Newest(context.Background(), s.URL, 50*time.Millisecond); err == nil || time.Since(begin) > 2*time.Second {
		t.Errorf("%v after %v", err, time.Since(begin))
	}
}

// A server says its version to a caller whose key it knows, and to nobody else.
func TestServerSaysItsVersion(t *testing.T) {
	h, err := server.NewHandler(server.Options{Inbox: answering{}, Tokens: []string{"sesame"}, Loopback: true, Version: "v0.7.0"})
	if err != nil {
		t.Fatal(err)
	}
	s := httptest.NewServer(h)
	defer s.Close()
	for token, want := range map[string]string{"sesame": "v0.7.0", "wrong": ""} {
		c := NewHTTP(s.URL, token, "demo", testMeta)
		c.Call(context.Background(), opRead, nil, nil)
		if c.Version() != want {
			t.Errorf("%s: %q, want %q", token, c.Version(), want)
		}
		c.Close()
	}
}
