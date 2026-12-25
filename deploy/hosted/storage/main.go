// Command storage prepares the place for the copies of the hosted service (docs/hosted-service.md) at
// Backblaze B2. Whoever runs the service runs it once, on their own computer:
//
//	go run ./deploy/hosted/storage
//
// It asks for the master key of the account, uses it and forgets it. It makes a private bucket that deletes
// old copies by itself, one key that can only add, for the machine, and one that can only read, for a
// restore. It makes the key that opens the copies. Then it tries whether the storage keeps to all that.
// Secrets go into files that only this user can read, and never onto the screen.
package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const days = 30 // a copy is hidden after so many days, and deleted after as many again

func main() {
	home, _ := os.UserHomeDir()
	bucket := flag.String("bucket", "", "the name of the bucket, which nobody else at Backblaze may have (default: bycatch-copies- and a random part)")
	out := flag.String("out", filepath.Join(home, ".config", "bycatch-service"), "the folder for the files it makes")
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	s := setup{api: "https://api.backblazeb2.com", bucket: *bucket, out: *out, say: os.Stdout, wait: time.Second}
	id, key, err := ask(os.Stdin, os.Stdout)
	if err == nil {
		err = s.run(ctx, id, key)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "\nstorage:", err)
		os.Exit(1)
	}
}

// ask reads the two parts of the master key. The secret one is not shown while it is typed or pasted.
func ask(in *os.File, out io.Writer) (id, key string, err error) {
	fmt.Fprint(out, "In the web pages of Backblaze: Application Keys, Generate New Master Application Key.\n\nkeyID: ")
	lines := bufio.NewReader(in)
	read := func() (string, error) {
		line, err := lines.ReadString('\n')
		if line = strings.TrimSpace(line); line != "" {
			return line, nil
		}
		if err == nil || errors.Is(err, io.EOF) {
			err = errors.New("nothing was entered")
		}
		return "", err
	}
	if id, err = read(); err != nil {
		return "", "", err
	}
	fmt.Fprint(out, "applicationKey (it stays hidden): ")
	show, err := hide(in)
	if err != nil {
		return "", "", fmt.Errorf("the key would be seen on the screen, so it was not asked for: %w", err)
	}
	key, err = read()
	show()
	fmt.Fprintln(out)
	return id, key, err
}

type setup struct {
	api    string
	bucket string
	out    string
	say    io.Writer
	wait   time.Duration // between two tries with a new key
}

var bucketName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{4,61}[a-z0-9]$`)

// The files it makes.
const (
	fileCopies = "bycatch-copies.key" // opens the copies; nothing else does
	fileAdd    = "copy-login"         // goes to the machine
	fileRead   = "storage-read"       // stays here
	fileConf   = "service.conf-part"  // no secret
)

func (s setup) run(ctx context.Context, id, key string) error {
	if s.bucket == "" {
		s.bucket = "bycatch-copies-" + random(4)
	}
	if !bucketName.MatchString(s.bucket) {
		return fmt.Errorf("a bucket cannot be called %q: 6 to 63 small letters, digits and dashes", s.bucket)
	}
	if err := os.MkdirAll(s.out, 0o700); err != nil {
		return err
	}
	// The key that opens the copies must never be replaced by a second run.
	for _, name := range []string{fileCopies, fileAdd, fileRead, fileConf} {
		if _, err := os.Lstat(filepath.Join(s.out, name)); err == nil {
			return fmt.Errorf("%s is there already, so nothing was done. Move the folder away if you want to begin anew, and keep %s: it opens the copies made so far", filepath.Join(s.out, name), fileCopies)
		}
	}

	a, err := s.authorize(ctx, id, key)
	if err != nil {
		return err
	}
	secret, public, err := newKey()
	if err != nil {
		return err
	}
	if err := s.write(fileCopies, "# Opens the copies of the hosted Bycatch. If this is lost, nobody can open them.\n# public key: "+public+"\n"+secret+"\n"); err != nil {
		return err
	}

	b, err := s.createBucket(ctx, a)
	if err != nil {
		return err
	}
	fmt.Fprintf(s.say, "made the private bucket %s, which deletes copies by itself\n", s.bucket)
	add, err := s.createKey(ctx, a, b, "bycatch-add", "writeFiles")
	if err != nil {
		return err
	}
	if err := s.write(fileAdd, add.ID+":"+add.Key+"\n"); err != nil {
		return err
	}
	read, err := s.createKey(ctx, a, b, "bycatch-read", "listBuckets", "listFiles", "readFiles")
	if err != nil {
		return err
	}
	if err := s.write(fileRead, read.ID+":"+read.Key+"\n"); err != nil {
		return err
	}
	place := strings.TrimRight(a.API.Storage.S3, "/") + "/" + s.bucket
	conf := fmt.Sprintf("copy_to=%s\ncopy_region=%s\ncopy_for=%s\n", place, region(a.API.Storage.S3), public)
	if err := s.write(fileConf, conf); err != nil {
		return err
	}
	fmt.Fprintln(s.say, "made a key that can add, and one that can read")

	if err := s.try(ctx, place, region(a.API.Storage.S3), add, read); err != nil {
		return fmt.Errorf("the storage does not behave as it has to, so do not use it yet: %w", err)
	}
	fmt.Fprintf(s.say, `tried: the machine's key can add, and cannot read, list or take away a copy

