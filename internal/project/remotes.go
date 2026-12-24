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
	remoteSection = regexp.MustCompile(`(?i)^\[\s*remote\s+"[^"]*"\s*\]`)
	remoteURL     = regexp.MustCompile(`(?i)^url\s*=\s*(.*)$`)
)

// GitRemotes returns the addresses of the remotes of the repository that dir belongs to, in
// the order of its configuration; none where there is no repository or no remote. The file is
// read and git is not run, so what other files add to it is not seen. An address can hold a
// password: it is for looking at and never for printing.
func GitRemotes(dir string) []string {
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
	var out []string
	inside := false
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") {
			inside = remoteSection.MatchString(line)
			continue
		}
		if m := remoteURL.FindStringSubmatch(line); inside && m != nil {
			if u := strings.Trim(strings.TrimSpace(m[1]), `"`); u != "" {
				out = append(out, u)
			}
		}
	}
	return out
}
