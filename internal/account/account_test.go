package account

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
)

type movable struct {
	mu sync.Mutex
	t  time.Time
}

func (m *movable) Now() time.Time { m.mu.Lock(); defer m.mu.Unlock(); return m.t }
func (m *movable) add(d time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.t = m.t.Add(d)
}

func open(t *testing.T) (*Accounts, *movable, string) {
	t.Helper()
	dir := t.TempDir()
	c := &movable{t: time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)}
	a, err := Open(t.Context(), dir, c)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	return a, c, dir
}

func join(t *testing.T, a *Accounts, subject, name string) (Account, string) {
	t.Helper()
	if err := a.Invite(t.Context(), "github", name); err != nil {
		t.Fatal(err)
	}
	acc, browser, err := a.SignIn(t.Context(), Identity{"github", subject, name})
	if err != nil {
		t.Fatal(err)
	}
	return acc, browser
}

func wantCode(t *testing.T, err error, code api.Code) {
	t.Helper()
	if err == nil || api.AsError(err).Code != code {
		t.Fatalf("got %v, want an error of class %s", err, code)
	}
}

func TestOnlyInvitedPeopleGetAnAccount(t *testing.T) {
	a, c, _ := open(t)
	ctx := t.Context()
	anna := Identity{"github", "7", "Anna"}
	if _, _, err := a.SignIn(ctx, anna); !errors.Is(err, ErrNotInvited) {
		t.Fatalf("without an invitation: %v", err)
	}
	a.Invite(ctx, "github", "@anna")
	acc, _, err := a.SignIn(ctx, anna)
	if err != nil {
		t.Fatal(err)
	}

	// The invitation is used up: whoever has the name later is somebody else.
	if _, _, err := a.SignIn(ctx, Identity{"github", "8", "anna"}); !errors.Is(err, ErrNotInvited) {
		t.Fatalf("a second person with the name of the first: %v", err)
	}
	// And the first stays who they are under a new name.
	again, _, err := a.SignIn(ctx, Identity{"github", "7", "anna-new"})
	if err != nil || again.ID != acc.ID || again.Name != "anna-new" {
		t.Fatalf("after a change of name: %+v, %v", again, err)
	}

	a.Invite(ctx, "github", "ben")
	c.add(InvitationLasts)
	if _, _, err := a.SignIn(ctx, Identity{"github", "9", "ben"}); !errors.Is(err, ErrNotInvited) {
		t.Fatalf("an invitation that ran out: %v", err)
	}
	a.Invite(ctx, "github", "cleo")
	if err := a.Uninvite(ctx, "github", "Cleo"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.SignIn(ctx, Identity{"github", "10", "cleo"}); !errors.Is(err, ErrNotInvited) {
		t.Fatalf("an invitation taken back: %v", err)
	}
}

func TestAKeyStopsAtOnceAndOnlyItsOwnerTakesItBack(t *testing.T) {
	a, c, _ := open(t)
	ctx := t.Context()
	anna, _ := join(t, a, "1", "anna")
	ben, _ := join(t, a, "2", "ben")
	k, key, err := a.AddKey(ctx, anna.ID, KindComputer, "laptop")
	if err != nil {
		t.Fatal(err)
	}
	_, other, _ := a.AddKey(ctx, anna.ID, KindCloud, "cloud")
	got, err := a.Key(ctx, key)
	if err != nil || got.Account != anna.ID || got.Space != anna.Space || got.Space == "" || got.Space == ben.Space || got.Name != "laptop" || got.Kind != KindComputer {
		t.Fatalf("%+v, %v", got, err)
	}
	wantCode(t, a.RemoveKey(ctx, ben.ID, k.ID), api.CodeNotFound)
	if _, err := a.Key(ctx, key); err != nil {
		t.Fatalf("somebody else took it back: %v", err)
	}
	if ks, _ := a.Keys(ctx, ben.ID); len(ks) != 0 {
		t.Fatalf("ben sees keys of anna: %+v", ks)
	}
	c.add(3 * time.Hour)
	a.Key(ctx, key)
	if ks, _ := a.Keys(ctx, anna.ID); len(ks) != 2 || !ks[0].Used.Equal(c.Now()) || !ks[1].Used.IsZero() {
		t.Fatalf("last used: %+v", ks)
	}
	if err := a.RemoveKey(ctx, anna.ID, k.ID); err != nil {
		t.Fatal(err)
	}
	_, err = a.Key(ctx, key)
	wantCode(t, err, api.CodeUnauthorized)
	if _, err := a.Key(ctx, other); err != nil {
		t.Fatalf("the other key stopped too: %v", err)
	}
}

func TestAKeyIsNoBrowserAndABrowserNoKey(t *testing.T) {
	a, _, _ := open(t)
	acc, browser := join(t, a, "1", "anna")
	_, key, _ := a.AddKey(t.Context(), acc.ID, KindComputer, "laptop")
	_, err := a.Browser(t.Context(), key)
	wantCode(t, err, api.CodeUnauthorized)
	_, err = a.Key(t.Context(), browser)
	wantCode(t, err, api.CodeUnauthorized)
	_, err = a.Browser(t.Context(), "")
	wantCode(t, err, api.CodeUnauthorized)
	_, err = a.Key(t.Context(), "")
	wantCode(t, err, api.CodeUnauthorized)
}

func TestBrowsersEnd(t *testing.T) {
	a, c, _ := open(t)
	ctx := t.Context()
	acc, first := join(t, a, "1", "anna")
	c.add(BrowserLasts - time.Second)
	if _, err := a.Browser(ctx, first); err != nil {
		t.Fatal(err)
	}
	c.add(time.Second)
	_, err := a.Browser(ctx, first)
	wantCode(t, err, api.CodeUnauthorized)

	var all []string
	for range MaxBrowsers + 1 {
		_, b, err := a.SignIn(ctx, Identity{"github", "1", "anna"})
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, b)
	}
	if _, err = a.Browser(ctx, all[0]); err == nil {
		t.Fatal("the oldest browser did not make room")
	}
	a.SignOut(ctx, all[1])
	if _, err = a.Browser(ctx, all[1]); err == nil {
		t.Fatal("signed out and still in")
	}
	if _, err := a.Browser(ctx, all[2]); err != nil {
		t.Fatal(err)
	}
	if err := a.SignOutAll(ctx, acc.ID); err != nil {
		t.Fatal(err)
	}
	for _, b := range all {
		if _, err := a.Browser(ctx, b); err == nil {
			t.Fatal("a browser is left after signing out everywhere")
		}
	}
}

