package project

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
)

// loginFile says which server this computer is connected to, and holds its key. No project can
// have the name.
const loginFile = ".login.json"

// Login is the connection of a computer to a server that several people share. The key and the
// address of its server are one thing here: the key is never sent anywhere else.
type Login struct {
	Server string `json:"server"` // where programs go
	People string `json:"people"` // where the person signs in
	Key    string `json:"key"`
	Name   string `json:"name"` // what the person's account page calls this computer
}

// LoginPath is where the connection is kept.
func LoginPath(dataDir string) string { return filepath.Join(dataDir, loginFile) }

// LoginCommand connects a computer to a server.
func LoginCommand(people string) string { return brand.Cmd("login", people) }

// ReadLogin returns the connection of this computer, or nil where it has none. Like the list of
// trusted repositories, it is not believed where a repository could have brought it along.
func ReadLogin(dataDir string) (*Login, error) {
	path := LoginPath(dataDir)
	info, err := os.Lstat(path)
	// A data directory that is a file holds no connection: what is said then is about that file.
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) || err == nil && !OwnDataDir(dataDir) {
		return nil, nil
	}
	bad := func(why string) (*Login, error) {
		// Never the local inbox instead: notes would go where nobody looks for them.
		return nil, api.Errorf(api.CodeUsage, "the connection of this computer in %s cannot be used: %s", showPath(path), why).
			Hint("connect it again: `%s`", LoginCommand("ADDRESS")).
			Hint("or go on without a server: `%s`", brand.Cmd("logout"))
	}
	if err != nil || !info.Mode().IsRegular() {
		return bad("it is not a file that can be read")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return bad(pathReason(err))
	}
	var l Login
	if json.Unmarshal(data, &l) != nil {
		return bad("it is damaged")
	}
	if err := l.check(); err != nil {
		return bad(api.AsError(err).Message)
	}
	return &l, nil
}

func pathReason(err error) string {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return pe.Err.Error()
	}
	return err.Error()
}

func (l *Login) check() (err error) {
	if l.Key == "" {
		return api.Errorf(api.CodeUsage, "it has no key")
	}
	if l.People, err = CleanServerURL(l.People, "the address of the account"); err != nil {
		return err
	}
	if l.Server, err = CleanServerURL(l.Server, "the address of the server"); err != nil {
		return err
	}
	if err := CheckServer(l.Server, true, "the address of the server"); err != nil {
		return err
	}
	return CheckToken(l.Key, "the key")
}

// WriteLogin keeps a connection, in a file that only this user can read, in place of the one
// that was there.
func WriteLogin(dataDir string, l Login) error {
	if err := l.check(); err != nil {
		return err
	}
	if !OwnDataDir(dataDir) {
		return api.Errorf(api.CodeRefused, "the data directory %s lies inside a repository, where a key must not be kept", showPath(dataDir)).
			Hint("set %s to an absolute path outside every repository", EnvDataDir)
	}
	failed := func(err error) error {
		return api.Errorf(api.CodeUnavailable, "the connection cannot be kept in %s: %s", showPath(dataDir), pathReason(err))
	}
	data, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		return failed(err)
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return failed(err)
	}
	tmp, err := os.CreateTemp(dataDir, loginFile+"-*") // 0600
	if err != nil {
		return failed(err)
	}
	_, err = tmp.Write(append(data, '\n'))
	if err = errors.Join(err, tmp.Sync(), tmp.Close()); err == nil {
		err = os.Rename(tmp.Name(), LoginPath(dataDir))
	}
	if err != nil {
		os.Remove(tmp.Name())
		return failed(err)
	}
	return nil
}

// RemoveLogin forgets the connection of this computer.
func RemoveLogin(dataDir string) error {
	if err := os.Remove(LoginPath(dataDir)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return api.Errorf(api.CodeUnavailable, "%s cannot be removed: %s", showPath(LoginPath(dataDir)), pathReason(err))
	}
	return nil
}

// login is the connection that holds for a project. The environment comes before it, and a
// variable that is set to nothing switches it off. It is for the inbox alone: a project without
// a rules file has none, unless this computer was set up as a whole (derive.go).
func (cfg *Config) login(env Env) error {
	if _, set := env[EnvServer]; set || cfg.DataDir == "" || !cfg.Derived && !hasInbox(cfg.Root) && !ComputerIsSetUp(cfg.DataDir) {
		return nil
	}
	l, err := ReadLogin(cfg.DataDir)
	if err != nil || l == nil {
		return err
	}
	cfg.Server, cfg.Token, cfg.People = l.Server, l.Key, l.People
	return nil
}

func hasInbox(root string) bool {
	_, err := os.Lstat(brand.Settled(filepath.Join(root, brand.RulesFile()), filepath.Join(root, brand.FormerRulesFile())))
	return err == nil
}
