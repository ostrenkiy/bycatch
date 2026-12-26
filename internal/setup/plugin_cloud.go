package setup

import (
	"github.com/ostrenkiy/bycatch/internal/brand"
)

const cloudHook = "hooks/cloud.sh"

// CloudPlugin returns the plugin for sessions in a cloud, relative to its root (issue 303). A person adds it to
// their Claude account, which takes no plugin with a bin/ folder, so it brings no program: a skill, a hook at the start and
// the connector at the address of the service, such as https://api.example/mcp. It is not committed and not
// listed anywhere while the service is by invitation: `gen -connector ADDRESS -out DIR cloud` writes it.
func CloudPlugin(version, connector string) []File {
	// There is none at the end of a turn: whatever it says, the person reads a second message.
	start := []any{jsonFields{{"hooks", []any{jsonFields{
		{"type", "command"},
		{"command", `sh "${CLAUDE_PLUGIN_ROOT}/` + cloudHook + `"`},
		{"timeout", 10},
	}}}}}
	return []File{
		{manifestFile, pluginManifest(version, phrase("cloud-plugin-description"))},
		{".mcp.json", formatJSON(jsonFields{{"mcpServers", jsonFields{{brand.Name, jsonFields{{"type", "http"}, {"url", connector}}}}}})},
		{"hooks/hooks.json", formatJSON(jsonFields{
			{"description", phrase("cloud-hooks-description")},
			{"hooks", jsonFields{{"SessionStart", start}}},
		})},
		{cloudHook, phrase("cloud-hook.sh.tmpl")},
		{"skills/" + brand.SkillName() + "/SKILL.md", phrase("skill-cloud.md.tmpl")},
	}
}
