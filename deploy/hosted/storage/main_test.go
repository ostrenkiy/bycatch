package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// b2 is a made-up Backblaze: the calls the program makes, and a storage that checks each signature and what
// the key may do.
type b2 struct {
	t      *testing.T
	srv    *httptest.Server
	mu     sync.Mutex
	keys   map[string]appKey
	bucket map[string]any
	files  []file // every version, oldest first
	calls  []string

	slow      int    // so many requests with a new key are refused
	generous  string // a capability that every key gets as well
	forgetful bool   // keeps no versions
	refuse    string // a call that fails
	instead   string // a capability that a key gets in place of its first
}

type file struct {
	name, text, version string
	hides               bool
}

const masterID, masterKey = "master", "the-master-key"

func newB2(t *testing.T) *b2 {
	b := &b2{t: t, keys: map[string]appKey{}}
	mux := http.NewServeMux()
	mux.HandleFunc("/b2api/v4/{op}", b.api)
	mux.HandleFunc("/", b.s3)
	b.srv = httptest.NewServer(mux)
	t.Cleanup(b.srv.Close)
	return b
}

func (b *b2) api(w http.ResponseWriter, r *http.Request) {
	b.mu.Lock()
	defer b.mu.Unlock()
	op := r.PathValue("op")
	b.calls = append(b.calls, op)
	fail := func(status int, code string) {
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(map[string]any{"status": status, "code": code, "message": "made up"})
	}
	if op == b.refuse {
		fail(400, "refused")
		return
	}
	var args map[string]any
	if op != "b2_authorize_account" {
		if r.Header.Get("Authorization") != "the-token" {
			fail(401, "bad_auth_token")
			return
		}
		json.NewDecoder(r.Body).Decode(&args)
	}
	switch op {
	case "b2_authorize_account":
		if id, key, _ := r.BasicAuth(); id != masterID || key != masterKey {
			fail(401, "unauthorized")
			return
		}
		fmt.Fprintf(w, `{"accountId":"acc","authorizationToken":"the-token","apiInfo":{"storageApi":{"apiUrl":%q,"s3ApiUrl":"https://s3.eu-central-003.backblazeb2.com"}}}`, b.srv.URL)
	case "b2_create_bucket":
		b.bucket = args
		json.NewEncoder(w).Encode(map[string]any{"bucketId": "b1", "bucketType": args["bucketType"]})
	case "b2_create_key":
		k := appKey{ID: fmt.Sprintf("id%d", len(b.keys)), Key: fmt.Sprintf("secret/%d+x", len(b.keys)), Buckets: []string{"b1"}}
		for _, c := range args["capabilities"].([]any) {
			k.Capabilities = append(k.Capabilities, c.(string))
		}
		if slices.Reverse(k.Capabilities); b.instead != "" { // in no order that anybody promised
			k.Capabilities[0] = b.instead
		}
		b.keys[k.ID] = k
		json.NewEncoder(w).Encode(k)
	default:
		fail(400, "bad_request")
	}
}

