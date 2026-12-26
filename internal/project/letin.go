package project

import (
	"errors"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
)

// Which repository may use a project with a server is a person's word, and it is kept in the data
// directory. There are two ways to give it. One repository is put on the record of attached ones,
// as with a local store (attached.go). Or its address is on the list of trusted ones: that is for
// a machine in a cloud, which is new for each session, and where nobody is there to be asked.
// The list's name is one that no project can have, because a project's name starts with a letter
// or a digit.
//
// Neither is believed when the data directory lies inside a repository: a repository can set
// variables for a session through the settings it commits, and could so bring a data directory
// of its own along.
const trustedFile = ".trusted-repositories"

const (
	maxTrustedBytes = 64 << 10
	trustedAll      = "/*" // at the end of an address: everything below that owner
	trustedFor      = "="  // between an address and the one project it may use
)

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

// TrustedPath is the list of trusted addresses.
func TrustedPath(dataDir string) string { return filepath.Join(dataDir, trustedFile) }

// Trusted returns the addresses of the repositories that may use the project they name on this
// computer. It is empty where the list is not to be believed.
func Trusted(dataDir string) []string {
	if !OwnDataDir(dataDir) {
		return nil
	}
	path := TrustedPath(dataDir)
	if info, err := os.Lstat(path); err != nil || !info.Mode().IsRegular() {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	data, over, err := readAtMost(f, maxTrustedBytes)
	if err != nil || over {
		return nil
	}
	var out []string
	for _, line := range strings.Split(string(data), "\n") {
		// Read as it was written: a line that says something else now is no address.
		if line = strings.TrimSpace(line); line != "" && TrustAddress(line) == line {
			out = append(out, line)
		}
	}
	return out
}

// TrustAddress is the one spelling of an address on the list, or empty where it is none. It takes
// what git clone takes, the short "github.com/acme/web", and "github.com/acme/*" for everything of
// one owner. A whole host is nobody's own.
//
// "=PROJECT" behind it ties it to one project. The project file is a part of the repository, so whoever
// can propose a change to it can write another name there, and the branch of a pull request has the
// address of the repository it is for.
func TrustAddress(raw string) string {
	raw = strings.TrimSpace(raw)
	if at := strings.LastIndex(raw, trustedFor); at >= 0 {
		address, name := TrustAddress(raw[:at]), raw[at+1:]
		if address == "" || strings.Contains(address, trustedFor) || !nameRE.MatchString(name) {
			return ""
		}
		return address + trustedFor + name
	}
	owner, all := strings.CutSuffix(raw, trustedAll)
	if !strings.Contains(owner, ":") {
		owner = "https://" + owner
	} else if !strings.Contains(owner, "://") && !strings.Contains(owner, "@") {
		// host:port/path is meant as an address of the web, as the list writes it.
		if host, rest, _ := strings.Cut(owner, ":"); strings.Trim(strings.SplitN(rest, "/", 2)[0], "0123456789") == "" && !strings.Contains(host, "/") {
			owner = "https://" + owner
		}
	}
	address := CleanAddress(owner)
	if address == "" || strings.Contains(address, "*") {
		return ""
	}
	if all {
		address += trustedAll
	}
	return address
}

// Trust puts addresses on the list, and Untrust takes them off. Both say whether that changed it.
// An address that is tied to a project takes the place of the same one without a tie.
func Trust(dataDir string, addresses []string) (changed bool, err error) {
	list := Trusted(dataDir)
	for _, a := range addresses {
		if bare, _, tied := strings.Cut(a, trustedFor); tied {
			if i := slices.Index(list, bare); i >= 0 {
				list, changed = slices.Delete(list, i, i+1), true
			}
		}
		if !slices.Contains(list, a) {
			list, changed = append(list, a), true
		}
	}
	if !changed {
		return false, nil
	}
	return true, writeTrusted(dataDir, list)
}

func Untrust(dataDir string, addresses []string) (changed bool, err error) {
	var list []string
	for _, a := range Trusted(dataDir) {
		if slices.Contains(addresses, a) {
			changed = true
		} else {
			list = append(list, a)
		}
	}
	if !changed {
		return false, nil
	}
	return true, writeTrusted(dataDir, list)
}

func writeTrusted(dataDir string, list []string) error {
	path := TrustedPath(dataDir)
	if len(list) == 0 {
		return os.Remove(path)
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dataDir, trustedFile+"-*")
	if err != nil {
		return err
	}
	_, err = tmp.WriteString(strings.Join(list, "\n") + "\n")
	if err = errors.Join(err, tmp.Close()); err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}

// trusted reports whether the repository that dir is in may use a project by the list: by where it was
// cloned from.
func trusted(dataDir, dir, name string) bool {
	list := Trusted(dataDir)
	from := originAddresses(dir)
	if len(list) == 0 || len(from) == 0 {
		return false
	}
	for _, address := range from { // an origin can have several, and then each has to be
		if !slices.ContainsFunc(list, func(t string) bool {
			t, only, tied := strings.Cut(t, trustedFor)
			if tied && only != name {
				return false
			}
			if owner, all := strings.CutSuffix(t, "*"); all {
				return address != "" && strings.HasPrefix(address, owner)
			}
			return address != "" && address == t
		}) {
			return false
		}
	}
	return true
}

// Allowed decides whether the repository a command runs in may use the inbox and the store
// that the configuration names. It runs before anything of them is opened.
//
// On this machine that is Admit's and AdmitNamed's. With a server the same question matters
// more: a repository that somebody else wrote can carry the name of any project, and the
// token that opens it is in the environment of the session. So the name is used only where a
// person has let this repository in on this computer. Unlike with a local store, a name that
// this computer never saw lets nobody in by itself, because the server may know it.
func (cfg *Config) Allowed() error { return cfg.allowed(false) }

// WouldAllow is Allowed for whoever only looks: it says the same and writes nothing.
func (cfg *Config) WouldAllow() error { return cfg.allowed(true) }

func (cfg *Config) allowed(look bool) error {
	switch {
	case cfg.Derived:
		return cfg.allowDerived(look)
	case cfg.Server != "":
		return cfg.allowServer(look)
	case cfg.FromEnv && cfg.Dir != "":
		return admitNamed(cfg.DataDir, cfg.Project, cfg.Dir, look)
	case !cfg.FromEnv && cfg.File != "":
		return admitFile(cfg.DataDir, cfg.Project, cfg.File, cfg.Dir, look)
	}
	return nil
}

// LetInCommand is the step with which a person lets a repository in. No harness is set up to
// run it without asking.
func LetInCommand() string { return brand.Cmd("setup", "--here") }

// WaitingHint names the list of all repositories that wait. It says that looking is safe: agents took
// the command for the yes itself, and did not dare to run it (issue 307).
func WaitingHint() string {
	return fmt.Sprintf("`%s` lists all repositories that wait. Run by an agent it lets none in, so look first, and the person answers for all at once", brand.Cmd("setup", "--projects"))
}

func (cfg *Config) allowServer(look bool) error {
	switch {
	case cfg.FromEnv:
		// Outside any repository the variable is the caller's own word, as in AdmitNamed.
		if cfg.Dir == "" {
			return nil
		}
		root, inside, err := RepoAbove(cfg.Dir)
		if err != nil || !inside {
			return err
		}
		return cfg.allowOnServer(cfg.Dir, root, look)
	case cfg.File != "":
		// The repository of the project file first: it says the name, and by which rules things
		// leave the inbox. Then the one the command runs in, where that is another one.
		dir := filepath.Dir(cfg.File)
		root, err := RepoRoot(dir)
		if err != nil {
			return err
		}
		inner, nested, err := Nested(cfg.File, cfg.Dir)
		if err != nil {
			return err
		}
		if err := cfg.allowOnServer(dir, root, look); err != nil || !nested {
			return err
		}
		return cfg.allowOnServer(cfg.Dir, inner, look)
	}
	return nil
}

// allowOnServer asks about one repository: dir is a directory in it, and root its identity.
func (cfg *Config) allowOnServer(dir, root string, look bool) error {
	if err := refuseTakenOut(cfg.DataDir, root); err != nil {
		return err
	}
	if trusted(cfg.DataDir, dir, cfg.Project) {
		return nil
	}
	if !OwnDataDir(cfg.DataDir) {
		why := "this machine has no data directory"
		if cfg.DataDir != "" {
			why = "the data directory " + showPath(cfg.DataDir) + " lies inside a repository"
		}
		return api.Errorf(api.CodeRefused, "nobody can tell whether this repository may use the project %s on the server, because %s", cfg.Project, why).
			Hint("set %s to an absolute path outside every repository, then a person runs `%s` in %s", EnvDataDir, LetInCommand(), showPath(dir))
	}
	refuse := func(refusal) error {
		how := fmt.Sprintf("if it is yours, a person lets it in, once: `%s` in %s. An agent asks them now, and runs it after their yes", LetInCommand(), showPath(dir))
		if from := originAddresses(dir); len(from) == 1 && plainAddress(from[0]) {
			how += fmt.Sprintf(" (for machines in a cloud, their setup script: `%s`)", brand.Cmd("setup", "--trust", from[0]+trustedFor+cfg.Project))
		}
		return api.Errorf(api.CodeRefused, "nobody has let this repository use the project %s on this computer yet", cfg.Project).
			Hint("%s", how).
			Hint("%s", WaitingHint()).
			Hint("it is asked because a repository that somebody else wrote can carry the name of your project")
	}
	roots, err := Attached(cfg.DataDir, cfg.Project)
	if err != nil {
		return err
	}
	if !onRecord(roots, root) {
		return refuse(refusedOther)
	}
	if in, err := letIn(cfg.DataDir, cfg.Project, root); err != nil {
		return err
	} else if !in {
		return refuse(refusedOther)
	}
	return admitMarked(cfg.DataDir, cfg.Project, root, look, refuse)
}

// Repository is the identity of the repository that a configuration speaks for, as the record
// keeps it; empty where there is none.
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
	if cfg.File != "" && !cfg.FromEnv {
		dir := filepath.Dir(cfg.File)
		if _, nested, err := Nested(cfg.File, cfg.Dir); err != nil {
			return false, err
		} else if nested {
			// Whose project it is, is settled where the project file is, before others join.
			outer := *cfg
			outer.Dir = dir
			if err := outer.Allowed(); err != nil {
				return false, api.Errorf(api.CodeRefused, "the project file is in the repository around this one, and that one may not use the project %s itself", cfg.Project).
					Hint("run `%s` in %s first", LetInCommand(), showPath(dir))
			}
		}
	}
	was, err := letIn(cfg.DataDir, cfg.Project, root)
	if err != nil {
		return false, err
	}
	added, err = Attach(cfg.DataDir, cfg.Project, root)
	added = added || !was
	if err != nil || !cfg.Derived {
		return added, err
	}
	return added, keepName(cfg.DataDir, cfg.Project, root)
}
