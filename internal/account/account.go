// Package account keeps who may use a server that holds the inboxes of several people: the
// accounts, how each person signs in, and the keys of their computers.
//
// It is a database file of its own, beside the inboxes and apart from them. It reaches no
// network. Package web puts the pages and the sign-in on top.
//
// Two things are told apart everywhere. A person signs in in a browser (Browser), and a program
// carries a key (Key). A key never becomes a signed-in browser, so what only a person may do,
// such as making another key or deleting everything, cannot be done by an agent that has one.
package account

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/clock"
	"github.com/ostrenkiy/bycatch/internal/store"
)

//go:embed schema.sql
var schema string

var file = store.File{Schema: schema, Noun: "list of accounts", Fresh: "to start without any account",
	Copies: 3, Durable: true}

// FileName is the name of the database in the data directory. The name could be a project's too,
// so the folders of the projects do not belong beside it but in a folder for each account.
const FileName = "accounts.db"

const (
	// InvitationLasts bounds an invitation. It names somebody by a name that can be given up
	// and taken by somebody else; once used, the account holds on to the number behind it.
	InvitationLasts = 30 * 24 * time.Hour
	// BrowserLasts is how long a browser stays signed in, whether it is used or not.
	BrowserLasts = 7 * 24 * time.Hour
	// CodeLasts is how long a computer has to fetch its key after the person's yes.
	CodeLasts = 2 * time.Minute

	// MaxKeys, MaxBrowsers and maxCodes bound what one account can make the server keep.
	MaxKeys     = 50
	MaxBrowsers = 20
	maxCodes    = 10

	// MaxName is the longest name of a key, in characters.
	MaxName = 60

	usedEvery = 10 * time.Minute // how exact "last used" is; it saves a write for each request
)

// Kinds of keys: what carries it. No kind is the person, but a server may give the word of an app,
// where people press a button themselves, another weight than that of an agent on a computer.
const (
	KindComputer = "computer"
	KindCloud    = "cloud"
	KindApp      = "app" // app.go
)

// Accounts is the open database. It is safe for concurrent use.
type Accounts struct {
	db    *store.Store
	clock clock.Clock
}

// Identity is a person as a sign-in service knows them.
type Identity struct {
	Service string // "github"
	Subject string // what never changes, such as the number of the user
	Name    string // what people read, such as the user name
}

// Account is one person.
type Account struct {
	ID      string
	Space   string // where their inboxes are; the name of a folder
	Name    string // of the identity they signed in with
	Service string
	Created time.Time
	Closing bool // being deleted: no key works any more
}

// Key is one key without the key itself, which nobody can read again.
type Key struct {
	ID      string
	Account string
	Space   string // what it opens
	Kind    string
	Name    string
	Created time.Time
	Used    time.Time // zero: never
}

// Open opens the database in the data directory and makes it when it is missing. A nil clock
// is the system's.
func Open(ctx context.Context, dataDir string, c clock.Clock) (*Accounts, error) {
	if c == nil {
		c = clock.System()
	}
	db, err := store.OpenFile(ctx, filepath.Join(dataDir, FileName), file)
	if err != nil {
		return nil, err
	}
	return &Accounts{db: db, clock: c}, nil
}

func (a *Accounts) Close() error { return a.db.Close() }

func (a *Accounts) now() int64 { return a.clock.Now().Unix() }

// secret returns 256 random bits as text. Nothing that can be guessed needs a slow fingerprint.
func secret() string {
	var b [32]byte
	rand.Read(b[:]) // never fails: the program ends instead
	return base64.RawURLEncoding.EncodeToString(b[:])
}

