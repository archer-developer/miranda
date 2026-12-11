package agentloop

// Characterization test for key injection: Miranda keeps no key cache of its
// own, so a key locked between two turns is never injected again. Plan B
// moves injection behind auth.KeyProvider; this must keep passing (the
// extraction plan's §4.4 forbids a client-side key cache).

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	llm "github.com/archer-developer/miranda-llm"
	"github.com/archer-developer/miranda-llm/llmtest"
	"github.com/archer-developer/miranda/internal/authlocal"
	"github.com/archer-developer/miranda/internal/mcp/mcptest"
)

func TestChar_KeyIsReadAtCallTime(t *testing.T) {
	diary := mcptest.New("diary", llm.ToolDef{Name: "add_entry"}).WithResult("add_entry", "ok")
	provider := llmtest.New("local",
		llmtest.Response{ToolCall: &llm.ToolCall{ID: "call-1", Name: "diary_add_entry", Arguments: `{"text":"one"}`}},
		llmtest.Response{Text: "Done."},
		llmtest.Response{ToolCall: &llm.ToolCall{ID: "call-2", Name: "diary_add_entry", Arguments: `{"text":"two"}`}},
		llmtest.Response{Text: "Done again."},
	)
	o, _, _ := newTestOrchestrator(t, provider, diary)
	svc := newTestKeyringService(t, "alex", []byte("01234567890123456789012345678901"))
	o.SetKeyProvider(authlocal.NewKeyProvider(svc))
	o.SetMCPServerExtensions(map[string]MCPServerExtension{"diary": {EncryptionKeyArg: "encryption_key"}}, 0)

	_, err := o.Handle(context.Background(), InputRequest{Source: "cli", UserID: "alex", Text: "first"})
	require.NoError(t, err)
	svc.Lock("alex")
	_, err = o.Handle(context.Background(), InputRequest{Source: "cli", UserID: "alex", Text: "second"})
	require.NoError(t, err)

	require.Len(t, diary.Calls, 2)
	require.Contains(t, diary.Calls[0].ArgumentsJSON, `"encryption_key"`)
	require.NotContains(t, diary.Calls[1].ArgumentsJSON, `"encryption_key"`, "a locked key is never injected, even mid-conversation")
}