func (b *b2) s3(w http.ResponseWriter, r *http.Request) {
	b.mu.Lock()
	defer b.mu.Unlock()
	body, _ := io.ReadAll(r.Body)
	auth := r.Header.Get("Authorization")
	_, rest, _ := strings.Cut(auth, "Credential=")
	id, _, _ := strings.Cut(rest, "/")
	k := b.keys[id]
	at, _ := time.Parse("20060102T150405Z", r.Header.Get("X-Amz-Date"))
	again, _ := http.NewRequest(r.Method, "https://"+r.Host+r.URL.String(), nil)
	sign(again, k, "eu-central-003", body, at)
	if k.ID == "" || again.Header.Get("Authorization") != auth || b.slow > 0 {
		b.slow--
		w.WriteHeader(http.StatusForbidden)
		return
	}
	name := strings.TrimPrefix(r.URL.Path, "/"+b.bucket["bucketName"].(string))
	q := r.URL.Query()
	need := map[string]string{"GET": "readFiles", "PUT": "writeFiles", "DELETE": "writeFiles"}[r.Method]
	switch {
	case q.Has("versioning"):
		need = "writeBuckets"
	case name == "" || name == "/":
		need = "listFiles"
	case r.Method == "DELETE" && q.Has("versionId"):
		need = "deleteFiles"
	}
	if !slices.Contains(k.Capabilities, need) && need != b.generous {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	switch {
	case need == "listFiles":
		for _, f := range b.files {
			fmt.Fprintf(w, "<Key>%s</Key>", strings.TrimPrefix(f.name, "/"))
		}
	case r.Method == "PUT":
		if b.forgetful {
			b.files = nil
		}
		f := file{name: name, text: string(body), version: fmt.Sprintf("v %d", len(b.files))}
		b.files = append(b.files, f)
		w.Header().Set("X-Amz-Version-Id", f.version)
	case r.Method == "DELETE" && !q.Has("versionId"):
		b.files = append(b.files, file{name: name, hides: true, version: fmt.Sprintf("v %d", len(b.files))})
		w.WriteHeader(http.StatusNoContent)
	case r.Method == "GET":
		for _, f := range slices.Backward(b.files) {
			if f.name == name && (f.version == q.Get("versionId") || !q.Has("versionId")) && !f.hides {
				io.WriteString(w, f.text)
				return
			}
		}
		w.WriteHeader(http.StatusNotFound)
	}
}

// through leads the address of the storage to the made-up one.
type through struct{ to string }

func (t through) RoundTrip(r *http.Request) (*http.Response, error) {
	if strings.HasSuffix(r.URL.Host, ".backblazeb2.com") {
		r = r.Clone(r.Context())
		r.Host, r.URL.Scheme, r.URL.Host = r.URL.Host, "http", strings.TrimPrefix(t.to, "http://")
	}
	return http.DefaultTransport.RoundTrip(r)
}

func (b *b2) run(out string) (said string, err error) {
	old := client.Transport
	client.Transport = through{b.srv.URL}
	defer func() { client.Transport = old }()
	var say bytes.Buffer
	err = setup{api: b.srv.URL, bucket: "copies-for-a-test", out: out, say: &say}.run(context.Background(), masterID, masterKey)
	return say.String(), err
}

func read(t *testing.T, dir, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestItMakesABucketAndTwoLimitedKeys(t *testing.T) {
	b := newB2(t)
	b.slow = 2
	out := filepath.Join(t.TempDir(), "new", "folder")
	said, err := b.run(out)
	if err != nil {
		t.Fatalf("%v\n%s", err, said)
	}
	if b.bucket["bucketType"] != "allPrivate" || fmt.Sprint(b.bucket["lifecycleRules"]) != "[map[daysFromHidingToDeleting:30 daysFromUploadingToHiding:30 fileNamePrefix:]]" {
		t.Errorf("the bucket: %v", b.bucket)
	}
	if can := strings.Join(b.keys["id0"].Capabilities, " "); can != "writeFiles" {
		t.Errorf("the key for the machine can %s", can)
	}
	if can := strings.Join(b.keys["id1"].Capabilities, " "); can != "readFiles listFiles listBuckets" {
		t.Errorf("the key for reading can %s", can)
	}
	secret := read(t, out, fileCopies)
	add, get, conf := read(t, out, fileAdd), read(t, out, fileRead), read(t, out, fileConf)
	if add != "id0:secret/0+x\n" || get != "id1:secret/1+x\n" {
		t.Errorf("the logins: %q %q", add, get)
	}
	if !strings.HasPrefix(conf, "copy_to=https://s3.eu-central-003.backblazeb2.com/copies-for-a-test\ncopy_region=eu-central-003\ncopy_for=age1") {
		t.Errorf("the settings: %q", conf)
	}
	public := strings.TrimSpace(conf[strings.Index(conf, "age1"):])
	if !strings.Contains(secret, "# public key: "+public+"\nAGE-SECRET-KEY-1") {
		t.Errorf("the key for the copies does not name %s", public)
	}
	// Nothing that opens something is said or goes into the settings.
	for _, hidden := range []string{masterKey, "secret/", "AGE-SECRET", "the-token"} {
		if strings.Contains(said+conf, hidden) {
			t.Errorf("%q is shown:\n%s%s", hidden, said, conf)
		}
	}
	for _, name := range []string{fileCopies, fileAdd, fileRead, fileConf} {
		if info, err := os.Stat(filepath.Join(out, name)); err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
			t.Errorf("%s: %v %v", name, info, err)
		}
	}

	// A second run must not take the place of the key that opens the copies.
	calls := len(b.calls)
	if _, err := b.run(out); err == nil || !strings.Contains(err.Error(), "nothing was done") {
		t.Errorf("a second run: %v", err)
	}
	if len(b.calls) != calls || read(t, out, fileCopies) != secret {
		t.Error("a second run changed something")
	}
}

func TestAStorageThatIsNotAsItHasToBeIsNotUsed(t *testing.T) {
	for _, c := range []struct {
		name, says string
		set        func(*b2)
	}{
		{"every key can read", "not kept from this: read a copy", func(b *b2) { b.generous = "readFiles" }},
		{"every key can list", "not kept from this: list the copies", func(b *b2) { b.generous = "listFiles" }},
		{"every key can delete", "not kept from this: delete a copy for good", func(b *b2) { b.generous = "deleteFiles" }},
		{"every key can change the bucket", "not kept from this: switch the versions off", func(b *b2) { b.generous = "writeBuckets" }},
		{"no versions", "the first version of a copy was changed", func(b *b2) { b.forgetful = true }},
		{"no key works", "cannot add a copy", func(b *b2) { b.slow = 1000 }},
		{"another capability than asked for", "it can deleteFiles, and was to writeFiles", func(b *b2) { b.instead = "deleteFiles" }},
		{"no bucket", "the bucket copies-for-a-test was not made", func(b *b2) { b.refuse = "b2_create_bucket" }},
		{"no key", "the key bycatch-add was not made", func(b *b2) { b.refuse = "b2_create_key" }},
	} {
		t.Run(c.name, func(t *testing.T) {
			b := newB2(t)
			c.set(b)
			said, err := b.run(t.TempDir())
			if err == nil || !strings.Contains(err.Error(), c.says) {
				t.Errorf("%v, want %q", err, c.says)
			}
			if strings.Contains(said, "tried: ") || err != nil && strings.Contains(err.Error(), "secret/") {
				t.Errorf("it says %s%v", said, err)
			}
		})
	}
}

func TestAWrongMasterKeyMakesNothing(t *testing.T) {
	b := newB2(t)
	out := t.TempDir()
	err := setup{api: b.srv.URL, bucket: "copies-for-a-test", out: out, say: io.Discard}.run(context.Background(), masterID, "wrong-one")
	if err == nil || !strings.Contains(err.Error(), "does not take this key") || strings.Contains(err.Error(), "wrong-one") {
		t.Error(err)
	}
	if left, _ := os.ReadDir(out); len(left) != 0 {
		t.Errorf("left: %v", left)
	}
}

// The example of BIP 173 for a text of the longest kind, and one of its simplest.
func TestBech32(t *testing.T) {
	if got := bech32("a", nil); got != "a12uel5l" {
		t.Error(got)
	}
	var data []byte // 0 to 31 in groups of five bits
	acc, bits := uint(0), 0
	for v := range uint(32) {
		acc, bits = acc<<5|v, bits+5
		for bits >= 8 {
			bits -= 8
			data = append(data, byte(acc>>bits))
		}
	}
	if got := bech32("abcdef", data); got != "abcdef1qpzry9x8gf2tvdw0s3jn54khce6mua7lmqqqxw" {
		t.Error(got)
	}
}
