package account

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/store"
)

// An app such as Claude or ChatGPT is let in as OAuth has it. It stands among the keys of the
// account, so that the person sees it there and can take it back, but what it carries changes: an
// access token that ends soon, and a refresh token that fetches the next pair and works once.

const (
	// AccessLasts is how long an access token opens the inbox.
	AccessLasts = time.Hour
	// AppLasts is how long an app stays connected that does not come back.
	AppLasts = 60 * 24 * time.Hour

	// refreshAgain is how long a used refresh token still works: an answer can get lost on its
	// way. After that, one that comes again was copied by somebody.
	refreshAgain = 2 * time.Minute

	maxAccess = 20 // of one app; the oldest make room

	// maxRefresh ends an app that asks all the time. The used ones are never thrown out early:
	// whoever copied one could otherwise hide it by asking often. One each hour makes 1,440.
	maxRefresh = 3000

	accessToken  = "access"
	refreshToken = "refresh"
)

// App says which app a code is for, and the address it is sent to.
type App struct{ Client, Redirect string }

// Tokens are what an app carries. This is the only time they can be read.
type Tokens struct {
	Access, Refresh string
	Lasts           time.Duration // the access token
}

// AddAppCode records a person's yes to an app, as AddCode does for a computer.
func (a *Accounts) AddAppCode(ctx context.Context, account, name, challenge string, app App) (string, error) {
	if app.Client == "" || app.Redirect == "" {
		return "", api.Errorf(api.CodeInternal, "a code for an app has to say for which")
	}
	return a.addCode(ctx, account, name, challenge, app)
}

// UseAppCode turns a code into the first tokens of an app.
func (a *Accounts) UseAppCode(ctx context.Context, code, verifier string, app App) (Key, Tokens, error) {
	if app.Client == "" { // else it would be the code of a computer
		return Key{}, Tokens{}, api.Errorf(api.CodeUnauthorized, "the request does not say which app this is")
	}
	var k Key
	var t Tokens
	err := a.useCode(ctx, code, verifier, app, func(tx store.Tx, account, name string) (err error) {
		if k, _, err = a.addKey(ctx, tx, account, KindApp, name, app.Client); err != nil {
			return err
		}
		t, err = a.addTokens(ctx, tx, k.ID)
		return err
	})
	if err != nil {
		return Key{}, Tokens{}, err
	}
	return k, t, nil
}

func (a *Accounts) addTokens(ctx context.Context, tx store.Tx, key string) (Tokens, error) {
	t := Tokens{Access: secret(), Refresh: secret(), Lasts: AccessLasts}
	now := a.now()
	for _, n := range []struct {
		kind, token string
		lasts       time.Duration
	}{{accessToken, t.Access, AccessLasts}, {refreshToken, t.Refresh, AppLasts}} {
		if _, err := tx.ExecContext(ctx, `INSERT INTO tokens (sum, key, kind, expires_at) VALUES (?, ?, ?, ?)`,
			sum(n.token), key, n.kind, now+int64(n.lasts/time.Second)); err != nil {
			return Tokens{}, err
		}
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM tokens WHERE sum IN
		(SELECT sum FROM tokens WHERE key = ? AND kind = ? ORDER BY rowid DESC LIMIT -1 OFFSET ?)`, key, accessToken, maxAccess)
	return t, err
}

// ErrCopied is the answer to a refresh token that was used before. Either the app or somebody else
// has a copy, and nobody can tell which, so the app is disconnected.
var ErrCopied = api.Errorf(api.CodeUnauthorized, "this token was used before, so the app is disconnected").Hint("connect the app again")

// RefreshApp trades a refresh token for new tokens. The app is part of the question. With ErrCopied
// the key says which one was disconnected.
func (a *Accounts) RefreshApp(ctx context.Context, refresh, client string) (Key, Tokens, error) {
	k, err := a.key(ctx, api.Errorf(api.CodeUnauthorized, "this app is not connected, or not any more").Hint("connect the app again"),
		`k.kind = ? AND k.client = ? AND k.id = (SELECT key FROM tokens WHERE sum = ? AND kind = ? AND expires_at > ?)`,
		KindApp, client, sum(refresh), refreshToken, a.now())
	if err != nil {
		return Key{}, Tokens{}, err
	}
	var t Tokens
	copied := false
	err = a.db.Write(ctx, func(tx store.Tx) error {
		now := a.now()
		if err := sweep(ctx, tx, now); err != nil {
			return err
		}
		var used sql.NullInt64
		var have int
		err := tx.QueryRowContext(ctx, `SELECT used_at, (SELECT count(*) FROM tokens WHERE key = ? AND kind = ?) FROM tokens WHERE sum = ?`,
			k.ID, refreshToken, sum(refresh)).Scan(&used, &have)
		if errors.Is(err, sql.ErrNoRows) { // taken back a moment ago
			return api.Errorf(api.CodeUnauthorized, "this app is not connected any more").Hint("connect the app again")
		} else if err != nil {
			return err
		}
		if used.Valid && now-used.Int64 > int64(refreshAgain/time.Second) || have >= maxRefresh {
			copied = true
			_, err := tx.ExecContext(ctx, `DELETE FROM keys WHERE id = ?`, k.ID)
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE tokens SET used_at = coalesce(used_at, ?) WHERE sum = ?`, now, sum(refresh)); err != nil {
			return err
		}
		t, err = a.addTokens(ctx, tx, k.ID)
		return err
	})
	switch {
	case err != nil:
		return Key{}, Tokens{}, err
	case copied:
		return k, Tokens{}, ErrCopied
	}
	return k, t, nil
}

// AppKey returns the key that an access token stands for. A key of a computer or of a cloud session
// is none, and a token is no key: each opens its own door.
func (a *Accounts) AppKey(ctx context.Context, access string) (Key, error) {
	return a.key(ctx, api.Errorf(api.CodeUnauthorized, "this token does not open anything here, or not any more"),
		`k.kind = ? AND k.id = (SELECT key FROM tokens WHERE sum = ? AND kind = ? AND expires_at > ?)`,
		KindApp, sum(access), accessToken, a.now())
}
