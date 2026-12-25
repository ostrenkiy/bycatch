package project

import (
	"net/netip"
	"net/url"
	"strings"
)

// aliasHosts are the hosts that some services answer SSH on beside their own.
var aliasHosts = map[string]string{
	"ssh.github.com":       "github.com",
	"altssh.gitlab.com":    "gitlab.com",
	"altssh.bitbucket.org": "bitbucket.org",
}

// anyCaseHosts take a path in any case for the same repository.
var anyCaseHosts = map[string]bool{"github.com": true, "gitlab.com": true, "bitbucket.org": true}

// CleanAddress returns host and path of a remote's address in one spelling, whichever way the
// repository was cloned: "github.com/acme/web". The way in (ssh, https), user, password, and the
// .git at the end are left out. It is empty for an address on this machine, and for one that is
// not plain: with a step upwards, an escaped character or a query it could be read in two ways.
func CleanAddress(raw string) string {
	raw = strings.TrimSpace(raw)
	host, at := "", ""
	if strings.Contains(raw, "://") {
		u, err := url.Parse(raw)
		if err != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
			return ""
		}
		scheme := strings.ToLower(u.Scheme)
		host, at = u.Hostname(), u.EscapedPath()
		switch scheme {
		case "ssh", "git", "git+ssh", "ssh+git": // their port says nothing about who answers
		case "http", "https", "git+https":
			// Another port can be another service on the same host.
			if port := u.Port(); port != "" && port != "443" && !(scheme == "http" && port == "80") {
				host += ":" + port
			}
		default:
			return ""
		}
	} else {
		// user@host:path. A colon after a slash is part of a path, and one letter before it is
		// a drive.
		before, after, ok := strings.Cut(raw, ":")
		if !ok || strings.ContainsAny(before, `/\`) || len(before) < 2 {
			return ""
		}
		host, at = before[strings.LastIndex(before, "@")+1:], after
	}
	name, port, _ := strings.Cut(strings.ToLower(host), ":")
	name = strings.TrimSuffix(name, ".")
	if to := aliasHosts[name]; to != "" {
		name = to
	}
	if ip, err := netip.ParseAddr(name); name == "" || name == "localhost" || err == nil && (ip.IsLoopback() || ip.IsUnspecified()) {
		return ""
	}
	at = strings.TrimSuffix(strings.Trim(at, "/"), ".git")
	if at == "" || strings.ContainsAny(at, "%\\?#") || strings.ContainsFunc(name+at, func(r rune) bool { return r <= ' ' || r == 0x7f }) {
		return ""
	}
	for _, part := range strings.Split(at, "/") {
		if part == "" || part == "." || part == ".." {
			return ""
		}
	}
	if anyCaseHosts[name] {
		at = strings.ToLower(at)
	}
	if port != "" {
		name += ":" + port
	}
	return name + "/" + at
}

// originAddresses returns the addresses of the remote origin of the repository that dir is in,
// where its .git is one that RepoRoot follows. Only origin counts: it is where the clone came
// from, and any other remote may be a stranger's.
func originAddresses(dir string) (out []string) {
	for _, r := range gitRemotes(dir) {
		if r.name == "origin" {
			out = append(out, CleanAddress(r.url))
		}
	}
	return out
}

// plainAddress reports whether an address can stand in a command that a person copies.
func plainAddress(address string) bool {
	return address != "" && len(address) <= 200 && !strings.ContainsFunc(address, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("-_./:", r))
	})
}
