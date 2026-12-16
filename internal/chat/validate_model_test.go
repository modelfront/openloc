package chat

import (
	"context"
	"errors"
	"testing"

	db "openloc/internal/database/sqlcgen"
)

// failingChatQuerier fails the lookup of the chat key, the way a database
// outage would.
type failingChatQuerier struct{ db.Querier }

func (failingChatQuerier) GetChatVendorToken(context.Context, db.GetChatVendorTokenParams) (db.GetChatVendorTokenRow, error) {
	return db.GetChatVendorTokenRow{}, errors.New("connection reset")
}

// A database failure while checking an Azure model is the server's problem,
// not a bad model: it comes back as an error, never as "not available".
func TestValidateModel_AzureLookupFailureIsAnError(t *testing.T) {
	h := &Handler{q: failingChatQuerier{}}
	if _, _, err := h.validateModel(context.Background(), 1, "azure:prod-gpt5"); err == nil {
		t.Fatal("a failed deployment lookup must be returned as an error")
	}
}

// A key's usage and its list of models name a model without the chat's
// azure: or langdock: prefix.
func TestKeyModel(t *testing.T) {
	for in, want := range map[string]string{
		"azure:prod-gpt5":            "prod-gpt5",
		"langdock:claude-sonnet-4-5": "claude-sonnet-4-5",
		"claude-opus-5-5":            "claude-opus-5-5",
	} {
		if got := keyModel(in); got != want {
			t.Errorf("keyModel(%q) = %q, want %q", in, got, want)
		}
	}
}