func pair() (verifier, challenge string) {
	verifier = secret()
	s := sha256.Sum256([]byte(verifier))
	return verifier, base64.RawURLEncoding.EncodeToString(s[:])
}

func TestACodeWorksOnceForTheProgramThatAsked(t *testing.T) {
	a, c, _ := open(t)
	ctx := t.Context()
	acc, _ := join(t, a, "1", "anna")
	v, ch := pair()
	code, err := a.AddCode(ctx, acc.ID, "laptop", ch)
	if err != nil {
		t.Fatal(err)
	}
	// Two at once: one gets the key.
	var wg sync.WaitGroup
	got := make([]error, 8)
	for i := range got {
		wg.Go(func() { _, _, got[i] = a.UseCode(ctx, code, v) })
	}
	wg.Wait()
	ok := 0
	for _, err := range got {
		if err == nil {
			ok++
		}
	}
	if ks, _ := a.Keys(ctx, acc.ID); ok != 1 || len(ks) != 1 {
		t.Fatalf("%d of 8 got a key, %d keys", ok, len(ks))
	}

	// Somebody who saw the code and has no verifier uses it up and gets nothing.
	code, _ = a.AddCode(ctx, acc.ID, "laptop", ch)
	wrong, _ := pair()
	_, _, err = a.UseCode(ctx, code, wrong)
	wantCode(t, err, api.CodeUnauthorized)
	_, _, err = a.UseCode(ctx, code, v)
	wantCode(t, err, api.CodeUnauthorized)

	code, _ = a.AddCode(ctx, acc.ID, "laptop", ch)
	c.add(CodeLasts)
	_, _, err = a.UseCode(ctx, code, v)
	wantCode(t, err, api.CodeUnauthorized)

	code, _ = a.AddCode(ctx, acc.ID, "laptop", ch)
	a.SignOutAll(ctx, acc.ID)
	_, _, err = a.UseCode(ctx, code, v)
	wantCode(t, err, api.CodeUnauthorized)

	_, err = a.AddCode(ctx, acc.ID, "laptop", "plain")
	wantCode(t, err, api.CodeUsage)
}

func TestAnAccountHasAMostOfKeys(t *testing.T) {
	a, _, _ := open(t)
	acc, _ := join(t, a, "1", "anna")
	for range MaxKeys {
		if _, _, err := a.AddKey(t.Context(), acc.ID, KindCloud, "k"); err != nil {
			t.Fatal(err)
		}
	}
	_, _, err := a.AddKey(t.Context(), acc.ID, KindCloud, "k")
	wantCode(t, err, api.CodeRefused)
}

