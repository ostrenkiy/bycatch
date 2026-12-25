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
// run from a hook or by an agent. Here it is 96 MiB for ready, whose result is a few
// KiB. Export is the one operation whose result has no size of its own.
func TestReviewSecOKReplyIsReadWithoutBound(t *testing.T) {
	const chunk = 1 << 20
	const chunks = 96
	// Each request has its own count. The handler of a reply the client gave up on can finish
	// a write, and count it, after the next request has begun.
	var sentReady, sentExport atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sent := &sentReady
		if strings.HasSuffix(r.URL.Path, "/"+api.OpExport) {
			sent = &sentExport
		}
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
	e := api.AsError(err)
	if got := sentReady.Load(); err == nil || got > 80<<20 {
		t.Fatalf("a 200 reply of %d MiB was read whole (%d MiB taken from the connection), call error %v", chunks, got>>20, err)
	}
	if e.Code != api.CodeInternal || !strings.Contains(e.Message, "its reply to ready is larger than 64 MiB") || len(e.Hints) == 0 {
		t.Errorf("the error for a reply that is too large: %+v", e)
	}

	// The same reply to export is read to its end: a backlog is as large as it is.
	var dump map[string]any
	if err := c.Call(context.Background(), api.OpExport, api.ExportArgs{}, &dump); err != nil {
		t.Fatalf("export with a reply of %d MiB: %v", chunks, err)
	}
	if got := sentExport.Load(); got != chunks*chunk {
		t.Errorf("export read %d MiB of %d", got>>20, chunks)
	}
}
