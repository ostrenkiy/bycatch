package secret

import (
	"strings"
	"testing"
)

// Every value here is made up. Those with a known beginning are put together at run time, so that
// no scanner of repositories takes them for real ones.
func TestMask(t *testing.T) {
	key := func(prefix string) string { return prefix + "4fKq9ZtR2mXw7LbV1nQs8YcD" }
	for what, c := range map[string]struct{ text, secret, stays string }{
		"a GitHub token":            {"use " + key("gh"+"p_") + " for the push", key("gh" + "p_"), "for the push"},
		"an API key":                {"it was " + key("sk"+"-ant-") + ", sorry", key("sk" + "-ant-"), "sorry"},
		"a private key":             {"here:\n-----BEGIN " + "PRIVATE KEY-----\nabc\ndef\n-----END " + "PRIVATE KEY-----\nthanks", "abc\ndef", "thanks"},
		"half a private key":        {"here:\n-----BEGIN RSA " + "PRIVATE KEY-----\nabcdef", "abcdef", "here:"},
		"an address":                {"postgres://app:S3same!x@db.example/shop is down", "S3same!x", "db.example/shop is down"},
		"a webhook":                 {"post to https://hooks.slack.com/services/T0/B0/abcdef please", "abcdef", "please"},
		"a header":                  {"Authorization: Bearer abc123def456ghi", "abc123def456ghi", "Authorization"},
		"a password in words":       {"the password is Blue-Horse9, try it", "Blue-Horse9", "try it"},
		"a password in quotes":      {`password: "two words here1" for staging`, "two words here1", "for staging"},
		"a setting":                 {"DB_PASSWORD=letmein\nDEBUG=1", "letmein", "DEBUG=1"},
		"JSON":                      {`{"password": "hunter22", "user": "ana"}`, "hunter22", `"user": "ana"`},
		"German":                    {"Das Passwort lautet Sommer2026", "Sommer2026", "Das Passwort"},
		"Russian":                   {"пароль: лето2026", "лето2026", "пароль"},
		"a passphrase":              {"the passphrase is correct horse battery staple\nthen log in", "correct horse", "then log in"},
		"a PIN":                     {"PIN: 4821, then enter", "4821", "then enter"},
		"a token in a variable":     {"export API_TOKEN=a1b2c3d4e5 && run", "a1b2c3d4e5", "run"},
		"a hex key":                 {"key 0123456789abcdef0123456789abcdef works", "0123456789abcdef0123456789abcdef", "works"},
		"a random run":              {"see Zk3qP9xW2vT7mB4nR8sL1cY6 there", "Zk3qP9xW2vT7mB4nR8sL1cY6", "there"},
		"a password for something":  {"The password for the staging shop is marmalade, try it", "marmalade", "staging shop"},
		"a magic word":              {"For the staging shop the magic word is marmalade, can you look?", "marmalade", "can you look"},
		"a new password":            {"I changed the password of the server to marmalade today", "marmalade", "today"},
		"a password, turned around": {"use marmalade as the staging password please", "marmalade", "please"},
		"a password without a verb": {"the password Marm4lade does not work", "Marm4lade", "does not work"},
		"a door":                    {"the door code of the office is 4711", "4711", "office"},
		"German, for something":     {"Das Passwort für den Server ist marmelade", "marmelade", "Server"},
		"a password alone":          {"  Tr0ub4dor&3 \n", "Tr0ub4dor&3", ""},
	} {
		got, found := Mask(c.text)
		if strings.Contains(got, c.secret) || !strings.Contains(got, Hidden) || !strings.Contains(got, c.stays) {
			t.Errorf("%s: %q", what, got)
		}
		if len(found) == 0 {
			t.Errorf("%s: nothing was reported", what)
		}
	}
}

func TestMaskLeavesOrdinaryText(t *testing.T) {
	for _, text := range []string{
		"The password is wrong, and the token is missing.",
		"That took about 240,000 tokens: 7 minutes of reading.",
		"See internal/server/update_test.go and docs/decisions/2026-12-25-the-inbox-stays-in-sqlite.md",
		"The commit is cff0231, session dd7186e5-3ccb-4033-8bdc-bad34232eda2.",
		"https://github.com/ostrenkiy/bycatch/pull/124 is merged",
		"TestGroomOnTheLoopKeepsTheTrackersFindings fails",
		"Exit code: 7",
		"yes", "v0.5.0", "continue",
		"The password for the staging shop is wrong, and the password field is empty.",
		"It is the password that we should change. That is the password page.",
		"We need to change the password to log in again.",
		"The login form asks for a password to unlock it, which password manager do you use?",
		"Is the password reset mail sent?",
	} {
		if got, found := Mask(text); got != text || found != nil {
			t.Errorf("%q became %q", text, got)
		}
	}
}

// What Mask lets through has to pass the stricter look as well, or the line is gone.
func TestMaskLeavesNothingLikely(t *testing.T) {
	r := "aZ3kQ9xT7mB2vN8cL5pW" + "4hJ6"
	for _, s := range []string{
		"password:\n  swordfish", "mysql --password swordfish -u root", "PIN: 4711", "Das Passwort ist geheim123",
		"eyJ" + "hbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0In0.x", "AK" + "IAIOSFODNN7EXAMPLE", "key " + r, "password = \"swordfish\"",
		"a = 1, password: swordfish, token=" + r + "\nb = 2",
	} {
		got, _ := Mask(s)
		if stillLikely(got) || strings.Contains(got, "swordfish") || strings.Contains(got, r) {
			t.Errorf("%q became %q", s, got)
		}
	}
}

func TestElsewhere(t *testing.T) {
	got, n := Elsewhere("Blue-Horse9 did not work, is it Blue-Horse9 or not?", []string{"Blue-Horse9", "not", "worked"})
	if want := Hidden + " did not work, is it " + Hidden + " or not?"; got != want || n != 2 {
		t.Errorf("%d in %q", n, got)
	}
}

// Every name for a secret has one of the parts that are looked for first.
func TestNamePartsCoverNames(t *testing.T) {
	for _, name := range []string{"password", "passwd", "passphrase", "passcode", "pass", "pwd", "secret", "token", "api key", "apikey", "access_key",
		"credentials", "authorization", "cookie", "otp", "pin", "PIN code", "пароль", "пароля", "ключ", "токен", "Passwort", "Kennwort", "contraseña", "clave",
		"mot de passe", "senha", "hasło"} {
		if !hasName(name) || !Likely(name+": swordfish1") {
			t.Errorf("%q is not looked at", name)
		}
	}
}
