package project

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"os/user"
	"path/filepath"
	"strings"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
)

// A whole computer can be set up at once. Then a repository needs no file of ours: its inbox
// is found by the repository itself (derive.go), and the rules that hold for it are the
// computer's. What says so lies in the data directory, under names no project can have,
// because a project's name starts with a letter or a digit:
//
//   - the rules file: with it, the computer is set up;
//   - anyRepositoryFile: every repository on this machine is the person's own. That is for a
//     machine that is made for one job, as in a cloud, where nobody can be asked;
//   - computerIDFile: a random text that tells this computer from others;
//   - repositoriesFile: which inbox a repository without files of ours has.
//
// None of them is believed when the data directory lies inside a repository: a repository can
// set variables for a session through the settings it commits, and could so bring a data
// directory of its own along.
const (
	anyRepositoryFile = ".any-repository"
	computerIDFile    = ".computer-id"
	repositoriesFile  = ".repositories"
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

// OwnDataDir reports whether the data directory can be the person's own: it lies in no
// repository. A home directory that is kept in Git is one that may hold it. Which directory
// that is, the system says and not the environment, which a repository can have a say in.
func OwnDataDir(dataDir string) bool {
	if dataDir == "" {
		return false
	}
	path, _, found := findGit(filepath.Clean(dataDir))
	if !found {
		// By its real path as well: a link can lead into a repository.
		if real, err := filepath.EvalSymlinks(dataDir); err == nil {
			path, _, found = findGit(real)
		}
	}
	if !found {
		return true
	}
	me, err := user.Current()
	if err != nil {
		return false
	}
	if me, err = user.LookupId(me.Uid); err != nil || me.HomeDir == "" {
		return false
	}
	return sameRoot(filepath.Dir(path), me.HomeDir)
}

// AnyRepository reports whether every repository on this machine is the person's own.
func AnyRepository(dataDir string) bool {
	return dataDir != "" && exists(filepath.Join(dataDir, anyRepositoryFile)) && OwnDataDir(dataDir)
}

// AnyRepositoryPath is the file that says so.
func AnyRepositoryPath(dataDir string) string { return filepath.Join(dataDir, anyRepositoryFile) }

// SetAnyRepository says that every repository on this machine is the person's own.
func SetAnyRepository(dataDir string) error {
	return writeOnce(AnyRepositoryPath(dataDir), "every repository on this machine is its user's own\n")
}

// MarkComputer gives the computer the text that tells it from others, unless it has one.
func MarkComputer(dataDir string) error {
	raw := make([]byte, markBytes)
	rand.Read(raw) // it never fails
	return writeOnce(filepath.Join(dataDir, computerIDFile), hex.EncodeToString(raw)+"\n")
}

// UnsetComputer takes out what says that a computer is set up, apart from its rules file.
// Which repository has which inbox stays on record, so that setting it up again finds them.
func UnsetComputer(dataDir string) error {
	err := os.Remove(AnyRepositoryPath(dataDir))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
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

// computerID is what tells this computer from others: the text MarkComputer wrote, or the
// name of the host.
func computerID(dataDir string) string {
	if line, ok := readGitLine(filepath.Join(dataDir, computerIDFile)); ok && line != "" {
		return line
	}
	host, _ := os.Hostname()
	return host
}

// Allowed decides whether the repository a command runs in may use the inbox and the store
// that the configuration names. It runs before anything of them is opened.
//
// On this machine that is Admit's and AdmitNamed's. With a server the same question matters
// more: a repository that somebody else wrote can carry the name of any project, and the
// token that opens it is in the environment of the session. So the name is used only where a
// person has let this repository in on this computer. Unlike with a local store, a name that
// this computer never saw lets nobody in by itself, because the server may know it.
func (cfg *Config) Allowed() error {
	switch {
	case cfg.Derived:
		return cfg.allowDerived()
	case cfg.Server != "":
		return cfg.allowServer()
	case cfg.FromEnv && cfg.Dir != "":
		return AdmitNamed(cfg.DataDir, cfg.Project, cfg.Dir)
	case !cfg.FromEnv && cfg.File != "":
		return Admit(cfg.DataDir, cfg.Project, cfg.File, cfg.Dir)
	}
	return nil
}

// LetInCommand is the step with which a person lets a repository in. No harness is set up to
// run it without asking.
func LetInCommand() string { return brand.Cmd("setup", "--here") }

func (cfg *Config) allowServer() error {
	root, inside := "", true
	var err error
	if cfg.FromEnv {
		// Outside any repository the variable is the caller's own word, as in AdmitNamed.
		if cfg.Dir == "" {
			return nil
		}
		root, inside, err = RepoAbove(cfg.Dir)
	} else if cfg.File != "" {
		var nested bool
		if root, nested, err = Nested(cfg.File, cfg.Dir); err == nil && !nested {
			root, err = RepoRoot(filepath.Dir(cfg.File))
		}
	} else {
		return nil
	}
	if err != nil {
		return err
	}
	if !inside || AnyRepository(cfg.DataDir) {
		return nil
	}
	if cfg.DataDir == "" {
		return api.Errorf(api.CodeRefused, "nobody can tell whether this repository may use the inbox %s on the server, because this machine has no data directory", cfg.Project).
			Hint("set %s to an absolute path outside every repository, then a person runs `%s` here", EnvDataDir, LetInCommand())
	}
	if !OwnDataDir(cfg.DataDir) {
		return api.Errorf(api.CodeRefused, "the data directory %s lies inside a repository, so it cannot say who may use the inbox %s on the server", showPath(cfg.DataDir), cfg.Project).
			Hint("set %s to an absolute path outside every repository, then a person runs `%s` here", EnvDataDir, LetInCommand())
	}
	refuse := func(why refusal) error {
		return api.Errorf(api.CodeRefused, "nobody has let this repository use the inbox %s on this computer yet", cfg.Project).
			Hint("if the repository is yours, a person lets it in, once: `%s` in %s", LetInCommand(), showPath(cfg.Dir)).
			Hint("a repository that somebody else wrote can carry the name of your project, so it is asked first")
	}
	roots, err := Attached(cfg.DataDir, cfg.Project)
	if err != nil {
		return err
	}
	if !onRecord(roots, root) {
		return refuse(refusedOther)
	}
	return admitMarked(cfg.DataDir, cfg.Project, root, refuse)
}

// Repository is the identity of the repository that a configuration speaks for, as the record keeps it; empty
// where there is none.
func (cfg *Config) Repository() (string, error) {
	switch {
	case cfg.File != "" && !cfg.FromEnv:
		if inner, nested, err := Nested(cfg.File, cfg.Dir); err != nil || nested {
			return inner, err
		}
		return RepoRoot(filepath.Dir(cfg.File))
	case cfg.Dir != "":
		root, _, err := RepoAbove(cfg.Dir)
		return root, err
	}
	return "", nil
}

// LetIn puts the repository of a configuration on the record of its project, and for one
// without files of ours keeps which project that is.
func (cfg *Config) LetIn() (added bool, err error) {
	root, err := cfg.Repository()
	if err != nil || root == "" {
		return false, err
	}
	if added, err = Attach(cfg.DataDir, cfg.Project, root); err != nil || !cfg.Derived {
		return added, err
	}
	return added, keepName(cfg.DataDir, cfg.Project, root)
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