func newID() string {
	var b [16]byte
	rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func sum(secret string) []byte {
	s := sha256.Sum256([]byte(secret))
	return s[:]
}

var errNotSignedIn = api.Errorf(api.CodeUnauthorized, "nobody is signed in here").Hint("sign in again")

// Invite lets somebody make an account within InvitationLasts. Asking again starts the time anew.
func (a *Accounts) Invite(ctx context.Context, service, name string) error {
	name = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(name), "@"))
	if service == "" || name == "" || strings.ContainsFunc(name, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
		return api.Errorf(api.CodeUsage, "an invitation needs the user name of one person")
	}
	now := a.now()
	return a.db.Write(ctx, func(tx store.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO invitations (service, name, created_at, expires_at) VALUES (?, ?, ?, ?)
			ON CONFLICT DO UPDATE SET created_at = excluded.created_at, expires_at = excluded.expires_at`,
			service, name, now, now+int64(InvitationLasts/time.Second))
		return err
	})
}

// Uninvite takes back an invitation that was not used. An account that exists stays.
func (a *Accounts) Uninvite(ctx context.Context, service, name string) error {
	name = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(name), "@"))
	return a.db.Write(ctx, func(tx store.Tx) error {
		return one(tx.ExecContext(ctx, `DELETE FROM invitations WHERE service = ? AND name = ?`, service, name))("invitation")
	})
}

// one turns "no row changed" into not found.
func one(res sql.Result, err error) func(what string) error {
	return func(what string) error {
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n > 0 {
			return err
		}
		return api.Errorf(api.CodeNotFound, "there is no such %s", what)
	}
}

// ErrNotInvited is the answer to somebody who proved who they are and has no account here.
var ErrNotInvited = api.Errorf(api.CodeRefused, "nobody has invited this person")

// SignIn lets in the person a sign-in service has vouched for, and returns their account and
// the secret for their browser. The first time it uses up their invitation. Nothing is kept
// about somebody who has none.
func (a *Accounts) SignIn(ctx context.Context, who Identity) (acc Account, browser string, err error) {
	if who.Service == "" || who.Subject == "" || who.Name == "" {
		return acc, "", api.Errorf(api.CodeInternal, "the sign-in service did not say who this is")
	}
	now := a.now()
	browser = secret()
	err = a.db.Write(ctx, func(tx store.Tx) error {
		if err := sweep(ctx, tx, now); err != nil {
			return err
		}
		var id string
		err := tx.QueryRowContext(ctx, `SELECT account FROM identities WHERE service = ? AND subject = ?`, who.Service, who.Subject).Scan(&id)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			res, err := tx.ExecContext(ctx, `DELETE FROM invitations WHERE service = ? AND name = ?`, who.Service, strings.ToLower(who.Name))
			if err != nil {
				return err
			}
			if n, err := res.RowsAffected(); err != nil {
				return err
			} else if n == 0 {
				return ErrNotInvited
			}
			if id, err = newAccount(ctx, tx, who, now); err != nil {
				return err
			}
		case err != nil:
			return err
		default:
			if _, err := tx.ExecContext(ctx, `UPDATE identities SET name = ? WHERE service = ? AND subject = ?`, who.Name, who.Service, who.Subject); err != nil {
				return err
			}
		}
		// The oldest browser makes room.
		if _, err := tx.ExecContext(ctx, `DELETE FROM browsers WHERE sum IN
			(SELECT sum FROM browsers WHERE account = ? ORDER BY created_at DESC, rowid DESC LIMIT -1 OFFSET ?)`, id, MaxBrowsers-1); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO browsers (sum, account, created_at, expires_at) VALUES (?, ?, ?, ?)`,
			sum(browser), id, now, now+int64(BrowserLasts/time.Second)); err != nil {
			return err
		}
		acc, err = readAccount(ctx, tx, id)
		return err
	})
	if err != nil {
		return Account{}, "", err
	}
	return acc, browser, nil
}

