package account

import (
	"errors"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
)

var claude = App{"https://claude.ai/oauth/x", "https://claude.ai/back"}

func letIn(t *testing.T, a *Accounts, account string) (Key, Tokens) {
	t.Helper()
	verifier, challenge := pair()
	code, err := a.AddAppCode(t.Context(), account, "Claude", challenge, claude)
	if err != nil {
		t.Fatal(err)
	}
	k, tokens, err := a.UseAppCode(t.Context(), code, verifier, claude)
	if err != nil {
		t.Fatal(err)
	}
	return k, tokens
}

func TestAnAppRenewsItsTokensAndEndsWithoutThem(t *testing.T) {
	a, c, _ := open(t)
	ctx := t.Context()
	acc, _ := join(t, a, "1", "anna")
	k, first := letIn(t, a, acc.ID)
	if k.Kind != KindApp || k.Space != acc.Space || first.Access == first.Refresh {
		t.Fatalf("%+v", k)
	}
	if got, err := a.AppKey(ctx, first.Access); err != nil || got.ID != k.ID {
		t.Fatal(got, err)
	}
	c.add(AccessLasts)
	_, err := a.AppKey(ctx, first.Access)
	wantCode(t, err, api.CodeUnauthorized)
	_, _, err = a.RefreshApp(ctx, first.Refresh, "https://chatgpt.com/oauth/client.json")
	wantCode(t, err, api.CodeUnauthorized)
	_, second, err := a.RefreshApp(ctx, first.Refresh, claude.Client)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.AppKey(ctx, second.Access); err != nil {
		t.Fatal(err)
	}
	// The answer got lost, and the app asks once more.
	if _, _, err := a.RefreshApp(ctx, first.Refresh, claude.Client); err != nil {
		t.Fatalf("again at once: %v", err)
	}
	c.add(AppLasts)
	_, _, err = a.RefreshApp(ctx, second.Refresh, claude.Client)
	wantCode(t, err, api.CodeUnauthorized)
	join(t, a, "2", "ben") // anything that sweeps
	if keys, err := a.Keys(ctx, acc.ID); err != nil || len(keys) != 0 {
		t.Errorf("an app that never came back is still listed: %+v, %v", keys, err)
	}
}

func TestACopiedTokenEndsTheApp(t *testing.T) {
	a, c, _ := open(t)
	ctx := t.Context()
	acc, _ := join(t, a, "1", "anna")
	k, first := letIn(t, a, acc.ID)
	other, others := letIn(t, a, acc.ID)
	_, second, err := a.RefreshApp(ctx, first.Refresh, claude.Client)
	if err != nil {
		t.Fatal(err)
	}
	c.add(refreshAgain + time.Second)
	got, _, err := a.RefreshApp(ctx, first.Refresh, claude.Client)
	if !errors.Is(err, ErrCopied) || got.ID != k.ID {
		t.Fatal(got, err)
	}
	_, err = a.AppKey(ctx, second.Access)
	wantCode(t, err, api.CodeUnauthorized)
	_, _, err = a.RefreshApp(ctx, second.Refresh, claude.Client)
	wantCode(t, err, api.CodeUnauthorized)
	if got, err := a.AppKey(ctx, others.Access); err != nil || got.ID != other.ID {
		t.Errorf("another app went with it: %v", err)
	}
}

// Each secret opens its own door: a code of an app gives no key of a computer, a token is no key, and
// a key is no token.
func TestAnAppIsNoComputer(t *testing.T) {
	a, _, _ := open(t)
	ctx := t.Context()
	acc, _ := join(t, a, "1", "anna")
	verifier, challenge := pair()
	appCode := func() string {
		code, err := a.AddAppCode(ctx, acc.ID, "Claude", challenge, claude)
		if err != nil {
			t.Fatal(err)
		}
		return code
	}
	_, _, err := a.UseCode(ctx, appCode(), verifier)
	wantCode(t, err, api.CodeUnauthorized)
	for _, app := range []App{{}, {Client: claude.Client}, {claude.Client, "https://claude.ai/other"}, {"https://chatgpt.com/oauth/x", claude.Redirect}} {
		_, _, err := a.UseAppCode(ctx, appCode(), verifier, app)
		wantCode(t, err, api.CodeUnauthorized)
	}
	code := appCode()
	if _, _, err := a.UseAppCode(ctx, code, verifier+"x", claude); err == nil {
		t.Error("a wrong verifier")
	}
	if _, _, err := a.UseAppCode(ctx, code, verifier, claude); err == nil {
		t.Error("the code outlived a wrong verifier")
	}
	code, err = a.AddCode(ctx, acc.ID, "laptop", challenge)
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = a.UseAppCode(ctx, code, verifier, App{})
	wantCode(t, err, api.CodeUnauthorized)

	_, key, err := a.AddKey(ctx, acc.ID, KindCloud, "cloud")
	if err != nil {
		t.Fatal(err)
	}
	k, tokens := letIn(t, a, acc.ID)
	for _, s := range []string{key, tokens.Refresh, ""} {
		_, err = a.AppKey(ctx, s)
		wantCode(t, err, api.CodeUnauthorized)
	}
	for _, s := range []string{tokens.Access, tokens.Refresh, ""} {
		_, err = a.Key(ctx, s)
		wantCode(t, err, api.CodeUnauthorized)
	}
	if err := a.RemoveKey(ctx, acc.ID, k.ID); err != nil {
		t.Fatal(err)
	}
	_, err = a.AppKey(ctx, tokens.Access)
	wantCode(t, err, api.CodeUnauthorized)
	_, _, err = a.RefreshApp(ctx, tokens.Refresh, claude.Client)
	wantCode(t, err, api.CodeUnauthorized)
}
