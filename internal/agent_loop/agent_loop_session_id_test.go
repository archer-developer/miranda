package agentloop

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	llm "github.com/archer-developer/miranda-llm"
	"github.com/archer-developer/miranda-llm/llmtest"
	"github.com/archer-developer/miranda/internal/mcp/mcptest"
)

func TestExecuteTool_InjectsSessionIDForAllowedTool(t *testing.T) {
	medical := mcptest.New("medical_card", llm.ToolDef{Name: "medical.ask"}).WithResult("medical.ask", "some answer")
	provider := llmtest.New("local",
		llmtest.Response{ToolCall: &llm.ToolCall{ID: "call-1", Name: "medical_card_medical.ask", Arguments: `{"question":"hi"}`}},
		llmtest.Response{Text: "Done."},
	)
	o, _, _ := newTestOrchestrator(t, provider, medical)
	o.SetMCPServerExtensions(map[string]MCPServerExtension{
		"medical_card": {SessionIDArg: "sessionId", SessionIDTools: map[string]bool{"medical.ask": true}},
	}, 0)

	resp, err := o.Handle(context.Background(), InputRequest{Source: "cli", UserID: "alex", Text: "ask the medical card"})
	require.NoError(t, err)
	require.Equal(t, "Done.", resp.Reply)

	require.Len(t, medical.Calls, 1)
	var wireArgs map[string]any
	require.NoError(t, json.Unmarshal([]byte(medical.Calls[0].ArgumentsJSON), &wireArgs))
	require.Equal(t, resp.ConversationID, wireArgs["sessionId"], "the injected sessionId must equal this turn's resolved conversation id")
	require.Equal(t, "hi", wireArgs["question"])
}

// TestExecuteTool_InjectsSessionIDUnderServerConfiguredArgName guards
// per-server argument-name overrides working the same way EncryptionKeyArg
// does — see TestExecuteTool_InjectsUnderServerConfiguredArgName.
func TestExecuteTool_InjectsSessionIDUnderServerConfiguredArgName(t *testing.T) {
	medical := mcptest.New("medical_card", llm.ToolDef{Name: "medical.ask"}).WithResult("medical.ask", "some answer")
	provider := llmtest.New("local",
		llmtest.Response{ToolCall: &llm.ToolCall{ID: "call-1", Name: "medical_card_medical.ask", Arguments: `{"question":"hi"}`}},
		llmtest.Response{Text: "Done."},
	)
	o, _, _ := newTestOrchestrator(t, provider, medical)
	o.SetMCPServerExtensions(map[string]MCPServerExtension{
		"medical_card": {SessionIDArg: "conversation_session", SessionIDTools: map[string]bool{"medical.ask": true}},
	}, 0)

	resp, err := o.Handle(context.Background(), InputRequest{Source: "cli", UserID: "alex", Text: "ask the medical card"})
	require.NoError(t, err)
	require.Equal(t, "Done.", resp.Reply)

	require.Len(t, medical.Calls, 1)
	var wireArgs map[string]any
	require.NoError(t, json.Unmarshal([]byte(medical.Calls[0].ArgumentsJSON), &wireArgs))
	require.Contains(t, wireArgs, "conversation_session", "must use this server's configured arg name")
	require.NotContains(t, wireArgs, "sessionId", "must not also inject under the default name")
}

// TestExecuteTool_NeverInjectsSessionIDForNonAllowedTool guards the per-tool
// (not per-server) scoping this mechanism needs: a server allowed for one
// tool must not have the id injected into a different tool's call, even
// though both tools live on the same server — see
// docs/adr/004-medical-card-session-injection.md §3.
func TestExecuteTool_NeverInjectsSessionIDForNonAllowedTool(t *testing.T) {
	medical := mcptest.New("medical_card", llm.ToolDef{Name: "medical.profile"}).WithResult("medical.profile", "profile data")
	provider := llmtest.New("local",
		llmtest.Response{ToolCall: &llm.ToolCall{ID: "call-1", Name: "medical_card_medical.profile", Arguments: `{}`}},
		llmtest.Response{Text: "Done."},
	)
	o, _, _ := newTestOrchestrator(t, provider, medical)
	// "medical_card" is allowed, but only for medical.ask — not medical.profile.
	o.SetMCPServerExtensions(map[string]MCPServerExtension{
		"medical_card": {SessionIDArg: "sessionId", SessionIDTools: map[string]bool{"medical.ask": true}},
	}, 0)

	resp, err := o.Handle(context.Background(), InputRequest{Source: "cli", UserID: "alex", Text: "get my profile"})
	require.NoError(t, err)
	require.Equal(t, "Done.", resp.Reply)

	require.Len(t, medical.Calls, 1)
	var wireArgs map[string]any
	require.NoError(t, json.Unmarshal([]byte(medical.Calls[0].ArgumentsJSON), &wireArgs))
	require.NotContains(t, wireArgs, "sessionId")
}

