package project

import (
	"fmt"
	"path/filepath"
	"runtime"

	"github.com/ostrenkiy/tq/internal/api"
	"github.com/ostrenkiy/tq/internal/brand"
)

// DataDir returns the directory that holds the local stores, each in a directory of its
// own (see StorePath). It lies outside every working tree because parallel sessions
// work in separate worktrees and must still meet in one store.
//
// The environment can name it, by an absolute path; otherwise it is the platform's user
// data directory. A relative path in the environment is refused. It would be another
// directory, and with it another store, for every directory a command runs in: a
// command one directory further down finds an empty backlog, makes its own store there
// and says nothing. So cwd is not consulted; the parameter stays for the callers that
// pass it.
func DataDir(env Env, cwd string) (string, error) {
	return DataDirOn(runtime.GOOS, env, cwd)
}

// StoreDir returns the directory of one project's store: <data dir>/<project>. Every
// project has a directory of its own, so that a harness sandbox can be given write
// access to one project's store and to nothing else in the data directory. name has to
// be a valid project name (ValidName), which is what keeps the result inside dataDir.
func StoreDir(dataDir, name string) string {
	return filepath.Join(dataDir, name)
}

// StoreFile is the name of the store's file inside that directory, the same for every
// project.
func StoreFile() string { return brand.Name + ".db" }

// StorePath returns the SQLite file of one project: <data dir>/<project>/<name>.db,
// where <name> is the product's. The core opens and creates the file; the directory
// around it is made by whoever hands the core its data directory (the local client, the
// server), private to the user.
func StorePath(dataDir, name string) string {
	return filepath.Join(StoreDir(dataDir, name), StoreFile())
}

// DataDirOn is DataDir for a named operating system. Setup uses it to list the data
// directory of each platform a repository's sessions may run on.
func DataDirOn(goos string, env Env, cwd string) (string, error) {
	dir := env.Get(EnvDataDir)
	switch {
	case dir == "":
		return defaultDataDir(goos, env)
	case filepath.IsAbs(dir):
		return filepath.Clean(dir), nil
	}
	e := api.Errorf(api.CodeUsage, "%s is %q, a relative path: the store would be another one in every directory a command runs in", EnvDataDir, dir).
		Hint("set %s to an absolute path, the same for every session of this project", EnvDataDir)
	if def, err := defaultDataDir(goos, env); err == nil {
		e.Hint("or unset it: the stores are then kept in %s", def)
	}
	return "", e
}

// defaultDataDir is the data directory when the environment does not name one: the
// user data directory of the platform, under the home directory.
//
// The home directory is taken only as an absolute path, for the reason a relative
// TQ_DATA_DIR is refused (the variable is EnvDataDir): HOME=. or HOME=home would put
// the stores under whatever directory a command runs in, inside the working tree, one
// to a directory. A home directory that is no place is treated like one that is not
// set, in words that say what it is.
func defaultDataDir(goos string, env Env) (string, error) {
	home := env.Get("HOME")
	if goos != "darwin" {
		// A relative XDG_DATA_HOME is invalid by the XDG specification and is ignored.
		if xdg := env.Get("XDG_DATA_HOME"); filepath.IsAbs(xdg) {
			return filepath.Join(xdg, brand.DataDirName()), nil
		}
	}
	switch {
	case home == "":
		return "", noHome("HOME is not set")
	case !filepath.IsAbs(home):
		return "", noHome(fmt.Sprintf("HOME is %q, a relative path: the stores would be kept under every directory a command runs in", home),
			"or set HOME to the absolute path of the home directory")
	}
	if goos == "darwin" {
		return filepath.Join(home, "Library", "Application Support", brand.DataDirName()), nil
	}
	return filepath.Join(home, ".local", "share", brand.DataDirName()), nil
}

// noHome is the error for a home directory the data directory cannot be placed under.
// The first hint is the way out that needs nothing else repaired; more are what this
// case has of its own.
func noHome(why string, more ...string) error {
	e := api.Errorf(api.CodeUsage, "cannot place the data directory: %s", why).
		Hint("set %s to an absolute path that every session of this project can write", EnvDataDir)
	for _, hint := range more {
		e.Hint("%s", hint)
	}
	return e.Hint("or set %s to use a server instead of a local store", EnvServer)
}
