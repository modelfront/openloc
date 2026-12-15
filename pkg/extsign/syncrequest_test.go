package extsign

import (
	"crypto/ed25519"
	"errors"
	"net/http"
	"testing"
	"time"
)

// A sync request checks only when a trusted key signed it for this host,
// within SyncSkew of the server's clock.
func TestVerifySyncRequest(t *testing.T) {
	pub, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	other, _, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	trusted := map[string]ed25519.PublicKey{"store1": pub}
	at := time.Unix(1700000000, 0)
	signed := func() http.Header {
		h := http.Header{}
		SignSyncRequest(h, "openloc.example", at, "store1", key)
		return h
	}
	for _, c := range []struct {
		name    string
		h       func() http.Header
		host    string
		now     time.Time
		trusted map[string]ed25519.PublicKey
		ok      bool
	}{
		{"signed", signed, "openloc.example", at, trusted, true},
		{"a little late", signed, "openloc.example", at.Add(SyncSkew), trusted, true},
		{"a little early", signed, "openloc.example", at.Add(-SyncSkew), trusted, true},
		{"too old", signed, "openloc.example", at.Add(SyncSkew + time.Second), trusted, false},
		{"from the future", signed, "openloc.example", at.Add(-SyncSkew - time.Second), trusted, false},
		{"another host", signed, "other.example", at, trusted, false},
		{"unsigned", func() http.Header { return http.Header{} }, "openloc.example", at, trusted, false},
		{"another key under the id", signed, "openloc.example", at, map[string]ed25519.PublicKey{"store1": other}, false},
		{"time changed", func() http.Header {
			h := signed()
			h.Set(SyncTimeHeader, "1700000001")
			return h
		}, "openloc.example", at, trusted, false},
	} {
		err := VerifySyncRequest(c.h(), c.host, c.now, c.trusted)
		if (err == nil) != c.ok || (err != nil && !errors.Is(err, ErrInvalid)) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}