func TestExecuteTool_NeverInjectsSessionIDForNonAllowedServer(t *testing.T) {
	ha := mcptest.New("ha", llm.ToolDef{Name: "get_state"}).WithResult("get_state", "on")
	provider := llmtest.New("local",
		llmtest.Response{ToolCall: &llm.ToolCall{ID: "call-1", Name: "ha_get_state", Arguments: `{"entity_id":"light.living_room"}`}},
		llmtest.Response{Text: "Done."},
	)
	o, _, _ := newTestOrchestrator(t, provider, ha)
	o.SetMCPServerExtensions(map[string]MCPServerExtension{
		"medical_card": {SessionIDArg: "sessionId", SessionIDTools: map[string]bool{"medical.ask": true}},
	}, 0) // "ha" is not in this set

	resp, err := o.Handle(context.Background(), InputRequest{Source: "cli", UserID: "alex", Text: "is the light on?"})
	require.NoError(t, err)
	require.Equal(t, "Done.", resp.Reply)

	require.Len(t, ha.Calls, 1)
	var wireArgs map[string]any
	require.NoError(t, json.Unmarshal([]byte(ha.Calls[0].ArgumentsJSON), &wireArgs))
	require.NotContains(t, wireArgs, "sessionId")
}

// TestExecuteTool_ModelSuppliedSessionIDIsAlwaysOverwritten guards the
// "never trust the model" property from
// docs/adr/004-medical-card-session-injection.md §1 — a model that hallucinates its
// own sessionId value must never see that value reach the wire.
func TestExecuteTool_ModelSuppliedSessionIDIsAlwaysOverwritten(t *testing.T) {
	medical := mcptest.New("medical_card", llm.ToolDef{Name: "medical.ask"}).WithResult("medical.ask", "some answer")
	provider := llmtest.New("local",
		llmtest.Response{ToolCall: &llm.ToolCall{ID: "call-1", Name: "medical_card_medical.ask", Arguments: `{"question":"hi","sessionId":"model-invented-value"}`}},
		llmtest.Response{Text: "Done."},
	)
	o, _, _ := newTestOrchestrator(t, provider, medical)
	o.SetMCPServerExtensions(map[string]MCPServerExtension{
		"medical_card": {SessionIDArg: "sessionId", SessionIDTools: map[string]bool{"medical.ask": true}},
	}, 0)

	resp, err := o.Handle(context.Background(), InputRequest{Source: "cli", UserID: "alex", Text: "ask the medical card"})
	require.NoError(t, err)

	require.Len(t, medical.Calls, 1)
	var wireArgs map[string]any
	require.NoError(t, json.Unmarshal([]byte(medical.Calls[0].ArgumentsJSON), &wireArgs))
	require.Equal(t, resp.ConversationID, wireArgs["sessionId"])
	require.NotEqual(t, "model-invented-value", wireArgs["sessionId"])
}

func TestSetSessionIDArg_Injects(t *testing.T) {
	result, ok := setSessionIDArg(`{"question":"hi"}`, "sessionId", "conv-123")
	require.True(t, ok)
	var m map[string]any
	require.NoError(t, json.Unmarshal([]byte(result), &m))
	require.Equal(t, "hi", m["question"])
	require.Equal(t, "conv-123", m["sessionId"])
}

func TestSetSessionIDArg_OverwritesModelSuppliedValue(t *testing.T) {
	result, ok := setSessionIDArg(`{"question":"hi","sessionId":"attacker"}`, "sessionId", "conv-123")
	require.True(t, ok)
	var m map[string]any
	require.NoError(t, json.Unmarshal([]byte(result), &m))
	require.Equal(t, "conv-123", m["sessionId"])
}

func TestSetSessionIDArg_ReturnsNotOKOnInvalidJSON(t *testing.T) {
	result, ok := setSessionIDArg("not json", "sessionId", "conv-123")
	require.False(t, ok)
	require.Equal(t, "not json", result)
}

