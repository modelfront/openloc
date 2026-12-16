package ai

import (
	"context"
	"fmt"
	"net/url"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/extension"
	"openloc/internal/notification"
)

// KeyLimitWarnQuerier is what KeyLimitWarner reads.
type KeyLimitWarnQuerier interface {
	GetVendorToken(ctx context.Context, arg db.GetVendorTokenParams) (db.GetVendorTokenRow, error)
	ListTenantAdminIDs(ctx context.Context, tenantID int64) ([]int64, error)
}

// Bells rings the bell of many users for one bell-only event.
type Bells interface {
	SendBells(ctx context.Context, e notification.Event, recipients []int64) error
}

// KeyLimitWarner tells an organization's owners and admins, on their bell,
// that one of its AI keys reached a level of its monthly token limit. It
// implements aiusage.Warner.
type KeyLimitWarner struct {
	q     KeyLimitWarnQuerier
	bells Bells
}

func NewKeyLimitWarner(q KeyLimitWarnQuerier, bells Bells) *KeyLimitWarner {
	return &KeyLimitWarner{q: q, bells: bells}
}

func (w *KeyLimitWarner) WarnKeyLimit(ctx context.Context, tenantID, tokenID int64, model string, level int, limit int64) error {
	tok, err := w.q.GetVendorToken(ctx, db.GetVendorTokenParams{ID: tokenID, TenantID: tenantID})
	if err != nil {
		return fmt.Errorf("load the key: %w", err)
	}
	admins, err := w.q.ListTenantAdminIDs(ctx, tenantID)
	if err != nil {
		return fmt.Errorf("load the owners and admins: %w", err)
	}
	e := notification.Event{
		Type: notification.EventAIKeyLimit, TenantID: tenantID,
		KeyTokenID: tokenID, KeyName: tok.Name, KeyVendor: DisplayName(tok.Provider), KeyModel: model,
		LimitLevel: level, Limit: limit,
		LinkPath: KeyIntegrationPath(tok.Provider, tok.Purpose),
	}
	if err := w.bells.SendBells(ctx, e, admins); err != nil {
		return fmt.Errorf("ring the bells: %w", err)
	}
	return nil
}

// KeyIntegrationPath is the Integrations page that lists a key: the
// provider's page, or its Assistant page for an assistant key.
func KeyIntegrationPath(provider, purpose string) string {
	id := provider
	if ext, ok := extension.IDFromProvider(provider); ok {
		id = ext
	}
	if purpose == PurposeAssistant {
		id += "-assistant"
	}
	return "/integrations/" + url.PathEscape(id)
}