func newAccount(ctx context.Context, tx store.Tx, who Identity, now int64) (id string, err error) {
	id = newID()
	space := newID()
	if _, err := tx.ExecContext(ctx, `INSERT INTO spaces (id, created_at) VALUES (?, ?)`, space, now); err != nil {
		return "", err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO accounts (id, space, created_at) VALUES (?, ?, ?)`, id, space, now); err != nil {
		return "", err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO identities (service, subject, account, name) VALUES (?, ?, ?, ?)`,
		who.Service, who.Subject, id, who.Name)
	return id, err
}

// serviceMachine marks an account that no person has: no sign-in service has this name, so nobody
// can sign in to it.
const serviceMachine = "machine"

// MachineKey returns a new key for a part of the machine itself, such as its watcher, in an account
// of its own, which it makes the first time. The key before stops.
func (a *Accounts) MachineKey(ctx context.Context, name string) (string, error) {
	var key string
	err := a.db.Write(ctx, func(tx store.Tx) error {
		var id string
		err := tx.QueryRowContext(ctx, `SELECT account FROM identities WHERE service = ? AND subject = ?`, serviceMachine, name).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			id, err = newAccount(ctx, tx, Identity{Service: serviceMachine, Subject: name, Name: name}, a.now())
		}
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM keys WHERE account = ?`, id); err != nil {
			return err
		}
		_, key, err = a.addKey(ctx, tx, id, KindComputer, name, "")
		return err
	})
	if err != nil {
		return "", err
	}
	return key, nil
}

// sweep removes what has run out.
func sweep(ctx context.Context, tx store.Tx, now int64) error {
	for _, table := range []string{"invitations", "browsers", "codes", "tokens"} {
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+table+` WHERE expires_at <= ?`, now); err != nil {
			return err
		}
	}
	// An app that did not come back for so long has to ask the person again.
	_, err := tx.ExecContext(ctx, `DELETE FROM keys WHERE kind = ? AND NOT EXISTS (SELECT 1 FROM tokens t WHERE t.key = keys.id)`, KindApp)
	return err
}

func readAccount(ctx context.Context, q store.Queryer, id string) (Account, error) {
	var acc Account
	var created int64
	var closing sql.NullInt64
	err := q.QueryRowContext(ctx, `SELECT a.id, a.space, a.created_at, a.closing_at, i.service, i.name
		FROM accounts a JOIN identities i ON i.account = a.id WHERE a.id = ? ORDER BY i.rowid LIMIT 1`, id).
		Scan(&acc.ID, &acc.Space, &created, &closing, &acc.Service, &acc.Name)
	acc.Created, acc.Closing = time.Unix(created, 0).UTC(), closing.Valid
	return acc, err
}

// Browser returns the account that is signed in in a browser.
func (a *Accounts) Browser(ctx context.Context, browser string) (Account, error) {
	var acc Account
	err := a.db.Read(ctx, func(q store.Queryer) error {
		var id string
		err := q.QueryRowContext(ctx, `SELECT account FROM browsers WHERE sum = ? AND expires_at > ?`, sum(browser), a.now()).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return errNotSignedIn
		} else if err != nil {
			return err
		}
		acc, err = readAccount(ctx, q, id)
		return err
	})
	return acc, err
}

// Account returns an account by its id.
func (a *Accounts) Account(ctx context.Context, id string) (Account, error) {
	var acc Account
	err := a.db.Read(ctx, func(q store.Queryer) (err error) { acc, err = readAccount(ctx, q, id); return err })
	if errors.Is(err, sql.ErrNoRows) {
		return Account{}, api.Errorf(api.CodeUnauthorized, "this account is deleted")
	}
	return acc, err
}

// SignOut ends one browser. One that is not signed in is fine.
func (a *Accounts) SignOut(ctx context.Context, browser string) error {
	return a.exec(ctx, `DELETE FROM browsers WHERE sum = ?`, sum(browser))
}

// SignOutAll ends every browser of an account, for a computer that is lost with a browser that
// was signed in. A yes that no computer has used yet goes with them.
func (a *Accounts) SignOutAll(ctx context.Context, account string) error {
	return a.db.Write(ctx, func(tx store.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM codes WHERE account = ?`, account); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM browsers WHERE account = ?`, account)
		return err
	})
}

func (a *Accounts) exec(ctx context.Context, query string, args ...any) error {
	return a.db.Write(ctx, func(tx store.Tx) error {
		_, err := tx.ExecContext(ctx, query, args...)
		return err
	})
}

// CleanName makes the name of a key out of what a computer or a person said: one line, nothing
// that hides or turns around what is read, at most MaxName characters. It can be empty.
func CleanName(s string) string {
	s = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return ' '
		}
		if !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, strings.ToValidUTF8(s, ""))), " ")
	if r := []rune(s); len(r) > MaxName {
		s = strings.TrimSpace(string(r[:MaxName]))
	}
	return s
}

// KeyPrefix begins every key, so that a person, and a program that looks for leaked keys, sees
// what it is.
const KeyPrefix = brand.Name + "_"

// AddKey makes a key and returns it. This is the only time it can be read.
func (a *Accounts) AddKey(ctx context.Context, account, kind, name string) (Key, string, error) {
	var k Key
	var key string
	err := a.db.Write(ctx, func(tx store.Tx) (err error) {
		k, key, err = a.addKey(ctx, tx, account, kind, name, "")
		return err
	})
	if err != nil {
		return Key{}, "", err
	}
	return k, key, nil
}

// addKey makes a key. That of an app, which client names, opens nothing by itself: app.go gives it
// tokens.
func (a *Accounts) addKey(ctx context.Context, tx store.Tx, account, kind, name, client string) (Key, string, error) {
	if name = CleanName(name); name == "" {
		return Key{}, "", api.Errorf(api.CodeUsage, "the key needs a name, so that you can tell it from the others")
	}
	var closing sql.NullInt64
	var have int
	var space string
	err := tx.QueryRowContext(ctx, `SELECT space, closing_at, (SELECT count(*) FROM keys WHERE account = a.id) FROM accounts a WHERE id = ?`, account).Scan(&space, &closing, &have)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return Key{}, "", api.Errorf(api.CodeNotFound, "there is no such account")
	case err != nil:
		return Key{}, "", err
	case closing.Valid:
		return Key{}, "", api.Errorf(api.CodeConflict, "this account is being deleted")
	case have >= MaxKeys:
		return Key{}, "", api.Errorf(api.CodeRefused, "this account has %d keys, and that is the most it can have", have).
			Hint("take back one that is not used any more")
	}
	now := a.now()
	k := Key{ID: newID(), Account: account, Space: space, Kind: kind, Name: name, Created: time.Unix(now, 0).UTC()}
	var key string
	var opens []byte
	if kind != KindApp {
		key = KeyPrefix + secret()
		opens = sum(key)
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO keys (id, sum, account, space, kind, client, name, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		k.ID, opens, account, space, kind, client, name, now)
	return k, key, err
}

// Key returns what a key opens. It is looked up each time, so a key that was taken back stops
// with the next request.
func (a *Accounts) Key(ctx context.Context, key string) (Key, error) {
	return a.key(ctx, api.Errorf(api.CodeUnauthorized, "this key does not open anything here").
		Hint("it may have been taken back: connect this computer again"), `k.sum = ?`, sum(key))
}

func (a *Accounts) key(ctx context.Context, none *api.Error, where string, args ...any) (Key, error) {
	var k Key
	var used sql.NullInt64
	err := a.db.Read(ctx, func(q store.Queryer) error {
		var created int64
		err := q.QueryRowContext(ctx, `SELECT k.id, k.account, k.space, k.kind, k.name, k.created_at, k.used_at
			FROM keys k JOIN accounts a ON a.id = k.account WHERE a.closing_at IS NULL AND `+where, args...).
			Scan(&k.ID, &k.Account, &k.Space, &k.Kind, &k.Name, &created, &used)
		if errors.Is(err, sql.ErrNoRows) {
			return none
		}
		k.Created = time.Unix(created, 0).UTC()
		return err
	})
	if err != nil {
		return Key{}, err
	}
	if used.Valid {
		k.Used = time.Unix(used.Int64, 0).UTC()
	}
	if now := a.now(); now-used.Int64 >= int64(usedEvery/time.Second) {
		// Only shown to people, so a store that is busy does not turn the request away.
		if a.exec(ctx, `UPDATE keys SET used_at = ? WHERE id = ?`, now, k.ID) == nil {
			k.Used = time.Unix(now, 0).UTC()
		}
	}
	return k, nil
}

// Keys lists the keys of an account, oldest first.
func (a *Accounts) Keys(ctx context.Context, account string) ([]Key, error) {
	var keys []Key
	err := a.db.Read(ctx, func(q store.Queryer) error {
		rows, err := q.QueryContext(ctx, `SELECT id, space, kind, name, created_at, used_at FROM keys WHERE account = ? ORDER BY created_at, rowid`, account)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			k := Key{Account: account}
			var created int64
			var used sql.NullInt64
			if err := rows.Scan(&k.ID, &k.Space, &k.Kind, &k.Name, &created, &used); err != nil {
				return err
			}
			k.Created = time.Unix(created, 0).UTC()
			if used.Valid {
				k.Used = time.Unix(used.Int64, 0).UTC()
			}
			keys = append(keys, k)
		}
		return rows.Err()
	})
	return keys, err
}

// RemoveKey takes a key back. The account is part of the question, so that nobody can take back
// the key of somebody else.
func (a *Accounts) RemoveKey(ctx context.Context, account, id string) error {
	return a.db.Write(ctx, func(tx store.Tx) error {
		return one(tx.ExecContext(ctx, `DELETE FROM keys WHERE account = ? AND id = ?`, account, id))("key")
	})
}

var (
	challengeForm = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)
	verifierForm  = regexp.MustCompile(`^[A-Za-z0-9._~-]{43,128}$`)
)

// ValidChallenge reports whether s can be the fingerprint of a verifier (RFC 7636, S256).
func ValidChallenge(s string) bool { return challengeForm.MatchString(s) }

// AddCode records a person's yes to one computer and returns the code that fetches the key. The
// browser hands it to the program that asked, and the challenge makes it useless for any other.
func (a *Accounts) AddCode(ctx context.Context, account, name, challenge string) (string, error) {
	return a.addCode(ctx, account, name, challenge, App{})
}

func (a *Accounts) addCode(ctx context.Context, account, name, challenge string, app App) (string, error) {
	if name = CleanName(name); name == "" || !ValidChallenge(challenge) {
		return "", api.Errorf(api.CodeUsage, "the request to connect is not complete").Hint("start again where you began")
	}
	code := secret()
	now := a.now()
	err := a.db.Write(ctx, func(tx store.Tx) error {
		if err := sweep(ctx, tx, now); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM codes WHERE sum IN
			(SELECT sum FROM codes WHERE account = ? ORDER BY rowid DESC LIMIT -1 OFFSET ?)`, account, maxCodes-1); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO codes (sum, account, name, challenge, client, redirect, expires_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			sum(code), account, name, challenge, app.Client, app.Redirect, now+int64(CodeLasts/time.Second))
		return err
	})
	if err != nil {
		return "", err
	}
	return code, nil
}

