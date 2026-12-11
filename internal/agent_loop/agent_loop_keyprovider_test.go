package agentloop

import (
	"context"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	llm "github.com/archer-developer/miranda-llm"
	"github.com/archer-developer/miranda-llm/llmtest"
	"github.com/archer-developer/miranda/internal/auth"
	"github.com/archer-developer/miranda/internal/mcp/mcptest"
)

// stubKeyProvider answers every Get with err and counts the calls.
type stubKeyProvider struct {
	err   error
	calls atomic.Int32
}

func (s *stubKeyProvider) Get(context.Context, string) ([]byte, error) {
	s.calls.Add(1)
	return nil, s.err
}

// An unreachable auth service must fail an encrypted tool call outright,
// never dispatch it without the key (extraction plan §4.4). The local
// KeyProvider never returns such an error; Plan C's remote one can.
func TestExecuteTool_KeyServiceUnavailableFailsTheCall(t *testing.T) {
	for _, keyErr := range []error{auth.ErrUnavailable, auth.Wrap(auth.ErrInternal, nil)} {
		diary := mcptest.New("diary", llm.ToolDef{Name: "add_entry"}).WithResult("add_entry", "ok")
		provider := llmtest.New("local",
			llmtest.Response{ToolCall: &llm.ToolCall{ID: "call-1", Name: "diary_add_entry", Arguments: `{"text":"hello"}`}},
			llmtest.Response{Text: "Не получилось."},
		)
		o, _, _ := newTestOrchestrator(t, provider, diary)
		o.SetKeyProvider(&stubKeyProvider{err: keyErr})
		o.SetMCPServerExtensions(map[string]MCPServerExtension{"diary": {EncryptionKeyArg: "encryption_key"}}, 0)

		resp, err := o.Handle(context.Background(), InputRequest{Source: "cli", UserID: "alex", Text: "add a diary entry"})
		require.NoError(t, err, "the turn itself goes on")
		require.Equal(t, "Не получилось.", resp.Reply)

		require.Empty(t, diary.Calls, "never dispatched without the key")
		require.Len(t, provider.Requests, 2)
		last := provider.Requests[1].Messages
		require.Equal(t, llm.RoleTool, last[len(last)-1].Role)
		require.Equal(t, "error: сервис авторизации недоступен", last[len(last)-1].Content)
	}
}

func TestExecuteTool_KeyLockedProceedsWithoutKey(t *testing.T) {
	diary := mcptest.New("diary", llm.ToolDef{Name: "add_entry"}).WithResult("add_entry", "ok")
	provider := llmtest.New("local",
		llmtest.Response{ToolCall: &llm.ToolCall{ID: "call-1", Name: "diary_add_entry", Arguments: `{"text":"hello","encryption_key":"model-supplied"}`}},
		llmtest.Response{Text: "Done."},
	)
	o, _, _ := newTestOrchestrator(t, provider, diary)
	o.SetKeyProvider(&stubKeyProvider{err: auth.ErrKeyLocked})
	o.SetMCPServerExtensions(map[string]MCPServerExtension{"diary": {EncryptionKeyArg: "encryption_key"}}, 0)

	_, err := o.Handle(context.Background(), InputRequest{Source: "cli", UserID: "alex", Text: "add a diary entry"})
	require.NoError(t, err)

	require.Len(t, diary.Calls, 1)
	require.NotContains(t, diary.Calls[0].ArgumentsJSON, "encryption_key", "a model-supplied key is still stripped")
}

// Only whitelisted servers ask for a key, so an auth outage never touches
// any other tool.
func TestExecuteTool_NonWhitelistedCallNeverAsksForAKey(t *testing.T) {
	ha := mcptest.New("ha", llm.ToolDef{Name: "get_state"}).WithResult("get_state", "on")
	provider := llmtest.New("local",
		llmtest.Response{ToolCall: &llm.ToolCall{ID: "call-1", Name: "ha_get_state", Arguments: `{"entity_id":"light.x"}`}},
		llmtest.Response{Text: "On."},
	)
	o, _, _ := newTestOrchestrator(t, provider, ha)
	keys := &stubKeyProvider{err: auth.ErrUnavailable}
	o.SetKeyProvider(keys)
	o.SetMCPServerExtensions(map[string]MCPServerExtension{"diary": {EncryptionKeyArg: "encryption_key"}}, 0)

	_, err := o.Handle(context.Background(), InputRequest{Source: "cli", UserID: "alex", Text: "is the light on?"})
	require.NoError(t, err)

	require.Len(t, ha.Calls, 1)
	require.Zero(t, keys.calls.Load())
}
