package ai

import (
	"errors"
	"fmt"
	"testing"

	"openloc/internal/extension"
)

// Only the vendor refusing the key counts as a rejection, and the reason
// shows a provider's error code only when it is a plain slug: free text can
// quote the request or the account.
func TestKeyRejection(t *testing.T) {
	cases := []struct {
		name     string
		err      error
		rejected bool
		reason   string
	}{
		{"auth with a code", &ProviderError{Status: 401, Kind: ProviderErrAuth, Code: "invalid_api_key"}, true,
			"The provider rejected this key (error 401, invalid_api_key). Check the key, or remove it and add a new one."},
		{"auth with free text in the code", &ProviderError{Status: 403, Kind: ProviderErrAuth, Code: "org acme-corp is suspended"}, true,
			"The provider rejected this key (error 403). Check the key, or remove it and add a new one."},
		{"wrapped auth", fmt.Errorf("batch 2: %w", &ProviderError{Status: 401, Kind: ProviderErrAuth}), true,
			"The provider rejected this key (error 401). Check the key, or remove it and add a new one."},
		{"model list 401", &callFailure{status: 401, msg: "invalid API key (status 401)"}, true,
			"The provider rejected this key (error 401). Check the key, or remove it and add a new one."},
		{"extension vendor 403", &extension.CallError{Msg: "forbidden", VendorStatus: 403}, true,
			"The provider rejected this key (error 403). Check the key, or remove it and add a new one."},
		{"extension retry unanswered", &extension.CallError{Msg: "timeout", VendorStatus: 401, VendorUnreachable: true}, false, ""},
		{"no credit", &ProviderError{Status: 429, Kind: ProviderErrQuota}, false, ""},
		{"rate limit", &callFailure{status: 429}, false, ""},
		{"outage", &ProviderError{Status: 503, Kind: ProviderErrProvider}, false, ""},
		{"transport", &callFailure{transport: true}, false, ""},
		{"plain error", errors.New("boom"), false, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reason, rejected := KeyRejection(tc.err)
			if rejected != tc.rejected || reason != tc.reason {
				t.Errorf("KeyRejection = (%q, %v), want (%q, %v)", reason, rejected, tc.reason, tc.rejected)
			}
		})
	}
}
