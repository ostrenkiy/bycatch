package client

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
)

// From the security review of the merged product.

// A reply that is an error is read to at most 1 MiB (maxErrorBody), and a reply with
// status 200 to at most maxReplyBody. The server the client talks to, or anything that
// answers in its place at the configured address, could otherwise make the client hold
// whatever it sends until the 60-second timeout: one string of gigabytes, for a command
// run from a hook or by an agent. Here it is 96 MiB.
func TestReviewSecOKReplyIsReadWithoutBound(t *testing.T) {
	const chunk = 1 << 20
	const chunks = 96
	var sent atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		io.WriteString(w, `{"result":{"total":0,"items":[],"pad":"`)
		block := strings.Repeat("a", chunk)
		for range chunks {
			if _, err := io.WriteString(w, block); err != nil {
				return
			}
			sent.Add(chunk)
		}
		io.WriteString(w, `"}}`)
	}))
	defer srv.Close()

	c := NewHTTP(srv.URL, "", "demo", testMeta)
	defer c.Close()
	var res listed
	err := c.Call(context.Background(), opRead, nil, &res)
	e := api.AsError(err)
	if got := sent.Load(); err == nil || got > 80<<20 {
		t.Fatalf("a 200 reply of %d MiB was read whole (%d MiB taken from the connection), call error %v", chunks, got>>20, err)
	}
	if e.Code != api.CodeInternal || !strings.Contains(e.Message, "its reply to inbox_list is larger than 64 MiB") || len(e.Hints) == 0 {
		t.Errorf("the error for a reply that is too large: %+v", e)
	}
}
