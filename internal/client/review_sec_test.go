package client

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/ostrenkiy/tq/internal/api"
)

// Security review of the merged product. The test in this file fails by design: it
// states what should hold and does not today.

// A reply that is an error is read to at most 1 MiB (maxErrorBody); a reply with status
// 200 is decoded from the connection with no bound at all. The server the client talks
// to, or anything that answers in its place at the configured address, makes the client
// hold whatever it sends until the 60-second timeout: one string of gigabytes, for a
// command run from a hook or by an agent. Here it is 96 MiB for ready, whose result is
// a few KiB; the test asks for a bound below 80 MiB (one per operation, or one for all
// but export).
func TestReviewSecOKReplyIsReadWithoutBound(t *testing.T) {
	const chunk = 1 << 20
	const chunks = 96
	var sent atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		io.WriteString(w, `{"result":{"total":0,"tasks":[],"pad":"`)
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
	var res api.ReadyResult
	err := c.Call(context.Background(), api.OpReady, api.ReadyArgs{}, &res)
	if got := sent.Load(); err == nil || got > 80<<20 {
		t.Errorf("a 200 reply of %d MiB was read whole (%d MiB taken from the connection), call error %v", chunks, got>>20, err)
	}
}