func TestDeleteTakesEverythingAndCanGoOn(t *testing.T) {
	a, _, _ := open(t)
	ctx := t.Context()
	anna, browser := join(t, a, "1", "anna")
	ben, benBrowser := join(t, a, "2", "ben")
	_, key, _ := a.AddKey(ctx, anna.ID, KindComputer, "laptop")
	_, benKey, _ := a.AddKey(ctx, ben.ID, KindComputer, "desk")
	v, ch := pair()
	code, _ := a.AddCode(ctx, anna.ID, "late", ch)

	broken := errors.New("the disk is full")
	err := a.Delete(ctx, anna.ID, func(_ context.Context, id string) error {
		if id != anna.Space || id == ben.Space || id == anna.ID {
			t.Errorf("wiped %s", id)
		}
		if _, err := a.Key(ctx, key); err == nil {
			t.Error("a key still works while the notes are deleted")
		}
		return broken
	})
	if !errors.Is(err, broken) {
		t.Fatal(err)
	}
	if acc, err := a.Browser(ctx, browser); err != nil || !acc.Closing {
		t.Fatalf("the person cannot ask again: %+v, %v", acc, err)
	}
	if _, _, err := a.UseCode(ctx, code, v); err == nil {
		t.Fatal("a code made a key for an account that is being deleted")
	}
	_, _, err = a.AddKey(ctx, anna.ID, KindCloud, "new")
	wantCode(t, err, api.CodeConflict)
	if ids, err := a.Unfinished(ctx); err != nil || len(ids) != 1 || ids[0] != anna.ID {
		t.Fatalf("%v, %v", ids, err)
	}

	if err := a.Delete(ctx, anna.ID, func(context.Context, string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Browser(ctx, browser); err == nil {
		t.Fatal("still signed in")
	}
	if _, _, err := a.SignIn(ctx, Identity{"github", "1", "anna"}); !errors.Is(err, ErrNotInvited) {
		t.Fatalf("something of the account is left: %v", err)
	}
	if _, err := a.Key(ctx, benKey); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Browser(ctx, benBrowser); err != nil {
		t.Fatal(err)
	}
}

func TestTheMachineHasAnAccountThatNobodySignsInTo(t *testing.T) {
	a, _, _ := open(t)
	first, err := a.MachineKey(t.Context(), "watcher")
	if err != nil {
		t.Fatal(err)
	}
	k, err := a.Key(t.Context(), first)
	if err != nil {
		t.Fatal(err)
	}
	second, err := a.MachineKey(t.Context(), "watcher")
	if err != nil {
		t.Fatal(err)
	}
	again, err := a.Key(t.Context(), second)
	if err != nil || again.Account != k.Account || again.Space != k.Space {
		t.Errorf("%+v and %+v, %v", k, again, err)
	}
	if _, err := a.Key(t.Context(), first); err == nil {
		t.Error("the key before still works")
	}
	if _, _, err := a.SignIn(t.Context(), Identity{Service: "github", Subject: "watcher", Name: "watcher"}); !errors.Is(err, ErrNotInvited) {
		t.Errorf("somebody of that name: %v", err)
	}
}

func TestNoSecretIsStored(t *testing.T) {
	a, _, dir := open(t)
	ctx := t.Context()
	acc, browser := join(t, a, "1", "anna")
	_, key, _ := a.AddKey(ctx, acc.ID, KindComputer, "laptop-of-anna")
	_, ch := pair()
	code, _ := a.AddCode(ctx, acc.ID, "x", ch)
	_, tokens := letIn(t, a, acc.ID)
	a.Close()
	files, _ := filepath.Glob(filepath.Join(dir, "*"))
	var all []byte
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, b...)
	}
	if !strings.Contains(string(all), "laptop-of-anna") {
		t.Fatal("the test does not read the database")
	}
	for what, s := range map[string]string{"key": key, "browser": browser, "code": code, "access token": tokens.Access, "refresh token": tokens.Refresh} {
		if strings.Contains(string(all), strings.TrimPrefix(s, KeyPrefix)) {
			t.Errorf("the database holds the %s itself", what)
		}
	}
}

func TestCleanName(t *testing.T) {
	for in, want := range map[string]string{
		"  Anna’s\tMacBook\n":     "Anna’s MacBook",
		"a\u202eb\u200bc\x1b[31m": "abc[31m",
		"\n \u200b":               "",
		"\xff\xfeok":              "ok",
		strings.Repeat("é", 70):   strings.Repeat("é", MaxName),
	} {
		if got := CleanName(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}

// A sign-in or a key taken back that was confirmed has to outlast a power failure.
func TestAConfirmedWriteIsOnTheDisk(t *testing.T) {
	a, _, _ := open(t)
	var level int
	if err := a.db.Peek(t.Context(), `PRAGMA synchronous`).Scan(&level); err != nil || level != 2 {
		t.Errorf("synchronous is %d, want 2 (FULL): %v", level, err)
	}
	if file.Copies < 1 {
		t.Error("no copy is made before the format changes")
	}
}