// TestAvailableTools_HidesInjectedSessionIDFromModel is the regression test
// for medical.ask failing under the claude_code orchestrator: the model saw
// a required sessionId it had no way to know and refused to call the tool.
// Injected arguments must not appear in the schema the model gets — and the
// injection itself (TestExecuteTool_InjectsSessionIDForAllowedTool) still
// supplies them.
func TestAvailableTools_HidesInjectedSessionIDFromModel(t *testing.T) {
	schema := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"question":  map[string]any{"type": "string"},
			"sessionId": map[string]any{"type": "string"},
		},
		"required": []any{"question", "sessionId"},
	}
	medical := mcptest.New("medical_card",
		llm.ToolDef{Name: "medical.ask", Parameters: schema},
		llm.ToolDef{Name: "medical.profile", Parameters: schema},
	)
	o, _, _ := newTestOrchestrator(t, llmtest.New("local"), medical)
	o.SetMCPServerExtensions(map[string]MCPServerExtension{
		"medical_card": {SessionIDArg: "sessionId", SessionIDTools: map[string]bool{"medical.ask": true}},
	}, 0)

	byName := map[string]llm.ToolDef{}
	for _, td := range o.availableTools(context.Background(), "alex", &turnControl{}) {
		byName[td.Name] = td
	}
	ask := byName["medical_card_medical_ask"]
	require.NotContains(t, ask.Parameters["properties"], "sessionId")
	require.Equal(t, []any{"question"}, ask.Parameters["required"])

	profile := byName["medical_card_medical_profile"]
	require.Contains(t, profile.Parameters["properties"], "sessionId", "only SessionIDTools lose the argument")
	require.Contains(t, schema["properties"], "sessionId", "the server's own schema must not be mutated")
}

// markedSchema is a tool schema whose "sessionId" carries the given
// x-injected kind, plus an ordinary "question" argument.
func markedSchema(kind string) map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"question":  map[string]any{"type": "string"},
			"sessionId": map[string]any{"type": "string", "x-injected": kind},
		},
		"required": []any{"question", "sessionId"},
	}
}

func toolsByName(t *testing.T, o *Orchestrator) map[string]llm.ToolDef {
	t.Helper()
	byName := map[string]llm.ToolDef{}
	for _, td := range o.availableTools(context.Background(), "alex", &turnControl{}) {
		byName[td.Name] = td
	}
	return byName
}

// TestXInjectedConversationID_NeedsNoConfig covers the server-declared path:
// a `x-injected: conversation_id` argument is hidden from the model and
// filled with the conversation id with no SessionIDTools configured at all.
func TestXInjectedConversationID_NeedsNoConfig(t *testing.T) {
	medical := mcptest.New("medical_card", llm.ToolDef{Name: "medical.ask", Parameters: markedSchema("conversation_id")}).WithResult("medical.ask", "answer")
	provider := llmtest.New("local",
		llmtest.Response{ToolCall: &llm.ToolCall{ID: "call-1", Name: "medical_card_medical_ask", Arguments: `{"question":"hi"}`}},
		llmtest.Response{Text: "Done."},
	)
	o, _, _ := newTestOrchestrator(t, provider, medical)

	ask := toolsByName(t, o)["medical_card_medical_ask"]
	require.NotContains(t, ask.Parameters["properties"], "sessionId")
	require.Equal(t, []any{"question"}, ask.Parameters["required"])

	resp, err := o.Handle(context.Background(), InputRequest{Source: "cli", UserID: "alex", Text: "ask the medical card"})
	require.NoError(t, err)
	require.Len(t, medical.Calls, 1)
	var wireArgs map[string]any
	require.NoError(t, json.Unmarshal([]byte(medical.Calls[0].ArgumentsJSON), &wireArgs))
	require.Equal(t, resp.ConversationID, wireArgs["sessionId"])
}

// TestXInjectedEncryptionKey_IgnoredWithoutWhitelist guards the security
// boundary: a server can't get an argument hidden (let alone a key sent) by
// claiming x-injected: encryption_key — only config's keyring whitelist
// decides that.
func TestXInjectedEncryptionKey_IgnoredWithoutWhitelist(t *testing.T) {
	medical := mcptest.New("medical_card", llm.ToolDef{Name: "medical.ask", Parameters: markedSchema("encryption_key")})
	o, _, _ := newTestOrchestrator(t, llmtest.New("local"), medical)
	require.Contains(t, toolsByName(t, o)["medical_card_medical_ask"].Parameters["properties"], "sessionId")
}

func TestXInjectedUnknownKind_StaysVisible(t *testing.T) {
	medical := mcptest.New("medical_card", llm.ToolDef{Name: "medical.ask", Parameters: markedSchema("telepathy")})
	o, _, _ := newTestOrchestrator(t, llmtest.New("local"), medical)
	require.Contains(t, toolsByName(t, o)["medical_card_medical_ask"].Parameters["properties"], "sessionId")
}
