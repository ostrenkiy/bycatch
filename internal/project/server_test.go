package project

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/ostrenkiy/tq/internal/api"
	"github.com/ostrenkiy/tq/internal/brand"
)

func TestCleanServerURL(t *testing.T) {
	good := map[string]string{
		"http://127.0.0.1:7878":           "http://127.0.0.1:7878",
		"http://127.0.0.1:7878/":          "http://127.0.0.1:7878",
		"  https://backlog.example  ":     "https://backlog.example",
		"https://backlog.example/team/":   "https://backlog.example/team",
		"https://backlog.example/a/b///":  "https://backlog.example/a/b",
		"HTTPS://Backlog.Example":         "https://Backlog.Example",
		"http://[::1]:7878":               "http://[::1]:7878",
		"http://backlog.example":          "http://backlog.example", // the form is fine; the token rule is CheckServer's
		"https://backlog.example:8443/tq": "https://backlog.example:8443/tq",
	}
	for in, want := range good {
		got, err := CleanServerURL(in, EnvServer)
		if err != nil || got != want {
			t.Errorf("CleanServerURL(%q) = %q, %v; want %q", in, got, err, want)
		}
	}

	bad := []struct {
		name, in string
		wantIn   string // in the message
	}{
		{"no scheme", "backlog.example", "it has to start with http:// or https://"},
		{"a host and a port read as a scheme", "localhost:7878", "it has to start with http:// or https://"},
		{"another scheme", "ftp://backlog.example", "it has to start with http:// or https://"},
		{"a file", "file:///tmp/x", "it has to start with http:// or https://"},
		{"a socket", "unix:///tmp/sock", "it has to start with http:// or https://"},
		{"a script", "javascript:alert(1)", "it has to start with http:// or https://"},
		{"no host", "http://", "it names no host"},
		{"a port and no host", "http://:7878", "it names no host"},
		{"no slashes", "http:backlog.example", "it names no host"},
		{"a query", "https://backlog.example/?team=a", "may not carry a query, a fragment or credentials"},
		{"an empty query", "https://backlog.example?", "may not carry a query, a fragment or credentials"},
		{"a fragment", "https://backlog.example/#x", "may not carry a query, a fragment or credentials"},
		{"an empty fragment", "https://backlog.example#", "may not carry a query, a fragment or credentials"},
		{"a user and a password", "https://ana:hunter2@backlog.example", "may not carry a query, a fragment or credentials"},
		{"a user alone", "https://ana@backlog.example", "may not carry a query, a fragment or credentials"},
		{"a host dressed as a user", "http://127.0.0.1@backlog.example", "may not carry a query, a fragment or credentials"},
		{"a control character", "http://backlog.example\x7f", "does not parse as a URL"},
		{"a space in the host", "http://backlog example", "does not parse as a URL"},
		{"a backslash in the host", `http://127.0.0.1\@backlog.example`, "does not parse as a URL"},
		{"a port that is not a number", "http://backlog.example:http", "does not parse as a URL"},
		{"an empty port", "http://127.0.0.1:", "the port after the colon is empty"},
		{"an empty port after a name", "https://backlog.example:", "the port after the colon is empty"},
		{"an empty port after an address in brackets", "http://[::1]:", "the port after the colon is empty"},
		{"an empty port in front of a path", "http://localhost:/team/", "the port after the colon is empty"},
		{"empty", "   ", "it has to start with http:// or https://"},
	}
	for _, tt := range bad {
		t.Run(tt.name, func(t *testing.T) {
			_, err := CleanServerURL(tt.in, EnvServer)
			e := wantError(t, err, api.CodeUsage)
			if !strings.HasPrefix(e.Message, EnvServer+": ") || !strings.Contains(e.Message, "is not a server address") || !strings.Contains(e.Message, tt.wantIn) {
				t.Errorf("message = %q, want it to name %s and say %q", e.Message, EnvServer, tt.wantIn)
			}
			if last := e.Hints[len(e.Hints)-1]; !strings.Contains(last, "http://HOST:PORT or https://HOST") {
				t.Errorf("the last hint should show the form of an address: %q", e.Hints)
			}
			// CheckServer holds an address to the same form.
			if err := CheckServer(tt.in, false, EnvServer); err == nil {
				t.Errorf("CheckServer accepts %q", tt.in)
			}
		})
	}

	// An empty port is what an address put together from a variable comes to when the
	// variable is not set, and to an HTTP client it means the default port. It is
	// refused in words about the port, and the first hint names the likely cause:
	// nothing is called on a port that nobody named.
	_, err := CleanServerURL("http://127.0.0.1:", EnvServer)
	e := wantError(t, err, api.CodeUsage)
	if len(e.Hints) != 2 || !strings.Contains(e.Hints[0], "http://127.0.0.1:$PORT") || !strings.Contains(e.Hints[0], "variable is set") {
		t.Errorf("hints = %q, want the first to point at a variable that is not set", e.Hints)
	}
	// A port that is there is taken as it is written, whatever number it is.
	for _, in := range []string{"http://127.0.0.1:0", "http://127.0.0.1:80", "https://backlog.example:443", "http://127.0.0.1:07878", "http://[::1]:65535"} {
		if got, err := CleanServerURL(in, EnvServer); err != nil || got != in {
			t.Errorf("CleanServerURL(%q) = %q, %v", in, got, err)
		}
	}
}

