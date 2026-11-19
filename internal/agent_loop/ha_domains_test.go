package agentloop

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	llm "github.com/archer-developer/miranda-llm"
	"github.com/archer-developer/miranda-llm/llmtest"
	"github.com/archer-developer/miranda/internal/mcp/mcptest"
)

// haLiveContextResult is a trimmed real GetLiveContext result: two lights,
// a media player, and an attribute that happens to be called "domain" —
// indented deeper, so it must not count as an entity's domain.
const haLiveContextResult = `{"success": true, "result": "Live Context: An overview of the areas and the devices in this smart home:\n` +
	`- names: Подсветка\n  domain: light\n  state: 'on'\n  areas: Кабинет\n` +
	`- names: Станция Мини 3 Про\n  domain: media_player\n  state: paused\n  attributes:\n    domain: bogus\n` +
	`- names: Люстра\n  domain: light\n  state: 'off'\n"}`

// haTools mirrors the shapes HA's MCP server declares: GetLiveContext's
// domain is anyOf [{}, array of strings], HassTurnOn's a plain string list.
func haTools() []llm.ToolDef {
	return []llm.ToolDef{
		{Name: "GetLiveContext", Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"name": map[string]any{"type": "string"},
				"domain": map[string]any{"anyOf": []any{
					map[string]any{},
					map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				}},
			},
		}},
		{Name: "HassTurnOn", Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"domain": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
			},
		}},
	}
}

func TestParseHADomains(t *testing.T) {
	require.Equal(t, []string{"light", "media_player"}, parseHADomains(haLiveContextResult))
	require.Nil(t, parseHADomains(`{"success": false, "error": "boom"}`))
	require.Nil(t, parseHADomains("not json"))
}

// TestAvailableTools_TypesHADomainArgs covers the 2026-11-18 incident: the
// model must see domain as a list of strings drawn from HA's exposed domains,
// on every HA tool, without HA's own cached schema being mutated.
func TestAvailableTools_TypesHADomainArgs(t *testing.T) {
	tools := haTools()
	ha := mcptest.New("ha", tools...).WithResult("GetLiveContext", haLiveContextResult)
	other := mcptest.New("diary", llm.ToolDef{Name: "search", Parameters: map[string]any{
		"type":       "object",
		"properties": map[string]any{"domain": map[string]any{"type": "string"}},
	}})
	o, _, _ := newTestOrchestrator(t, llmtest.New("local"), ha, other)

	byName := toolsByName(t, o)
	want := map[string]any{"type": "string", "enum": []string{"light", "media_player"}}
	for _, name := range []string{"ha_GetLiveContext", "ha_HassTurnOn"} {
		domain := byName[name].Parameters["properties"].(map[string]any)["domain"].(map[string]any)
		require.Equal(t, "array", domain["type"], name)
		require.Equal(t, want, domain["items"], name)
	}
	require.Equal(t, map[string]any{"type": "string"},
		byName["diary_search"].Parameters["properties"].(map[string]any)["domain"], "non-HA servers are left alone")
	require.Contains(t, tools[0].Parameters["properties"].(map[string]any)["domain"], "anyOf", "HA's own schema must not be mutated")

	toolsByName(t, o)
	require.Len(t, ha.Calls, 1, "the domain list is cached between turns")
}

func TestAvailableTools_HADomainArgsWithoutEnumWhenFetchFails(t *testing.T) {
	ha := mcptest.New("ha", haTools()...).WithError("GetLiveContext", errors.New("ha down"))
	o, _, _ := newTestOrchestrator(t, llmtest.New("local"), ha)

	domain := toolsByName(t, o)["ha_GetLiveContext"].Parameters["properties"].(map[string]any)["domain"].(map[string]any)
	require.Equal(t, "array", domain["type"])
	require.Equal(t, map[string]any{"type": "string"}, domain["items"])
}
