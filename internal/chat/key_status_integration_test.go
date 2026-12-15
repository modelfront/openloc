package chat_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"openloc/internal/ai"
	"openloc/internal/chat"
)

// assistantKeyRejection reads what Integrations shows for tenant A's
// assistant key: its rejection reason, "" while it works.
func (f *chatFixture) assistantKeyRejection(t *testing.T) string {
	t.Helper()
	toks, err := f.q.ListVendorTokens(context.Background(), f.tenantA.ID)
	if err != nil {
		t.Fatalf("list keys: %v", err)
	}
	for _, tk := range toks {
		if tk.Purpose == ai.PurposeAssistant {
			if !tk.RejectedAt.Valid {
				return ""
			}
			return tk.RejectedReason
		}
	}
	t.Fatal("tenant A has no assistant key")
	return ""
}

// A chat turn the vendor refuses marks the assistant key rejected; the next
// turn that passes clears it.
func TestIntegrationChatRecordsWhatTheVendorSaidAboutTheKey(t *testing.T) {
	f := newChatFixture(t, nil)

	f.llm.err = &ai.ProviderError{Provider: ai.ProviderClaude, Status: 401, Kind: ai.ProviderErrAuth}
	rec := f.do(t, "POST", "/api/chat", `{"message":"hello"}`, f.ownerA, f.tenantA.ID)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	if got := f.assistantKeyRejection(t); !strings.HasPrefix(got, "The provider rejected this key (error 401)") {
		t.Fatalf("after a refused turn, the assistant key reads %q", got)
	}

	f.llm.err = nil
	f.llm.reset([]*chat.Turn{{Text: "Hi.", StopReason: "end_turn"}})
	rec = f.do(t, "POST", "/api/chat", `{"message":"hello again"}`, f.ownerA, f.tenantA.ID)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	if got := f.assistantKeyRejection(t); got != "" {
		t.Errorf("after a turn that passed, the assistant key still reads %q", got)
	}
}