// UseCode turns a code into the key of the computer. A code works once, and a wrong verifier
// uses it up too.
func (a *Accounts) UseCode(ctx context.Context, code, verifier string) (Key, string, error) {
	var k Key
	var key string
	err := a.useCode(ctx, code, verifier, App{}, func(tx store.Tx, account, name string) (err error) {
		k, key, err = a.addKey(ctx, tx, account, KindComputer, name, "")
		return err
	})
	if err != nil {
		return Key{}, "", err
	}
	return k, key, nil
}

// useCode uses a code up, and goes on with then only if everything about it is right. app is who
// it was made for, so that a computer cannot use the code of an app and no app that of another.
func (a *Accounts) useCode(ctx context.Context, code, verifier string, app App, then func(tx store.Tx, account, name string) error) error {
	refused := api.Errorf(api.CodeUnauthorized, "this code does not work, or not any more").Hint("start again where you began")
	var no error
	err := a.db.Write(ctx, func(tx store.Tx) error {
		var account, name, challenge string
		var made App
		err := tx.QueryRowContext(ctx, `DELETE FROM codes WHERE sum = ? AND expires_at > ? RETURNING account, name, challenge, client, redirect`, sum(code), a.now()).
			Scan(&account, &name, &challenge, &made.Client, &made.Redirect)
		if errors.Is(err, sql.ErrNoRows) {
			no = refused
			return nil
		} else if err != nil {
			return err
		}
		got := base64.RawURLEncoding.EncodeToString(sum(verifier))
		if made != app || !verifierForm.MatchString(verifier) || subtle.ConstantTimeCompare([]byte(got), []byte(challenge)) != 1 {
			no = refused // and the code stays gone: this transaction is kept
			return nil
		}
		return then(tx, account, name)
	})
	if err == nil {
		err = no
	}
	return err
}