// An error about an address is printed, logged and read by agents, so it never repeats
// the parts of a URL that can hold a secret.
func TestServerErrorsDoNotRepeatSecrets(t *testing.T) {
	tests := []struct {
		in        string
		secrets   []string
		wantShown string
	}{
		{"https://ana:hunter2@backlog.example", []string{"hunter2", "ana"}, `"https://…@backlog.example"`},
		{"ftp://ana:hunter2@backlog.example/x", []string{"hunter2", "ana"}, `"ftp://…@backlog.example/x"`},
		{"https://backlog.example/?token=hunter2", []string{"hunter2"}, `"https://backlog.example/?…"`},
		{"https://backlog.example/#hunter2", []string{"hunter2"}, `"https://backlog.example/#…"`},
		{"http://ana:hun?ter2@backlog example", []string{"hun", "ter2", "ana"}, `"http://…@backlog example"`},
		{"http://ana:hun/ter2@backlog.example:port", []string{"hun", "ter2", "ana"}, `"http://…@backlog.example:port"`},
		{"ana:hunter2@backlog.example", []string{"hunter2", "ana"}, `"…@backlog.example"`},
	}
	for _, tt := range tests {
		_, err := CleanServerURL(tt.in, EnvServer)
		e := wantError(t, err, api.CodeUsage)
		all := e.Message + "\n" + strings.Join(e.Hints, "\n")
		for _, secret := range tt.secrets {
			if strings.Contains(all, secret) {
				t.Errorf("%q: the error repeats %q:\n%s", tt.in, secret, all)
			}
		}
		if !strings.Contains(e.Message, tt.wantShown) {
			t.Errorf("%q: message %q should show the address as %s", tt.in, e.Message, tt.wantShown)
		}
	}

	// Credentials get a hint of their own, ahead of the general one: where the token goes.
	_, err := CleanServerURL("https://ana:hunter2@backlog.example", EnvServer)
	e := wantError(t, err, api.CodeUsage)
	if len(e.Hints) != 2 || !strings.Contains(e.Hints[0], EnvToken) || !strings.Contains(e.Hints[0], "@") {
		t.Errorf("hints = %q, want the first to send the secret to %s", e.Hints, EnvToken)
	}
}

