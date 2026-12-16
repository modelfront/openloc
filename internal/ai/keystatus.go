package ai

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"time"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/logging"
)

// KeyUse names the stored key a provider call was made with. Ciphertext is
// the key as loaded: a key replaced while the call ran keeps its own status.
// A zero TokenID (a key the server supplies, or none) records nothing.
type KeyUse struct {
	TenantID   int64
	TokenID    int64
	Ciphertext string
}

// keyStatusWriteTimeout bounds one status write: a single-row update.
const keyStatusWriteTimeout = 5 * time.Second

// KeyStatusWriter is the part of db.Querier that records a key's status.
type KeyStatusWriter interface {
	MarkVendorTokenRejected(ctx context.Context, arg db.MarkVendorTokenRejectedParams) error
	ClearVendorTokenRejected(ctx context.Context, arg db.ClearVendorTokenRejectedParams) error
}

// NoteKeyResult records what a provider call said about the key it used: a
// 401/403 marks the key rejected, which Integrations shows; a call that
// passed clears that mark. Any other failure says nothing about the key and
// changes nothing. A failed write is logged and never fails the call.
func NoteKeyResult(ctx context.Context, q KeyStatusWriter, use KeyUse, callErr error) {
	if q == nil || use.TokenID == 0 {
		return
	}
	// Detached so a cancelled call still records its outcome, and bounded so
	// a slow database never holds up the call that reported it.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), keyStatusWriteTimeout)
	defer cancel()
	var err error
	if callErr == nil {
		err = q.ClearVendorTokenRejected(ctx, db.ClearVendorTokenRejectedParams{
			ID: use.TokenID, TenantID: use.TenantID, ApiKeyEncrypted: use.Ciphertext,
		})
	} else if reason, rejected := KeyRejection(callErr); rejected {
		err = q.MarkVendorTokenRejected(ctx, db.MarkVendorTokenRejectedParams{
			ID: use.TokenID, TenantID: use.TenantID, ApiKeyEncrypted: use.Ciphertext, Reason: reason,
		})
	}
	if err != nil {
		logging.Warn(ctx, err, "recording a key's status failed", "ai-key-status-write-failed",
			logging.TenantID(use.TenantID), logging.Debugf("token_id", use.TokenID))
	}
}

// providerCode is what a provider's error code must look like to be shown:
// a short machine slug such as "invalid_api_key". Anything else may be free
// text from the response, which is never shown.
var providerCode = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)

// KeyRejection reports whether err is the provider refusing the key (401 or
// 403), with the client-safe reason Integrations shows next to it.
func KeyRejection(err error) (reason string, rejected bool) {
	var pe *ProviderError
	if errors.As(err, &pe) && pe.Kind == ProviderErrAuth {
		return rejectionReason(pe.Status, pe.Code), true
	}
	// An integration reports the vendor's last status. One that got no answer
	// after it is an outage, whatever an earlier answer said.
	if f, ok := asCallFailure(err); ok && !f.transport && f.keyRejected() {
		return rejectionReason(f.status, ""), true
	}
	return "", false
}

func authStatus(status int) bool {
	return status == http.StatusUnauthorized || status == http.StatusForbidden
}

func rejectionReason(status int, code string) string {
	reason := "The provider rejected this key"
	switch {
	case status != 0 && providerCode.MatchString(code):
		reason += fmt.Sprintf(" (error %d, %s)", status, code)
	case status != 0:
		reason += fmt.Sprintf(" (error %d)", status)
	}
	return reason + ". Check the key, or remove it and add a new one."
}
