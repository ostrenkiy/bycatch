package project

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/ostrenkiy/bycatch/internal/api"
)

// Harness actor names. They are what an event records when the harness is recognised
// from its own variables.
const (
	ActorClaudeCode = "claude-code"
	ActorCodex      = "codex"
)

// Variables the harnesses set in the commands they run. See DESIGN section 9 for where
// each comes from.
const (
	envClaudeChild   = "CLAUDE_CODE_CHILD_SESSION" // "1" in commands Claude Code runs
	envClaudeLegacy  = "CLAUDECODE"                // "1" in older versions
	envClaudeSession = "CLAUDE_CODE_SESSION_ID"
	envCodexSession  = "CODEX_SESSION_ID" // the root session
	envCodexThread   = "CODEX_THREAD_ID"
)

// Variables Codex sets in a command that it runs inside its sandbox: the first on macOS,
// the second wherever the sandbox also shuts off the network, which is the default.
const (
	envCodexSandbox   = "CODEX_SANDBOX"
	envCodexNoNetwork = "CODEX_SANDBOX_NETWORK_DISABLED"
)

// SessionOf is the harness whose session runs this command, by the name its hooks go by, and
// the id of the session. Both are empty outside a session.
func SessionOf(env Env) (harness, id string) {
	if env.Get(envClaudeChild) == "1" || env.Get(envClaudeLegacy) == "1" {
		return ActorClaudeCode, env.Get(envClaudeSession)
	}
	for _, name := range []string{envCodexSession, envCodexThread} {
		if id = env.Get(name); id != "" {
			return ActorCodex, id
		}
	}
	return "", ""
}

// InCodexSandbox reports whether Codex runs this command inside its sandbox. There the
// store cannot be written, and on Windows not even the path of the project can be read.
func InCodexSandbox(env Env) bool {
	return env.Get(envCodexSandbox) != "" || env.Get(envCodexNoNetwork) != ""
}

// Host is what identity needs to know about the machine and the process, beyond the
// environment.
type Host struct {
	Name     string // host name; part of the fallback session id
	User     string // OS user name, used when the environment has none
	Terminal bool   // stdin or stderr is a terminal: with no harness detected the caller is a person
}

// DetectHost fills a Host from the running process. stdin and stderr are the streams
// the command was given; a stream that is not a file is not a terminal.
func DetectHost(stdin, stderr any) Host {
	h := Host{Terminal: IsTerminal(stdin) || IsTerminal(stderr)}
	h.Name, _ = os.Hostname()
	if u, err := user.Current(); err == nil {
		h.User = u.Username
	}
	return h
}

// IsTerminal reports whether stream is an open terminal. Anything that has no file
// descriptor (a buffer in a test, a pipe wrapped by a reader) is not one.
func IsTerminal(stream any) bool {
	f, ok := stream.(interface{ Fd() uintptr })
	if !ok {
		return false
	}
	return isTerminal(f.Fd())
}

// Screen returns how many columns the terminal has that stream is, and makes sure that it
// shows colours. It is 0 for anything that is no terminal, or one that cannot.
func Screen(stream any) int {
	f, ok := stream.(interface{ Fd() uintptr })
	if !ok || !isTerminal(f.Fd()) {
		return 0
	}
	return screen(f.Fd())
}

// Identity works out who is calling: the first match wins for each field separately.
//
//	step                         actor         kind                       session
//	1 the tool's own variables   ACTOR         ACTOR_KIND                 SESSION
//	2 Claude Code is running it  claude-code   agent                      its session id
//	3 Codex is running it        codex         agent                      its session id, else its thread id
//	4 nothing detected           OS user name  person at a terminal,      fallback id
//	                                           else agent
//
// root is what the fallback id is tied to: the directory of the project file (Load
// passes a stand-in when there is no such file).
func Identity(env Env, root string, host Host) (api.Meta, error) {
	claude := env.Get(envClaudeChild) == "1" || env.Get(envClaudeLegacy) == "1"
	codexSession := env.Get(envCodexSession)
	if codexSession == "" {
		codexSession = env.Get(envCodexThread)
	}
	codex := codexSession != ""

	var m api.Meta

	switch {
	case env.Get(EnvActor) != "":
		m.Actor = strings.TrimSpace(env.Get(EnvActor))
		if err := checkName(m.Actor, EnvActor); err != nil {
			return api.Meta{}, err
		}
	case claude:
		m.Actor = ActorClaudeCode
	case codex:
		m.Actor = ActorCodex
	default:
		m.Actor = osUser(env, host)
	}

	switch kind := env.Get(EnvActorKind); {
	case kind == api.KindPerson || kind == api.KindAgent:
		m.Kind = kind
	case kind != "":
		return api.Meta{}, api.Errorf(api.CodeUsage, "%s is %q", EnvActorKind, kind).
			Hint("set it to %s or %s, or unset it to let the tool work it out", api.KindPerson, api.KindAgent)
	case claude || codex:
		m.Kind = api.KindAgent
	case host.Terminal:
		m.Kind = api.KindPerson
	default:
		// No terminal and no harness we know: something automated is calling.
		m.Kind = api.KindAgent
	}

	switch {
	case env.Get(EnvSession) != "":
		m.Session = strings.TrimSpace(env.Get(EnvSession))
		if err := checkName(m.Session, EnvSession); err != nil {
			return api.Meta{}, err
		}
	case claude && env.Get(envClaudeSession) != "":
		m.Session = env.Get(envClaudeSession)
	case codex:
		m.Session = codexSession
	default:
		m.Session = FallbackSession(m.Actor, host.Name, root)
	}
	return m, nil
}

// FallbackSession is the session id used when neither the environment nor a harness
// supplies one: "wt-" and 8 hex digits of sha256(actor, host name, project root). It is
// one stable identity per actor, machine and working tree, so separate commands run in
// one checkout agree on who they are. That is right for a person at a terminal; an agent
// harness the tool does not know should set the session variable instead.
func FallbackSession(actor, hostName, root string) string {
	// The same tree reached through a symlink (/tmp and /private/tmp on macOS, or a
	// hook that is told a different spelling of the path) must hash alike.
	if resolved, err := filepath.EvalSymlinks(root); err == nil {
		root = resolved
	}
	sum := sha256.Sum256([]byte(actor + "\x00" + hostName + "\x00" + filepath.Clean(root)))
	return "wt-" + hex.EncodeToString(sum[:4])
}

func osUser(env Env, host Host) string {
	for _, key := range []string{"USER", "LOGNAME", "USERNAME"} {
		if name := strings.TrimSpace(env.Get(key)); name != "" && checkName(name, key) == nil {
			return name
		}
	}
	if name := strings.TrimSpace(host.User); name != "" && checkName(name, "") == nil {
		return name
	}
	return "unknown"
}

// checkName rejects identity values that would break line-oriented output or the log:
// every event prints its actor and session on one line.
func checkName(value, source string) error {
	if value == "" {
		return api.Errorf(api.CodeUsage, "%s is blank", source).
			Hint("give it a value, or unset it to let the tool work it out")
	}
	if len(value) > 128 {
		return api.Errorf(api.CodeUsage, "%s is longer than 128 bytes", source).
			Hint("use a short name or id")
	}
	for _, r := range value {
		if unicode.IsControl(r) || r == unicode.ReplacementChar {
			return api.Errorf(api.CodeUsage, "%s holds a control character", source).
				Hint("use a plain one-line name or id")
		}
	}
	return nil
}
