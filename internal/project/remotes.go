package project

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// maxGitConfigBytes bounds what is read of a repository's git configuration.
const maxGitConfigBytes = 256 << 10

var (
	remoteSection = regexp.MustCompile(`(?i)^\[\s*remote\s+"([^"]*)"\s*\]`)
	remoteURL     = regexp.MustCompile(`(?i)^url\s*=\s*(.*)$`)
)

// GitRemotes returns the addresses of the remotes of the repository that dir belongs to, in
// the order of its configuration; none where there is no repository or no remote. The file is
// read and git is not run, so what other files add to it is not seen. An address can hold a
// password: it is for looking at and never for printing.
func GitRemotes(dir string) []string {
	var out []string
	for _, r := range gitRemotes(dir) {
		out = append(out, r.url)
	}
	return out
}

// remote is one address of a remote, and the remote's name.
type remote struct{ name, url string }

func gitRemotes(dir string) []remote {
	common := gitCommonDir(filepath.Clean(dir))
	if common == "" {
		return nil
	}
	path := filepath.Join(common, "config")
	if info, err := os.Lstat(path); err != nil || !info.Mode().IsRegular() {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	data, over, err := readAtMost(f, maxGitConfigBytes)
	if err != nil || over {
		return nil
	}
	var out []remote
	name, inside := "", false
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") {
			m := remoteSection.FindStringSubmatch(line)
			if inside = m != nil; inside {
				name = m[1]
			}
			continue
		}
		if m := remoteURL.FindStringSubmatch(line); inside && m != nil {
			if u := strings.Trim(strings.TrimSpace(m[1]), `"`); u != "" {
				out = append(out, remote{name, u})
			}
		}
	}
	return out
}
