package cli

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/project"
)

// post sends one operation request to a running server and returns the status.
func post(t *testing.T, base, token string) int {
	t.Helper()
	body := `{"meta":{"actor":"tester","kind":"agent","session":"s-1"},"args":{}}`
	req, err := http.NewRequest(http.MethodPost, base+"/v1/demo/ready", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, resp.Body)
	return resp.StatusCode
}

func TestServe(t *testing.T) {
	x := newTestCLI(t)
	x.Env = project.Env{project.EnvServeTokens: "alpha-token, beta-token"} // no project, no home: serve needs neither
	dataDir := filepath.Join(x.Dir, "stores")

	srv := x.start("serve", "--addr", "127.0.0.1:0", "--data", "stores")
	line := srv.waitLine()
	if !regexp.MustCompile(`^listening on http://127\.0\.0\.1:[1-9][0-9]*$`).MatchString(line) {
		t.Fatalf("the ready line is %q, want: listening on http://127.0.0.1:PORT", line)
	}
	base := strings.TrimPrefix(line, "listening on ")

	resp, err := http.Get(base + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || string(body) != "ok\n" {
		t.Errorf("healthz = %d %q", resp.StatusCode, body)
	}

	if got := post(t, base, ""); got != http.StatusUnauthorized {
		t.Errorf("no token: status %d, want 401", got)
	}
	if got := post(t, base, "gamma-token"); got != http.StatusUnauthorized {
		t.Errorf("a wrong token: status %d, want 401", got)
	}
	// Past the token the request reaches the core; what the core answers is its affair.
	for _, token := range []string{"alpha-token", "beta-token"} {
		if got := post(t, base, token); got == http.StatusUnauthorized || got == http.StatusForbidden {
			t.Errorf("token %q: status %d, want it accepted", token, got)
		}
	}

	// --data is taken against the working directory, and created.
	if info, err := os.Stat(dataDir); err != nil || !info.IsDir() {
		t.Errorf("the data directory %s was not created: %v", dataDir, err)
	}

	r := srv.stop()
	if r.Code != api.ExitOK {
		t.Errorf("exit %d after an interrupt, want 0\nstderr: %s", r.Code, r.Stderr)
	}
	if r.Stdout != line+"\n" {
		t.Errorf("stdout = %q, want the ready line alone", r.Stdout)
	}
	if strings.Contains(r.Stderr, "alpha-token") || strings.Contains(r.Stderr, "beta-token") {
		t.Errorf("a configured token was printed: %q", r.Stderr)
	}
	if _, err := net.Dial("tcp", strings.TrimPrefix(base, "http://")); err == nil {
		t.Errorf("the port is still open after the server stopped")
	}
}

// With no token configured the server makes one up and prints it once, on stderr.
func TestServeGeneratesAToken(t *testing.T) {
	x := newTestCLI(t)
	x.Env = project.Env{project.EnvDataDir: filepath.Join(x.Dir, "data")}

	srv := x.start("serve", "--addr", "127.0.0.1:0", "--json")
	var ready struct {
		Listening string `json:"listening"`
	}
	line := srv.waitLine()
	if err := json.Unmarshal([]byte(line), &ready); err != nil || !strings.HasPrefix(ready.Listening, "http://127.0.0.1:") {
		t.Fatalf("serve --json printed %q, want one line {\"listening\":\"http://HOST:PORT\"}", line)
	}

	stderr := srv.stderr.String()
	m := regexp.MustCompile(regexp.QuoteMeta(project.EnvToken)+`=([0-9a-f]{64})\b`).FindAllStringSubmatch(stderr, -1)
	if len(m) != 1 {
		t.Fatalf("stderr should show the generated token exactly once, got:\n%s", stderr)
	}
	token := m[0][1]
	if strings.Count(stderr, token) != 1 {
		t.Errorf("the token appears more than once on stderr:\n%s", stderr)
	}
	if got := post(t, ready.Listening, token); got == http.StatusUnauthorized || got == http.StatusForbidden {
		t.Errorf("the generated token was refused: status %d", got)
	}
	if got := post(t, ready.Listening, strings.Repeat("0", 64)); got != http.StatusUnauthorized {
		t.Errorf("another token: status %d, want 401", got)
	}

	r := srv.stop()
	if r.Code != api.ExitOK || r.Stdout != line+"\n" {
		t.Errorf("exit %d, stdout %q", r.Code, r.Stdout)
	}
	if strings.Contains(r.Stdout, token) {
		t.Errorf("the token reached stdout")
	}
	// The default data directory is the one local mode uses.
	if _, err := os.Stat(filepath.Join(x.Dir, "data")); err != nil {
		t.Errorf("the default data directory was not created: %v", err)
	}
}

func TestServeTokenFile(t *testing.T) {
	x := newTestCLI(t)
	x.Env = project.Env{project.EnvDataDir: filepath.Join(x.Dir, "data")}
	if err := os.WriteFile(filepath.Join(x.Dir, "tokens"), []byte("# the team\nfile-token-1\nfile-token-2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	srv := x.start("serve", "--addr", "127.0.0.1:0", "--token-file", "tokens")
	base := strings.TrimPrefix(srv.waitLine(), "listening on ")
	if got := post(t, base, "file-token-2"); got == http.StatusUnauthorized {
		t.Errorf("a token from the file was refused")
	}
	if got := post(t, base, "the"); got != http.StatusUnauthorized {
		t.Errorf("a word from a comment was accepted: status %d", got)
	}
	r := srv.stop()
	if r.Code != api.ExitOK || strings.Contains(r.Stderr, "generated") || strings.Contains(r.Stderr, "file-token") {
		t.Errorf("exit %d, stderr %q", r.Code, r.Stderr)
	}
}

func TestServeErrors(t *testing.T) {
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()

	tests := []struct {
		name     string
		args     []string
		env      project.Env
		wantCode int
		wantIn   string
	}{
		{"an address that is not one", []string{"--addr", "nowhere"}, nil, api.ExitUsage, "cannot listen on nowhere"},
		{"an address in use", []string{"--addr", busy.Addr().String()}, nil, api.ExitConflict, "already in use"},
		{"a token file that does not exist", []string{"--token-file", "missing"}, nil, api.ExitUsage, "cannot read the token file"},
		{"an argument", []string{"now"}, nil, api.ExitUsage, `unexpected argument "now"`},
		{"a token on the command line is not a thing", []string{"--token", "x"}, nil, api.ExitUsage, "unknown flag --token"},
		{"a token that cannot be sent", nil, project.Env{project.EnvServeTokens: "two words"}, api.ExitUsage, project.EnvServeTokens},
		{"nowhere to put the data", nil, project.Env{project.EnvDataDir: ""}, api.ExitUsage, homeNotSet()},
		{"a relative data directory in the environment", nil, project.Env{project.EnvDataDir: "stores"}, api.ExitUsage, project.EnvDataDir + ` is "stores", a relative path`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			x := newTestCLI(t)
			x.Env = project.Env{project.EnvDataDir: filepath.Join(x.Dir, "data"), project.EnvServeTokens: "tok"}
			for k, v := range tt.env {
				x.Env[k] = v
			}
			r := x.run(append([]string{"serve"}, tt.args...)...)
			if r.Code != tt.wantCode || !strings.Contains(r.Stderr, tt.wantIn) {
				t.Errorf("exit %d, stderr %q; want exit %d about %q", r.Code, r.Stderr, tt.wantCode, tt.wantIn)
			}
			if !strings.Contains(r.Stderr, "  try: ") {
				t.Errorf("the error has no hint: %q", r.Stderr)
			}
			if r.Stdout != "" {
				t.Errorf("stdout = %q", r.Stdout)
			}
		})
	}
	if !strings.Contains(commandHelp(registry["serve"]), brand.Env("SERVE_TOKENS")) {
		t.Errorf("the help of serve does not name the token variable")
	}

	// Where the environment gives the server no place for its stores, a hint names
	// the server's own way to say where they are. On the command line a relative path
	// is fine: it is taken once, against the directory the server is started in.
	for _, env := range []project.Env{{project.EnvDataDir: ""}, {project.EnvDataDir: "stores"}} {
		x := newTestCLI(t)
		x.Env = project.Env{project.EnvServeTokens: "tok"}
		for k, v := range env {
			x.Env[k] = v
		}
		r := x.run("serve")
		if r.Code != api.ExitUsage || !strings.Contains(r.Stderr, "\n  try: or name the directory for this server alone: "+brand.Cmd("serve", "--data", "DIR")+"\n") {
			t.Errorf("with %v: exit %d, stderr:\n%s", env, r.Code, r.Stderr)
		}
		if _, err := os.Stat(filepath.Join(x.Dir, "stores")); !os.IsNotExist(err) {
			t.Errorf("with %v: a directory was made in the working directory (stat: %v)", env, err)
		}
	}
	x := newTestCLI(t)
	x.Env = project.Env{project.EnvServeTokens: "tok", project.EnvDataDir: "ignored-when-the-flag-is-given"}
	srv := x.start("serve", "--addr", "127.0.0.1:0", "--data", "stores")
	srv.waitLine()
	if r := srv.stop(); r.Code != api.ExitOK {
		t.Errorf("serve --data stores: exit %d, stderr %q", r.Code, r.Stderr)
	}
	if info, err := os.Stat(filepath.Join(x.Dir, "stores")); err != nil || !info.IsDir() {
		t.Errorf("--data stores should be %s: %v", filepath.Join(x.Dir, "stores"), err)
	}
}
