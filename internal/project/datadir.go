package project

import (
	"fmt"
	"path/filepath"
	"runtime"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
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

// InboxFile is the name of the inbox (package buffer) in the directory of a project's store.
const InboxFile = "buffer.db"

// StorePath returns the SQLite file of one project: <data dir>/<project>/<name>.db,
// where <name> is the product's. The core opens and creates the file; the directory
// around it is made by whoever hands the core its data directory (the local client, the
// server), private to the user.
func StorePath(dataDir, name string) string {
	dir := StoreDir(dataDir, name)
	return brand.Settled(filepath.Join(dir, StoreFile()), filepath.Join(dir, brand.Former+".db"))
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

// HomeDirOn returns the home directory the environment names for an operating system,
// and the variable it was read from, for messages.
//
// Everywhere but on Windows that is HOME. Windows keeps the home directory in
// USERPROFILE, and HOME is there only what a shell made of it: PowerShell, cmd and a
// harness hook that is started without a shell have none, and a Unix-style shell may
// point it somewhere else. The profile is therefore taken first, so that every session
// on the machine arrives at one directory, and HOME only where there is no profile.
func HomeDirOn(goos string, env Env) (dir, variable string) {
	if goos == "windows" {
		if profile := env.Get("USERPROFILE"); profile != "" || env.Get("HOME") == "" {
			return profile, "USERPROFILE"
		}
	}
	return env.Get("HOME"), "HOME"
}

// HomeDir is HomeDirOn for the operating system the program runs on.
func HomeDir(env Env) string {
	dir, _ := HomeDirOn(runtime.GOOS, env)
	return dir
}

// defaultDataDir is the data directory when the environment does not name one: the
// user data directory of the platform, under the home directory.
//
// The home directory is taken only as an absolute path, for the reason DataDirOn
// refuses a relative path in the variable: HOME=. or HOME=home would put the stores
// under whatever directory a command runs in, inside the working tree, one to a
// directory. A home directory that is no absolute path is refused like one that is
// not set, in words that say what it is.
//
// On Windows it is the directory Linux uses, under the profile, and not a directory
// under AppData, where such data usually goes. A program that was installed as a
// package (the Claude desktop app is one) has what it and its child processes write
// under AppData redirected into a directory of its own, without an error: a session of
// that program and a session in a terminal would each keep a store, and neither would
// see the other's. XDG_DATA_HOME is not read there either. It is no convention of the
// platform, and where a shell profile sets it, the sessions that start without that
// shell would again keep a store of their own.
func defaultDataDir(goos string, env Env) (string, error) {
	home, variable := HomeDirOn(goos, env)
	if goos != "darwin" && goos != "windows" {
		// A relative XDG_DATA_HOME is invalid by the XDG specification and is ignored.
		if xdg := env.Get("XDG_DATA_HOME"); filepath.IsAbs(xdg) {
			return inDataHome(xdg), nil
		}
	}
	switch {
	case home == "":
		return "", noHome(variable + " is not set")
	case !filepath.IsAbs(home):
		return "", noHome(fmt.Sprintf("%s is %q, a relative path: the stores would be kept under every directory a command runs in", variable, home),
			fmt.Sprintf("or set %s to the absolute path of the home directory", variable))
	}
	if goos == "darwin" {
		return inDataHome(filepath.Join(home, "Library", "Application Support")), nil
	}
	return inDataHome(filepath.Join(home, ".local", "share")), nil
}

// inDataHome is the data directory below the platform's directory for user data: the one
// of the former name where only that is there, so that nobody meets an empty inbox after
// the rename. It is not moved: a program of the former name may still run beside this one,
// and would start an empty inbox in the old place.
func inDataHome(home string) string {
	return brand.Settled(filepath.Join(home, brand.DataDirName()), filepath.Join(home, brand.Former))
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
