package project

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/ostrenkiy/bycatch/internal/brand"
)

// A whole computer can be set up at once. Then a repository needs no file of ours: its inbox
// is found by the repository itself (derive.go), and the rules that hold for it are the
// computer's. What says so lies in the data directory, under names no project can have,
// because a project's name starts with a letter or a digit:
//
//   - the rules file: with it, the computer is set up;
//   - computerIDFile: a random text that tells this computer from others;
//   - repositoriesFile: which inbox a repository without files of ours has;
//   - takenOutFile: which of those a person took off their inbox.
//
// Neither the rules nor the names are believed when the data directory lies inside a repository: a repository can
// set variables for a session through the settings it commits, and could so bring a data
// directory of its own along.
const (
	computerIDFile   = ".computer-id"
	repositoriesFile = ".repositories"
	takenOutFile     = ".taken-out"
)

// ComputerRules returns where the rules file of a computer is, whether or not it is there.
func ComputerRules(dataDir string) string { return rulesIn(dataDir) }

func rulesIn(dir string) string {
	return brand.Settled(filepath.Join(dir, brand.RulesFile()), filepath.Join(dir, brand.FormerRulesFile()))
}

// ComputerIsSetUp reports whether repositories without files of ours have an inbox here.
func ComputerIsSetUp(dataDir string) bool {
	return dataDir != "" && exists(ComputerRules(dataDir)) && OwnDataDir(dataDir)
}

// MarkComputer gives the computer the text that tells it from others, unless it has one.
func MarkComputer(dataDir string) error {
	raw := make([]byte, markBytes)
	rand.Read(raw) // it never fails
	return writeOnce(filepath.Join(dataDir, computerIDFile), hex.EncodeToString(raw)+"\n")
}

func writeOnce(path, text string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, fs.ErrExist) {
		return nil
	} else if err != nil {
		return err
	}
	_, err = f.WriteString(text)
	return errors.Join(err, f.Close())
}

// UnsetComputer takes out what says that a computer is set up, apart from its rules file.
// Which repository has which inbox stays on record, so that setting it up again finds them.
func UnsetComputer(dataDir string) error {
	if err := os.Remove(TrustedPath(dataDir)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	// The names of projects are made with the id, so it stays as long as there are notes.
	if entries, err := os.ReadDir(dataDir); err == nil && len(entries) == 1 && entries[0].Name() == computerIDFile {
		os.Remove(filepath.Join(dataDir, computerIDFile))
		os.Remove(dataDir)
	}
	return nil
}

// computerID is what tells this computer from others: the text MarkComputer wrote, or the
// name of the host.
func computerID(dataDir string) string {
	if line, ok := readGitLine(filepath.Join(dataDir, computerIDFile)); ok && line != "" {
		return line
	}
	host, _ := os.Hostname()
	return host
}

// keepName records which project a repository has. The last line for a repository counts.
func keepName(dataDir, name, root string) error {
	if keptName(dataDir, root) == name {
		return nil
	}
	path := filepath.Join(dataDir, repositoriesFile)
	if err := appendLine(path, name+" "+root); err != nil {
		return recordFailure("written", path, err)
	}
	return nil
}

// TakeOut takes the repository of a configuration off its inbox, at the word of a person, and
// reports whether it was in. One without files of ours would come in again with its next note, so
// the word is kept until LetIn.
func (cfg *Config) TakeOut() (was bool, err error) {
	root, err := cfg.Repository()
	if err != nil || root == "" {
		return false, err
	}
	if cfg.Derived && !takenOut(cfg.DataDir, root) {
		path := filepath.Join(cfg.DataDir, takenOutFile)
		if err := appendLine(path, root); err != nil {
			return false, recordFailure("written", path, err)
		}
		was = cfg.Server == "" && cfg.Copy == "" // it needed no record to be in
	}
	gone, err := Detach(cfg.DataDir, cfg.Project, root)
	return was || gone, err
}

func takenOut(dataDir, root string) bool {
	roots, _, err := readAttached(filepath.Join(dataDir, takenOutFile))
	return err != nil || onRecord(roots, root) // what cannot be read may say so
}

// KeepInbox makes the inbox that a repository without files of ours was found to have its own for
// good. The first note does that, which is no person's word (firstUseFile).
func (cfg *Config) KeepInbox() error {
	root, err := cfg.Repository()
	if err != nil || root == "" || !cfg.Derived {
		return err
	}
	in, err := IsAttached(cfg.DataDir, cfg.Project, root)
	if err != nil {
		return err
	}
	if !in {
		if err := attachFirst(cfg.DataDir, cfg.Project, root); err != nil {
			return err
		}
	}
	return keepName(cfg.DataDir, cfg.Project, root)
}

// kept is one line of the record of names.
type kept struct{ name, root string }

func keptNames(dataDir string) []kept {
	lines, _, err := readAttached(filepath.Join(dataDir, repositoriesFile))
	if err != nil {
		return nil // each project's own record decides, so nothing is let in by this
	}
	var out []kept
	for _, line := range lines {
		if name, root, ok := strings.Cut(line, " "); ok && ValidName(name) {
			out = append(out, kept{name, root})
		}
	}
	return out
}

func keptName(dataDir, root string) string {
	all := keptNames(dataDir)
	for i := len(all) - 1; i >= 0; i-- {
		if sameRoot(all[i].root, root) {
			return all[i].name
		}
	}
	return ""
}
