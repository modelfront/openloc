package chat_test

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/trialcredit"
)

func (f *chatFixture) ready(t *testing.T, user db.User, tenantID int64) bool {
	t.Helper()
	rec := f.do(t, "GET", "/api/chat/ready", "", user, tenantID)
	if rec.Code != http.StatusOK {
		t.Fatalf("ready: %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Data struct {
			AssistantReady bool `json:"assistant_ready"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out.Data.AssistantReady
}

func TestIntegrationChatReady_OwnKey(t *testing.T) {
	f := newChatFixture(t, nil)
	if !f.ready(t, f.ownerA, f.tenantA.ID) {
		t.Fatal("tenant A holds an assistant key: want ready")
	}
	if f.ready(t, f.ownerB, f.tenantB.ID) {
		t.Fatal("tenant A's key must say nothing about tenant B")
	}

	testutil.SeedAIVendorToken(t, f.q, f.tenantB.ID, "openai", "Engines", f.cipher)
	if f.ready(t, f.ownerB, f.tenantB.ID) {
		t.Fatal("an engine key never serves the assistant")
	}

	// A key whose resource lists no model yet is still the organization's key.
	testutil.SeedAIAssistantToken(t, f.q, f.tenantB.ID, "azure", "Azure", f.cipher, "https://acme.openai.azure.com")
	if !f.ready(t, f.ownerB, f.tenantB.ID) {
		t.Fatal("tenant B added an assistant key: want ready")
	}
}

func TestIntegrationChatReady_TrialCredit(t *testing.T) {
	f, svc := creditFixture(t)
	ctx := context.Background()
	testutil.SeedSharedTrial(t, f.q, f.tenantB.ID, 1000)
	if f.ready(t, f.ownerB, f.tenantB.ID) {
		t.Fatal("a credit that is offered but off runs nothing")
	}

	if _, err := svc.SetOn(ctx, f.tenantB.ID, f.ownerB.ID, trialcredit.Assistant, true); err != nil {
		t.Fatal(err)
	}
	if !f.ready(t, f.ownerB, f.tenantB.ID) {
		t.Fatal("the credit is on and unspent: want ready")
	}

	svc.Count(ctx, f.tenantB.ID, trialcredit.Assistant, 10_000_000, 0)
	if f.ready(t, f.ownerB, f.tenantB.ID) {
		t.Fatal("the credit is used up: want not ready")
	}
}

// keyed answers which Assistant providers hold a key, in the order the answer
// lists every Assistant provider.
func (f *chatFixture) keyed(t *testing.T, user db.User, tenantID int64) []string {
	t.Helper()
	rec := f.do(t, "GET", "/api/chat/ready", "", user, tenantID)
	if rec.Code != http.StatusOK {
		t.Fatalf("ready: %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Data struct {
			Providers []struct {
				Provider string `json:"provider"`
				HasKey   bool   `json:"has_key"`
			} `json:"providers"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	var all, keyed []string
	for _, p := range out.Data.Providers {
		all = append(all, p.Provider)
		if p.HasKey {
			keyed = append(keyed, p.Provider)
		}
	}
	if want := []string{"claude", "openai", "azure", "gemini", "langdock"}; !slices.Equal(all, want) {
		t.Fatalf("providers = %v, want every Assistant provider %v", all, want)
	}
	return keyed
}

// The chat offers "Add a key" for each provider with none, so the answer names
// every Assistant provider and says which hold a key, one organization only.
func TestIntegrationChatReady_ProvidersWithKeys(t *testing.T) {
	f := newChatFixture(t, nil)
	if got := f.keyed(t, f.ownerA, f.tenantA.ID); !slices.Equal(got, []string{"claude"}) {
		t.Fatalf("tenant A keyed = %v, want [claude]", got)
	}
	if got := f.keyed(t, f.ownerB, f.tenantB.ID); len(got) != 0 {
		t.Fatalf("tenant B keyed = %v, want none: tenant A's key is not B's", got)
	}

	testutil.SeedAIVendorToken(t, f.q, f.tenantB.ID, "openai", "Engines", f.cipher)
	if got := f.keyed(t, f.ownerB, f.tenantB.ID); len(got) != 0 {
		t.Fatalf("tenant B keyed = %v, want none: an engine key never serves the assistant", got)
	}

	// A key whose resource lists no model yet still counts.
	testutil.SeedAIAssistantToken(t, f.q, f.tenantB.ID, "azure", "Azure", f.cipher, "https://acme.openai.azure.com")
	if got := f.keyed(t, f.ownerB, f.tenantB.ID); !slices.Equal(got, []string{"azure"}) {
		t.Fatalf("tenant B keyed = %v, want [azure]", got)
	}
}