In %s:
  %s  put it into your password manager now, and never on the machine
  %s          goes to the machine, as /etc/bycatch/%s
  %s        stays here, for a restore
  %s   these lines go into service.conf; there is no secret in them

Last: make a new master key in the web pages of Backblaze. That ends the one you pasted here.
`, s.out, fileCopies, fileAdd, fileAdd, fileRead, fileConf)
	return nil
}

func (s setup) write(name, text string) error {
	f, err := os.OpenFile(filepath.Join(s.out, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if err := onlyMe(f.Name()); err != nil { // before there is something to read in it
		return errors.Join(fmt.Errorf("%s could be read by others, so nothing was written into it: %w", f.Name(), err), f.Close(), os.Remove(f.Name()))
	}
	_, err = f.WriteString(text)
	return errors.Join(err, f.Sync(), f.Close())
}

func random(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// region is the part of https://s3.us-west-001.backblazeb2.com that signatures name.
func region(s3 string) string {
	u, err := url.Parse(s3)
	if err != nil {
		return ""
	}
	parts := strings.Split(u.Hostname(), ".")
	if len(parts) < 3 || parts[0] != "s3" {
		return ""
	}
	return parts[1]
}

// ---------------------------------------------------------------------------------------
// The interface of B2
// ---------------------------------------------------------------------------------------

type account struct {
	ID    string `json:"accountId"`
	Token string `json:"authorizationToken"`
	API   struct {
		Storage struct {
			URL string `json:"apiUrl"`
			S3  string `json:"s3ApiUrl"`
		} `json:"storageApi"`
	} `json:"apiInfo"`
}

type appKey struct {
	ID           string   `json:"applicationKeyId"`
	Key          string   `json:"applicationKey"`
	Capabilities []string `json:"capabilities"`
	Buckets      []string `json:"bucketIds"`
}

func (s setup) authorize(ctx context.Context, id, key string) (account, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.api+"/b2api/v4/b2_authorize_account", nil)
	if err != nil {
		return account{}, err
	}
	req.SetBasicAuth(id, key)
	var a account
	if err := call(req, &a); err != nil {
		return a, fmt.Errorf("Backblaze does not take this key: %w", err)
	}
	if a.API.Storage.URL == "" || region(a.API.Storage.S3) == "" {
		return a, errors.New("the answer of Backblaze names no storage")
	}
	return a, nil
}

func (s setup) createBucket(ctx context.Context, a account) (id string, err error) {
	var b struct {
		ID   string `json:"bucketId"`
		Type string `json:"bucketType"`
	}
	err = s.post(ctx, a, "b2_create_bucket", map[string]any{
		"accountId": a.ID, "bucketName": s.bucket, "bucketType": "allPrivate",
		"lifecycleRules": []any{map[string]any{"fileNamePrefix": "", "daysFromUploadingToHiding": days, "daysFromHidingToDeleting": days}},
	}, &b)
	if err == nil && (b.ID == "" || b.Type != "allPrivate") {
		err = errors.New("the answer names no private bucket")
	}
	if err != nil {
		return "", fmt.Errorf("the bucket %s was not made: %w", s.bucket, err)
	}
	return b.ID, nil
}

func (s setup) createKey(ctx context.Context, a account, bucket, name string, can ...string) (appKey, error) {
	var k appKey
	err := s.post(ctx, a, "b2_create_key", map[string]any{"accountId": a.ID, "keyName": name, "capabilities": can, "bucketIds": []string{bucket}}, &k)
	switch {
	case err != nil:
	case k.ID == "" || k.Key == "":
		err = errors.New("the answer holds no key")
	case strings.Join(k.Capabilities, " ") != strings.Join(can, " ") && len(k.Capabilities) != len(can):
		err = fmt.Errorf("it can %s, and was to %s", strings.Join(k.Capabilities, ", "), strings.Join(can, ", "))
	case len(k.Buckets) != 1 || k.Buckets[0] != bucket:
		err = errors.New("it is not limited to the new bucket")
	}
	if err != nil {
		return k, fmt.Errorf("the key %s was not made: %w", name, err)
	}
	return k, nil
}

func (s setup) post(ctx context.Context, a account, op string, args, answer any) error {
	body, err := json.Marshal(args)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.API.Storage.URL+"/b2api/v4/"+op, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", a.Token)
	return call(req, answer)
}

var client = &http.Client{
	Timeout: time.Minute,
	// A key must not follow to another address.
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// call sends a request and reads the answer. What it says about a failure holds no secret.
func call(req *http.Request, answer any) error {
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		var e struct{ Code, Message string }
		json.Unmarshal(data, &e)
		return fmt.Errorf("%s %s %s", resp.Status, e.Code, e.Message)
	}
	return json.Unmarshal(data, answer)
}
