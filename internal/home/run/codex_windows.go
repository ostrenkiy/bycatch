package run

import (
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows/registry"
)

// appPackages is where Windows keeps which apps from its store this person has, and their folders. The
// folder of an app has its version in the name, and nobody may list the folder above it.
const appPackages = `Software\Classes\Local Settings\Software\Microsoft\Windows\CurrentVersion\AppModel\Repository\Packages`

// codexInApp is where the app keeps its program.
func codexInApp() []string {
	all, err := registry.OpenKey(registry.CURRENT_USER, appPackages, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return nil
	}
	defer all.Close()
	names, _ := all.ReadSubKeyNames(-1)
	var out []string
	for _, name := range names {
		if !strings.HasPrefix(name, "OpenAI.Codex_") {
			continue
		}
		app, err := registry.OpenKey(registry.CURRENT_USER, appPackages+`\`+name, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		if root, _, err := app.GetStringValue("PackageRootFolder"); err == nil && root != "" {
			out = append(out, filepath.Join(root, "app", "resources", "codex.exe"))
		}
		app.Close()
	}
	return out
}
