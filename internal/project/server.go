package project

import (
	"fmt"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
)

// The server address decides where every request goes, and with the request the bearer
// token and the content of the backlog. It comes from the environment or from the
// connection a person made for this computer, and from nowhere else (see Load). This file holds what the address and the token themselves have to
// satisfy. Load applies it when it resolves the configuration, and the HTTP client
// applies it again to the address it is about to call and the token it is about to
// send: a client that was handed a configuration from somewhere else is held to the
// same rules.

// CleanServerURL checks the form of a server address and returns it without a trailing
// slash. source says where the address came from so the error can name it.
//
// An address is http://HOST[:PORT] or https://HOST[:PORT], with a path in front of the
// API if a reverse proxy puts one there. It carries no query and no fragment, and no
// credentials: a URL is shown in errors and written to logs, and the token has a
// variable of its own. A colon after the host is followed by a port, and a port is a
// number from 1 to 65535.
func CleanServerURL(raw, source string) (string, error) {
	u, err := parseServer(raw, source)
	if err != nil {
		return "", err
	}
	u.Path = strings.TrimRight(u.Path, "/")
	u.RawPath = ""
	return u.String(), nil
}

// CheckServer applies every rule to an address that is about to be used: its form, as
// CleanServerURL checks it, and the rule for the token. withToken says whether a bearer
// token would be sent along.
//
// The token is never sent over plain http:// to another machine, where everything on
// the way could read it. The server has no TLS of its own, so a remote one is reached
// through https:// (a reverse proxy in front of it) or through a tunnel that ends on
// this machine. Without a token there is nothing to protect, and plain http to any host
// stays allowed.
func CheckServer(server string, withToken bool, source string) error {
	u, err := parseServer(server, source)
	if err != nil {
		return err
	}
	host := u.Hostname()
	if !withToken || u.Scheme == "https" || LoopbackHost(host) {
		return nil
	}
	port := u.Port()
	if port == "" {
		port = "80"
	}
	e := api.Errorf(api.CodeUsage, "%s is plain http to a host other than localhost (%s://%s): the token in %s would cross the network in clear text, so nothing was sent",
		source, u.Scheme, u.Host, EnvToken)
	remote := host
	if looksLocal(host) {
		// 0.0.0.0 is where a server listens, not where it is reached; a name under
		// .localhost is this machine only if a resolver says so. Neither is a machine
		// to open a tunnel to.
		e.Hint("if the server runs on this machine, name it by its loopback address: set %s=http://127.0.0.1:%s", source, port)
		remote = "HOST"
	}
	return e.
		Hint("use https: put a reverse proxy with TLS in front of the server and set %s to its https:// address", source).
		Hint("use a tunnel to localhost: run ssh -N -L 7878:127.0.0.1:%s %s and set %s=http://127.0.0.1:7878", port, remote, source)
}

// CheckToken holds a bearer token to what a token can be: printable ASCII with no blank
// in it. That is what a server asks of the tokens it is started with, so a token that
// breaks the rule is one no server accepts, and one with a control character in it
// cannot even be written into a header: the request would fail before it is sent, in
// words about the connection. The usual way to get such a token is a file with Windows
// line ends read into the variable.
//
// source says where the token came from so the error can name it. The error says what
// is wrong and where, and never repeats the token. An empty token is no token, and
// passes.
func CheckToken(token, source string) error {
	for i, size := 0, 0; i < len(token); i += size {
		var r rune
		r, size = utf8.DecodeRuneInString(token[i:])
		var what string
		switch {
		case r == '\r':
			what = "a carriage return"
		case r == '\n':
			what = "a line break"
		case r == '\t':
			what = "a tab"
		case r == ' ':
			what = "a space"
		case r < 0x20 || r == 0x7f:
			what = fmt.Sprintf("a control character (%U)", r)
		case r == utf8.RuneError && size == 1:
			what = "a byte that is not text"
		case r > unicode.MaxASCII:
			what = fmt.Sprintf("a character that is not ASCII (%U)", r)
		default:
			continue
		}
		// Where it is, as a reader of the value sees it: blank space around the token
		// is its start or its end, whatever of it comes first.
		where := "in its middle"
		switch {
		case strings.TrimSpace(token[:i]) == "":
			where = "at its start"
		case strings.TrimSpace(token[i+size:]) == "":
			where = "at its end"
		}
		e := api.Errorf(api.CodeUsage, "%s has %s %s, which a token cannot have, so nothing was sent", source, what, where).
			Hint("set %s to the token alone, as the server was given it: letters, digits and punctuation, with no blank and no line end", source)
		switch {
		case r != '\r' && r != '\n':
		case where == "in its middle":
			// More than one line: the token file of a server, perhaps, read whole.
			e.Hint("a file of tokens holds one to a line: set %s to one line of it", source)
		default:
			e.Hint("a token read from a file keeps the line ends of the file: strip them, for example with tr -d '\\r\\n'")
		}
		return e
	}
	return nil
}

