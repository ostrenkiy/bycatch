package project

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
)

// On a computer that is set up as a whole, a repository without files of ours has an inbox
// of its own, and nothing is written into its working tree for it. The inbox is found by the
// repository:
//
//   - By the record. Once something was noted, the repository's path is on record with the
//     name of its inbox, and its mark tells it from another one at that path. A repository
//     that was moved is found by its mark. So the name stays when the address changes.
//   - By the address of its remote, before that. Every copy of a repository, on every
//     computer that shares a server, then comes to one name.
//   - By its path, where it has no address. The computer's own id is in that name, so two
//     computers on one server do not meet by accident.
//
// The address lies in .git/config. A clone does not bring that file along, but an archive or
// a shared folder can, with somebody else's address in it. So a name made from the address is
// not proof. Without a server the first repository on this computer that has it goes in, by the
// word the person gave for the whole computer: its inbox is empty then. After that another one is
// asked about, also when the first is gone (Copy). With a server the inbox of that name can hold notes from
// other computers, so there each repository takes a person's word (allowOnServer).

// derived is the inbox of a repository that says nothing about it itself.
type derived struct {
	name   string
	top    string // the top of the working tree
	copyOf string // Config.Copy
}

// findDerived returns the inbox that a directory has by its repository alone, or nil and the
// error it was given where a project file or the environment decides, or no repository is
// there. loc and found are what Find said.
func findDerived(dataDir, dir string, loc *Location, found error) (*derived, error) {
	if found != nil && api.AsError(found).Code != api.CodeNotFound || loc != nil && loc.FromEnv {
		return nil, found
	}
	root, inside, err := RepoAbove(dir)
	if err != nil || !inside {
		return nil, found
	}
	if loc != nil {
		// The project file can belong to the repository around this one. That one's inbox is
		// this one's only where a person said so.
		_, nested, err := Nested(loc.File, dir)
		if err != nil || !nested {
			return nil, found
		}
		if in, err := IsAttached(dataDir, loc.Project, root); err != nil || in {
			return nil, found
		}
	}
	at, _, _ := findGit(dir)
	d := &derived{top: filepath.Dir(at)}
	if d.name = nameOnRecord(dataDir, root); d.name != "" {
		return d, nil
	}
	if address := repoAddress(dir); address != "" {
		d.name = nameByAddress(address)
		if !trusted(dataDir, dir, d.name) {
			d.copyOf, err = otherOn(dataDir, d.name, root)
		}
		return d, err
	}
	d.name, err = nameByPath(dataDir, root, d.top)
	return d, err
}

func nameByAddress(address string) string { return slug(path.Base(address)) + "-" + digest(address) }

// NameByRemote is the name that the inbox of a repository has by the address of its remote, or "" where
// the address says nothing. It is for a caller without the repository, such as the service.
func NameByRemote(remote string) string {
	remote = strings.TrimSpace(remote)
	if !strings.Contains(remote, ":") {
		remote = "https://" + remote // github.com/acme/web
	}
	address := CleanAddress(remote)
	if address == "" {
		return ""
	}
	return nameByAddress(address)
}

// nameOnRecord is the name of the inbox that a repository is known to have.
func nameOnRecord(dataDir, root string) string {
	all := keptNames(dataDir)
	for i := len(all) - 1; i >= 0; i-- {
		if sameRoot(all[i].root, root) {
			if in, err := IsAttached(dataDir, all[i].name, root); err == nil && in {
				return all[i].name
			}
			break
		}
	}
	mark := readMark(root)
	if mark == "" {
		return ""
	}
	// It was moved, if nothing is left where it was. A copy has the mark too.
	for i := len(all) - 1; i >= 0; i-- {
		if was, err := recordedMark(dataDir, all[i].name, all[i].root); err != nil || was != mark {
			continue
		}
		if _, err := os.Lstat(all[i].root); errors.Is(err, fs.ErrNotExist) {
			return all[i].name
		}
	}
	return ""
}

