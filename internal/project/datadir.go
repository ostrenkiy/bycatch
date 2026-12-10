package project

import (
	"path/filepath"
	"runtime"

	"github.com/ostrenkiy/tq/internal/api"
	"github.com/ostrenkiy/tq/internal/brand"
)

// DataDir returns the directory that holds the local stores, one file per project. It
// lies outside every working tree because parallel sessions work in separate worktrees
// and must still meet in one store.
//
// The environment can name it; otherwise it is the platform's user data directory. A
// relative path in the environment is taken against cwd.
func DataDir(env Env, cwd string) (string, error) {
	return DataDirOn(runtime.GOOS, env, cwd)
}

// DataDirOn is DataDir for a named operating system. Setup uses it to list the data
// directory of each platform a repository's sessions may run on.
func DataDirOn(goos string, env Env, cwd string) (string, error) {
	if dir := env.Get(EnvDataDir); dir != "" {
		return absolute(cwd, dir), nil
	}
	home := env.Get("HOME")
	if goos == "darwin" {
		if home == "" {
			return "", noHome()
		}
		return filepath.Join(home, "Library", "Application Support", brand.DataDirName()), nil
	}
	// A relative XDG_DATA_HOME is invalid by the XDG specification and is ignored.
	if xdg := env.Get("XDG_DATA_HOME"); filepath.IsAbs(xdg) {
		return filepath.Join(xdg, brand.DataDirName()), nil
	}
	if home == "" {
		return "", noHome()
	}
	return filepath.Join(home, ".local", "share", brand.DataDirName()), nil
}

func noHome() error {
	return api.Errorf(api.CodeUsage, "cannot place the data directory: HOME is not set").
		Hint("set %s to a directory that every session of this project can write", EnvDataDir).
		Hint("or set %s to use a server instead of a local store", EnvServer)
}
