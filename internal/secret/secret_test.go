package secret

import (
	"strings"
	"testing"
)

// The keys here are made up. Those with a known beginning are put together from two parts, so that
// no scanner of the repository takes them for real ones.
func TestWhatLooksLikeASecret(t *testing.T) {
	r := "aZ3kQ9xT7mB2vN8cL5pW" + "4hJ6"
	for _, s := range []string{
		"gh" + "p_" + r + r[:12],
		"github" + "_pat_11AAAAAAA0" + r,
		"use sk" + "-ant-api03-" + r + " for it",
		"AK" + "IAIOSFODNN7EXAMPLE",
		"xo" + "xb-123456789012-" + r,
		"lin" + "_api_" + r,
		"-----BEGIN OPENSSH PRIVATE" + " KEY-----",
		"eyJ" + "hbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0In0.x",
		"postgres://ana:hunter2@db.example.com/shop",
		"Authorization: Bearer " + r,
		"password = \"swordfish\"",
		"password: hunter2",
		"DB_PASSWORD=swordfish",
		"the password is swordfish",
		"The password is: swordfish",
		"my api key is 12345abc",
		"PIN: 4711",
		"пароль: рыбалка",
		"Das Passwort ist geheim123",
		"mysql --password swordfish -u root",
		"curl --token=abcdef",
		`{"client_secret": "abc-def"}`,
		"BYCATCH_TOKEN=0f1e2d",
		"password:\n  swordfish",
		"9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08", // openssl rand -hex 32
		"key " + r,
	} {
		if !Likely(s) {
			t.Errorf("let through: %q", s)
		}
	}
}

func TestWhatDoesNot(t *testing.T) {
	for _, s := range []string{
		"", "Fix the login page on Safari",
		"The password is wrong after the second try",
		"the token was rejected by the server",
		"password string", "Password string `json:\"password\"`",
		"token := readToken()", "token := cfg.Token", "password: string", "token = $TOKEN", "API_KEY=<your key>",
		"if password == nil {", "It asks for a password, and nothing happens.",
		"func TestAVersion1BufferIsUpgraded(t *testing.T) {",
		"docs/decisions/2026-12-24-how-a-folder-became-a-home.md",
		"internal/login/form.go:42", "at commit 3f2a1bc", "The keyboard shortcut is Ctrl+K",
		"tokenizer: the first word", "monkey: banana",
	} {
		if Likely(s) {
			t.Errorf("taken for a secret: %q", s)
		}
	}
}

func TestFilesOfSecrets(t *testing.T) {
	for _, f := range strings.Fields(".env .env.local deploy/prod.env server.pem config/credentials.json secrets.yaml .npmrc .ssh/id_ed25519 a\\b\\id_rsa terraform.tfstate") {
		if !File(f) {
			t.Errorf("%s would be read", f)
		}
	}
	for _, f := range strings.Fields("internal/login/form.go README.md internal/server/tokens.go docs/secrets.md environment.ts") {
		if File(f) {
			t.Errorf("%s would not be read", f)
		}
	}
}