// otherOn returns the path of another repository that has the inbox of a project, or "". It counts
// when it is gone or was taken out as well: a new clone in its place cannot be told from a made-up
// address, and the notes are still there. The path can be this repository's own, where the other
// one was at it before.
func otherOn(dataDir, name, root string) (string, error) {
	if in, err := IsAttached(dataDir, name, root); err != nil || in {
		return "", err
	}
	roots, err := Attached(dataDir, name)
	switch {
	case err != nil:
		return "", err
	case onRecord(roots, root):
		return root, nil
	case len(roots) > 0:
		return roots[len(roots)-1], nil
	}
	all := keptNames(dataDir)
	for i := len(all) - 1; i >= 0; i-- {
		if all[i].name == name {
			return all[i].root, nil
		}
	}
	return "", nil
}

// maxSamePath is how many repositories, one after the other, can have had an inbox by one path.
const maxSamePath = 100

// nameByPath names the inbox of a repository without an address. Where another repository had
// one at this path before, this one gets the next name.
func nameByPath(dataDir, root, top string) (string, error) {
	base := slug(filepath.Base(top))
	for n := 0; n < maxSamePath; n++ {
		name := base + "-" + digest(fmt.Sprintf("%s\n%s\n%d", computerID(dataDir), root, n))
		roots, err := Attached(dataDir, name)
		if err != nil {
			return "", err
		}
		if in, err := IsAttached(dataDir, name, root); err != nil || in || len(roots) == 0 {
			return name, err
		}
	}
	return "", api.Errorf(api.CodeInternal, "too many repositories had an inbox at %s before this one", showPath(top)).
		Hint("give this repository a name of its own: `%s` in it", brand.Cmd("init", "--project", "NAME"))
}

// NameApart gives a repository an inbox by its path, for a person who wants a second copy to
// have one of its own.
func NameApart(dataDir, dir string) (name string, err error) {
	root, inside, err := RepoAbove(dir)
	if err != nil || !inside {
		return "", err
	}
	at, _, _ := findGit(filepath.Clean(dir))
	return nameByPath(dataDir, root, filepath.Dir(at))
}

func (cfg *Config) allowDerived(look bool) error {
	root, err := cfg.Repository()
	if err == nil {
		err = refuseTakenOut(cfg.DataDir, root)
	}
	switch {
	case err != nil:
		return err
	case cfg.notChosen(root):
		return refuseNotChosen(cfg.Root)
	case cfg.Copy != "":
		return cfg.refuseCopy(root)
	case cfg.Server != "":
		return cfg.allowOnServer(cfg.Root, root, look)
	}
	return nil
}

func (cfg *Config) refuseCopy(root string) error {
	if sameRoot(cfg.Copy, root) {
		return api.Errorf(api.CodeRefused, "another repository was at this place before, with the same address and the inbox %s, and nobody has said that this one belongs to it", cfg.Project).
			Hint("if it is a new copy of that one, a person lets it in, once: `%s` in %s. An agent asks them now, and runs it after their yes", LetInCommand(), showPath(cfg.Root)).
			Hint("`%s --apart` there gives it an inbox of its own instead", LetInCommand())
	}
	return api.Errorf(api.CodeRefused, "this repository has the address of another one, in %s, which has the inbox %s, and nobody has said that they belong together", showPath(Place(cfg.Copy)), cfg.Project).
		Hint("if this is another copy of it, a person lets it in, once: `%s` in %s. An agent asks them now, and runs it after their yes", LetInCommand(), showPath(cfg.Root)).
		Hint("`%s --apart` there gives it an inbox of its own instead", LetInCommand())
}

// Place is the directory a person knows a repository by, from its identity on a record.
func Place(root string) string {
	if filepath.Base(root) == gitName {
		return filepath.Dir(root)
	}
	return root
}

// digest is what makes a name unlike any other: 64 bits of a hash.
func digest(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:8])
}

// slug is the part of a name that a person recognises.
func slug(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			b.WriteRune(r)
		case b.Len() > 0 && !strings.HasSuffix(b.String(), "-"):
			b.WriteByte('-')
		}
		if b.Len() == 40 {
			break
		}
	}
	if out := strings.Trim(b.String(), "-"); out != "" {
		return out
	}
	return "repo"
}

// repoAddress is the address of a repository in one spelling, whichever way it was cloned:
// "github.com/acme/web". It is empty where there is none that means the same on another
// computer. The remote named origin counts, else the first.
func repoAddress(dir string) string {
	first := ""
	for _, r := range gitRemotes(dir) {
		address := CleanAddress(r.url)
		if address == "" {
			continue
		}
		if r.name == "origin" {
			return address
		}
		if first == "" {
			first = address
		}
	}
	return first
}
