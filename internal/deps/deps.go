// Package deps pins the third-party modules in go.mod before the packages that use
// them exist, so parallel work never has to touch go.mod or go.sum. Nothing imports it.
// It is removed once store, cli and project import these modules themselves.
package deps

import (
	_ "github.com/BurntSushi/toml"
	_ "github.com/spf13/pflag"
	_ "modernc.org/sqlite"
)
