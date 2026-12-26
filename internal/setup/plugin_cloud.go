package setup

import (
	"github.com/ostrenkiy/bycatch/internal/brand"
)

// CloudIsUsed is what the connector says of a repository that has an inbox
// (internal/connector, work.go). The hook at the end of a turn looks for it in the record of the session.
const CloudIsUsed = brand.Name + "-is-on"

const cloudHook = "hooks/cloud.sh"

// CloudPlugin returns the plugin for sessions in a cloud, relative to its root (issue 303). A person adds it to
// their Claude account, which takes no plugin with a bin/ folder, so it brings no program: a skill, two hooks and
// the connector at the address of the service, such as https://api.example/mcp. It is not committed and not
// listed anywhere while the service is by invitation: `gen -connector ADDRESS -out DIR cloud` writes it.
func CloudPlugin(version, connector string) []File {
	run := func(event string) any {
		return []any{jsonFields{{"hooks", []any{jsonFields{
			{"type", "command"},
			{"command", `sh "${CLAUDE_PLUGIN_ROOT}/` + cloudHook + `" ` + event},
			{"timeout", 10},
		}}}}}
	}
	return []File{
		{manifestFile, pluginManifest(version, phrase("cloud-plugin-description"))},
		{".mcp.json", formatJSON(jsonFields{{"mcpServers", jsonFields{{brand.Name, jsonFields{{"type", "http"}, {"url", connector}}}}}})},
		{"hooks/hooks.json", formatJSON(jsonFields{
			{"description", phrase("cloud-hooks-description")},
			{"hooks", jsonFields{{"SessionStart", run("start")}, {"Stop", run("stop")}}},
		})},
		{cloudHook, phrase("cloud-hook.sh.tmpl")},
		{"skills/" + brand.SkillName() + "/SKILL.md", phrase("skill-cloud.md.tmpl")},
	}
}