// Loopback means the literal names and addresses and nothing that would have to be
// looked up (DESIGN section 8).
func TestLoopbackHost(t *testing.T) {
	yes := []string{
		"localhost", "LOCALHOST", "LocalHost", "localhost.", "Localhost.",
		"127.0.0.1", "127.0.0.2", "127.1.2.3", "127.255.255.254",
		"::1", "0:0:0:0:0:0:0:1", "0000:0000:0000:0000:0000:0000:0000:0001",
	}
	no := []string{
		"", ".", "localhost..", "local host", "localhostx", "xlocalhost", "notlocalhost",
		"app.localhost", "localhost.example", "localhost.localdomain", "ip6-localhost",
		"backlog.example", "127.0.0.1.example", "127.0.0.1.", "127.1", "127", "0x7f.0.0.1", "0177.0.0.1", "2130706433",
		"128.0.0.1", "126.255.255.255", "0.0.0.0", "10.0.0.1", "192.168.1.1", "169.254.0.1",
		"::", "::2", "::ffff:127.0.0.1", "::127.0.0.1", "fe80::1", "::1%lo0", "[::1]", "1",
	}
	for _, h := range yes {
		if !LoopbackHost(h) {
			t.Errorf("LoopbackHost(%q) = false, want true", h)
		}
	}
	for _, h := range no {
		if LoopbackHost(h) {
			t.Errorf("LoopbackHost(%q) = true, want false", h)
		}
	}
}

// The token is never sent over plain http to another machine; without a token plain
// http to any host stays allowed (DESIGN section 8).
func TestCheckServerTokenRule(t *testing.T) {
	tests := []struct {
		server    string
		withToken bool
		refused   bool
	}{
		// https carries the token anywhere.
		{"https://backlog.example", true, false},
		{"https://backlog.example:8443/team", true, false},
		{"https://10.0.0.5", true, false},
		{"HTTPS://backlog.example", true, false},
		// Plain http carries it to this machine only.
		{"http://127.0.0.1:7878", true, false},
		{"http://127.0.0.1", true, false},
		{"http://127.8.9.10:7878", true, false},
		{"http://localhost:7878", true, false},
		{"http://LOCALHOST:7878", true, false},
		{"http://localhost.:7878", true, false},
		{"http://[::1]:7878", true, false},
		{"http://[::1]", true, false},
		{"http://[0:0:0:0:0:0:0:1]:7878", true, false},
		{"http://127.0.0.1:7878/behind/a/proxy", true, false},
		// And to nothing else, however local it looks.
		{"http://backlog.example", true, true},
		{"http://backlog.example:7878", true, true},
		{"HTTP://backlog.example:7878", true, true},
		{"http://10.0.0.5:7878", true, true},
		{"http://192.168.1.20:7878", true, true},
		{"http://0.0.0.0:7878", true, true},
		{"http://[::]:7878", true, true},
		{"http://[::ffff:127.0.0.1]:7878", true, true},
		{"http://[fe80::1]:7878", true, true},
		{"http://app.localhost:7878", true, true},
		{"http://localhost.example:7878", true, true},
		{"http://127.0.0.1.example:7878", true, true},
		{"http://127.1:7878", true, true},
		{"http://2130706433:7878", true, true},
		{"http://my-laptop:7878", true, true},
		// Without a token there is nothing to protect.
		{"http://backlog.example:7878", false, false},
		{"http://10.0.0.5:7878", false, false},
		{"http://127.0.0.1:7878", false, false},
		{"https://backlog.example", false, false},
	}
	for _, tt := range tests {
		err := CheckServer(tt.server, tt.withToken, EnvServer)
		if !tt.refused {
			if err != nil {
				t.Errorf("CheckServer(%q, token %v) = %v, want it allowed", tt.server, tt.withToken, err)
			}
			continue
		}
		e := wantError(t, err, api.CodeUsage)
		if !strings.Contains(e.Message, EnvServer) || !strings.Contains(e.Message, EnvToken) || !strings.Contains(e.Message, "clear text") {
			t.Errorf("CheckServer(%q): message %q should name both variables and say why", tt.server, e.Message)
		}
		// The last two hints are the two ways on: https behind a reverse proxy, or a
		// tunnel to localhost.
		if len(e.Hints) < 2 {
			t.Fatalf("CheckServer(%q): hints %q", tt.server, e.Hints)
		}
		https, tunnel := e.Hints[len(e.Hints)-2], e.Hints[len(e.Hints)-1]
		if !strings.Contains(https, "https") || !strings.Contains(https, "reverse proxy") ||
			!strings.Contains(tunnel, "tunnel to localhost") || !strings.Contains(tunnel, "http://127.0.0.1:") {
			t.Errorf("CheckServer(%q): hints %q should offer https behind a reverse proxy, then a tunnel to localhost", tt.server, e.Hints)
		}
		for _, h := range e.Hints {
			if strings.Contains(h, "|") {
				t.Errorf("CheckServer(%q): a hint joins alternatives with |: %q", tt.server, h)
			}
		}
	}

	// The tunnel hint is a command for this very server: its host and its port.
	e := wantError(t, CheckServer("http://backlog.example:9000/team", true, EnvServer), api.CodeUsage)
	if !strings.Contains(e.Message, "(http://backlog.example:9000)") {
		t.Errorf("message = %q, want the address it is about", e.Message)
	}
	if len(e.Hints) != 2 || !strings.Contains(e.Hints[1], "ssh -N -L 7878:127.0.0.1:9000 backlog.example") || !strings.Contains(e.Hints[1], EnvServer+"=http://127.0.0.1:7878") {
		t.Errorf("hints = %q", e.Hints)
	}
	e = wantError(t, CheckServer("http://backlog.example", true, EnvServer), api.CodeUsage)
	if !strings.Contains(e.Hints[1], "ssh -N -L 7878:127.0.0.1:80 backlog.example") {
		t.Errorf("tunnel hint without a port = %q", e.Hints[1])
	}

	// An address that people write when they mean this machine, and that is not one
	// the rule accepts, gets the loopback address spelt out first.
	for _, server := range []string{"http://0.0.0.0:7878", "http://[::]:7878", "http://app.localhost:7878", "http://[::ffff:127.0.0.1]:7878"} {
		e := wantError(t, CheckServer(server, true, EnvServer), api.CodeUsage)
		if len(e.Hints) != 3 || !strings.Contains(e.Hints[0], EnvServer+"=http://127.0.0.1:7878") {
			t.Errorf("CheckServer(%q): hints %q, want the loopback address offered first", server, e.Hints)
		}
		// Such an address is not a machine to open a tunnel to.
		if !strings.Contains(e.Hints[2], "ssh -N -L 7878:127.0.0.1:7878 HOST and set") {
			t.Errorf("CheckServer(%q): tunnel hint %q", server, e.Hints[2])
		}
	}
	for _, server := range []string{"http://backlog.example:7878", "http://10.0.0.5:7878", "http://localhost.example:7878"} {
		if e := wantError(t, CheckServer(server, true, EnvServer), api.CodeUsage); len(e.Hints) != 2 {
			t.Errorf("CheckServer(%q): hints %q, want the two ways on and nothing else", server, e.Hints)
		}
	}
}