// looksLocal reports whether a host that is not accepted as loopback is nevertheless
// one that people write when they mean this machine: the unspecified address, a name
// under .localhost, a loopback address in its IPv4-mapped form. It only chooses a hint.
func looksLocal(host string) bool {
	if strings.HasSuffix(strings.ToLower(strings.TrimSuffix(host, ".")), ".localhost") {
		return true
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	return addr.IsUnspecified() || addr.Unmap().IsLoopback()
}

// parseServer reads a server address and checks its form.
func parseServer(raw, source string) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	bad := func(why string) *api.Error {
		return api.Errorf(api.CodeUsage, "%s: %q is not a server address: %s", source, shownAddress(raw), why)
	}
	const form = "write it as http://HOST:PORT or https://HOST, for example http://127.0.0.1:7878"

	u, err := url.Parse(raw)
	if err != nil {
		return nil, bad("it does not parse as a URL").Hint(form)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, bad("it has to start with http:// or https://").Hint(form)
	}
	if u.Host == "" || u.Hostname() == "" {
		return nil, bad("it names no host").Hint(form)
	}
	if u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Contains(raw, "#") || u.User != nil {
		e := bad("it may not carry a query, a fragment or credentials")
		if u.User != nil {
			e.Hint("take the part before the @ out of the address: the token goes in %s, which is sent as a header and never shown", EnvToken)
		}
		return nil, e.Hint(form)
	}
	// A colon with nothing behind it is a port that was meant and is not there: what
	// http://HOST:$PORT comes to when the variable is not set. To an HTTP client it is
	// the default port, so the request would go to a port nobody named; and net/http
	// drops the colon from the address it calls, which then is no longer the address
	// that was checked.
	if strings.HasSuffix(u.Host, ":") {
		return nil, bad("the port after the colon is empty").
			Hint("if the address is put together from a variable, as in http://127.0.0.1:$PORT, check that the variable is set").
			Hint(form)
	}
	// A port is a number from 1 to 65535. Another one is an address that can never be
	// reached, and it is said here, where it can be read as what it is: found out from a
	// request, the failure is one to dial, and reads as a server that is down and worth
	// trying again. url.Parse has let nothing but digits through.
	if port := u.Port(); port != "" {
		switch n, err := strconv.Atoi(port); {
		case err != nil || n > 65535:
			return nil, bad("its port is above 65535, the highest there is").
				Hint("check the port: a server prints its address when it starts, as listening on http://HOST:PORT").
				Hint(form)
		case n == 0:
			return nil, bad("its port is 0, which no server can be reached at").
				Hint("port 0 is what a server is started with to be given a free port (%s): use the address it prints when it starts, as listening on http://HOST:PORT", brand.Cmd("serve", "--addr", "127.0.0.1:0")).
				Hint(form)
		}
	}
	return u, nil
}

// LoopbackHost reports whether host, as a URL names it (no brackets, no port), is this
// machine by a literal name or address: localhost in any case and with or without its
// final dot, an IPv4 address in 127.0.0.0/8, or ::1. Nothing is looked up. A name that
// resolves to a loopback address today can resolve to another machine tomorrow, and
// asking a resolver would already be a use of the network.
func LoopbackHost(host string) bool {
	if strings.EqualFold(strings.TrimSuffix(host, "."), "localhost") {
		return true
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	if addr.Is4() {
		return addr.As4()[0] == 127
	}
	return addr == netip.IPv6Loopback()
}

// shownAddress renders an address for an error message. An error is printed on a
// terminal, kept in logs and read into the context of an agent, so the parts of a URL
// that may hold a secret are not repeated: whatever stands before an @, and whatever
// follows a ? or a #.
func shownAddress(raw string) string {
	// The last @ of the whole text, not of what a parser would call the authority: a
	// password with a / or a ? in it must not be half shown because the text was cut
	// there first.
	if at := strings.LastIndex(raw, "@"); at >= 0 {
		start := 0
		if i := strings.Index(raw, "://"); i >= 0 && i < at {
			start = i + len("://")
		}
		raw = raw[:start] + "…" + raw[at:]
	}
	if i := strings.IndexAny(raw, "?#"); i >= 0 {
		raw = raw[:i+1] + "…"
	}
	return raw
}
