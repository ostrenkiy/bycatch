package server

import (
	"context"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Security review of the merged product. The test in this file fails by design: it
// states what should hold and does not today.

// With --allow-query, any holder of a token runs read-only SQL on the server's stores.
// The table-valued pragma functions are not refused, and pragma_database_list returns
// the path of the store file: the server's data directory, which by default is under
// the home directory of the user who runs it, user name included. The server keeps
// paths out of what it answers (storeDirs logs them instead); query hands them out.
func TestReviewSecQueryRevealsTheServersPaths(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "stores")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ready := make(chan string, 1)
	done := make(chan error, 1)
	go func() {
		done <- Run(ctx, Config{Addr: "127.0.0.1:0", DataDir: dir, Tokens: []string{testToken}, AllowQuery: true,
			Ready: func(url string) { ready <- url }})
	}()
	var url string
	select {
	case url = <-ready:
	case err := <-done:
		t.Fatalf("Run returned early: %v", err)
	case <-time.After(10 * time.Second):
		t.Fatal("the server did not become ready")
	}
	post := func(op, args string) string {
		t.Helper()
		req, err := http.NewRequest(http.MethodPost, url+"/v1/demo/"+op, strings.NewReader(envelope(testMeta, args)))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+testToken)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return string(body)
	}
	post("prime", `{}`)
	body := post("query", `{"sql":"SELECT file FROM pragma_database_list"}`)
	if strings.Contains(body, dir) {
		t.Errorf("query answers a token holder with the path of the server's data directory:\n%s", body)
	}
}