// Load refuses the configuration as a whole, so that no command gets as far as a client.
func TestLoadAppliesTheTokenRule(t *testing.T) {
	root := tree(t, map[string]string{brand.ProjectFile(): `project = "p-1"`})
	host := Host{Name: "box"}
	load := func(server, token string) (*Config, error) {
		env := Env{"HOME": "/home/u", EnvActor: "ana", EnvServer: server}
		if token != "" {
			env[EnvToken] = token
		}
		return Load(env, filepath.Join(root), host)
	}

	if cfg, err := load("http://backlog.example:7878", "secret"); err == nil {
		t.Errorf("Load accepted a token over plain http to another machine: %+v", cfg)
	} else {
		e := wantError(t, err, api.CodeUsage)
		if strings.Contains(e.Message+strings.Join(e.Hints, " "), "secret") {
			t.Errorf("the error repeats the token: %q %q", e.Message, e.Hints)
		}
	}
	for _, ok := range [][2]string{
		{"http://backlog.example:7878", ""},
		{"https://backlog.example", "secret"},
		{"http://127.0.0.1:7878", "secret"},
		{"http://localhost:7878/", "secret"},
		{"http://[::1]:7878", "secret"},
	} {
		cfg, err := load(ok[0], ok[1])
		if err != nil || cfg.Server != strings.TrimRight(ok[0], "/") || cfg.Token != ok[1] {
			t.Errorf("Load with %s and token %q: %+v, %v", ok[0], ok[1], cfg, err)
		}
	}
}
