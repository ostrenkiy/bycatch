package cli

import (
	"os"
	"path/filepath"
	"time"

	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/project"
)

// The Codex plugin on a computer that has the program and was never set up: the hooks run, find no
// project and would say nothing, and the person would think that their notes are kept.

const (
	// Codex tells the hooks of a plugin where the plugin is and where it may keep files. Nobody
	// else sets these two, so they also say that the hook comes from the plugin.
	envPluginRoot, envPluginData = "PLUGIN_ROOT", "PLUGIN_DATA"
	pluginSaid                   = "said-not-set-up"
	// pluginAgain is how long the offer rests. Somebody may want single repositories only.
	pluginAgain = 7 * 24 * time.Hour
)

// hookPluginAlone is the offer to set the computer up, or nothing.
func hookPluginAlone(c *Context) string {
	root, data := c.Env.Get(envPluginRoot), c.Env.Get(envPluginData)
	if root == "" || data == "" {
		return ""
	}
	if place, err := setupPlaces(c); err != nil || project.ComputerIsSetUp(place.DataDir) {
		return ""
	}
	said := filepath.Join(data, pluginSaid)
	if info, err := os.Stat(said); err == nil && c.Now().Sub(info.ModTime()) < pluginAgain {
		return ""
	}
	if os.MkdirAll(data, 0o700) != nil || os.WriteFile(said, nil, 0o600) != nil {
		return "" // it would come up in every session
	}
	_ = os.Chtimes(said, c.Now(), c.Now())
	return "The " + brand.Title + " plugin and its program are here, but neither this computer nor this folder is set up, so nothing is kept so far.\n" +
		"Do first what the person asked for. Then offer once, in one line, to set " + brand.Title + " up: it takes two questions, where tasks go and in which projects it works. " +
		"If they say yes, the skill " + brand.Name + ":setup says how. If they say no, leave it.\n"
}