// Delete deletes an account and its space. First all its keys stop, then wipe deletes the inboxes
// in the space, and only when that worked the account itself is gone. When it did not, the person
// stays signed in and can ask again; Unfinished finds what is left after a restart.
func (a *Accounts) Delete(ctx context.Context, account string, wipe func(ctx context.Context, space string) error) error {
	var space string
	err := a.db.Write(ctx, func(tx store.Tx) error {
		err := tx.QueryRowContext(ctx, `UPDATE accounts SET closing_at = coalesce(closing_at, ?) WHERE id = ? RETURNING space`, a.now(), account).Scan(&space)
		if errors.Is(err, sql.ErrNoRows) {
			return api.Errorf(api.CodeNotFound, "there is no such account")
		} else if err != nil {
			return err
		}
		for _, table := range []string{"keys", "codes"} {
			if _, err := tx.ExecContext(ctx, `DELETE FROM `+table+` WHERE account = ?`, account); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	if err := wipe(ctx, space); err != nil {
		return err
	}
	return a.db.Write(ctx, func(tx store.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM accounts WHERE id = ?`, account); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM spaces WHERE id = ?`, space)
		return err
	})
}

// Unfinished lists the accounts whose deletion began and did not end.
func (a *Accounts) Unfinished(ctx context.Context) ([]string, error) {
	var ids []string
	err := a.db.Read(ctx, func(q store.Queryer) error {
		rows, err := q.QueryContext(ctx, `SELECT id FROM accounts WHERE closing_at IS NOT NULL ORDER BY closing_at`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				return err
			}
			ids = append(ids, id)
		}
		return rows.Err()
	})
	return ids, err
}

// Try reads every account with its keys and writes once, and returns the ids of the accounts. It is
// for a copy that is opened with a new version before the real file is.
func (a *Accounts) Try(ctx context.Context) ([]string, error) {
	var ids []string
	err := a.db.Read(ctx, func(q store.Queryer) error {
		rows, err := q.QueryContext(ctx, `SELECT id FROM accounts ORDER BY rowid`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				return err
			}
			ids = append(ids, id)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		if err := a.db.Read(ctx, func(q store.Queryer) error { _, err := readAccount(ctx, q, id); return err }); err != nil {
			return nil, err
		}
		if _, err := a.Keys(ctx, id); err != nil {
			return nil, err
		}
	}
	const service, name = "trial", "trial"
	if err := a.Invite(ctx, service, name); err != nil {
		return nil, err
	}
	return ids, a.Uninvite(ctx, service, name)
}
