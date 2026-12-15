package extsdk

import "testing"

func TestDecodeError(t *testing.T) {
	e, ok := DecodeError(EncodeError(&Error{Kind: ErrorRateLimit, Message: "slow down", RetryAfterSeconds: 3}))
	if !ok || e.Kind != ErrorRateLimit || e.Message != "slow down" || e.RetryAfterSeconds != 3 {
		t.Fatalf("round trip = %+v, %v", e, ok)
	}
	for _, s := range []string{
		`{"kind":"auth","message":"vendor JSON is not a module error"}`,
		errorPrefix + `{"kind":"other","message":"x"}`,
		errorPrefix + `not json`,
	} {
		if _, ok := DecodeError(s); ok {
			t.Errorf("DecodeError(%q) read a structured error", s)
		}
	}
}
