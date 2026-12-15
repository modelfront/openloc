package extsign

import (
	"crypto/ed25519"
	"net/http"
	"strconv"
	"time"
)

// The headers of a signed sync request: the id of the Store's signing key,
// the time it was signed (Unix seconds) and the base64 Ed25519 signature.
// A server that does not check them ignores them.
const (
	SyncKeyIDHeader     = "X-OpenLoc-Store-Key-Id"
	SyncTimeHeader      = "X-OpenLoc-Store-Time"
	SyncSignatureHeader = "X-OpenLoc-Store-Signature"
)

// SyncSkew is how far the time of a sync request may be from the server's
// clock, either way.
const SyncSkew = 5 * time.Minute

// syncRequestPrefix keeps a sync request's signature from passing as any
// other.
const syncRequestPrefix = "openloc-sync-request-v1\n"

// syncRequestMessage is what is signed: the prefix, then the host the
// request goes to and the time, each on its own line.
func syncRequestMessage(host, at string) []byte {
	return []byte(syncRequestPrefix + host + "\n" + at + "\n")
}

// SignSyncRequest sets on h the headers of a sync request to host, signed
// at at with the Store's key.
func SignSyncRequest(h http.Header, host string, at time.Time, keyID string, key ed25519.PrivateKey) {
	t := strconv.FormatInt(at.Unix(), 10)
	h.Set(SyncKeyIDHeader, keyID)
	h.Set(SyncTimeHeader, t)
	h.Set(SyncSignatureHeader, encode(ed25519.Sign(key, syncRequestMessage(host, t))))
}

// VerifySyncRequest checks the headers h of a sync request that came to
// host at now: signed by a trusted key, for this host, within SyncSkew.
// host is the server's own public host[:port], lower case, as in the
// redirect_uri it sends the Store; not the request's Host header, which a
// proxy may change.
func VerifySyncRequest(h http.Header, host string, now time.Time, trusted map[string]ed25519.PublicKey) error {
	key, ok := trusted[h.Get(SyncKeyIDHeader)]
	if !ok {
		return invalid("the sync request is not signed by a trusted key")
	}
	t := h.Get(SyncTimeHeader)
	at, err := strconv.ParseInt(t, 10, 64)
	if err != nil {
		return invalid("the sync request has no valid time")
	}
	if d := now.Sub(time.Unix(at, 0)); d > SyncSkew || d < -SyncSkew {
		return invalid("the sync request is too old or from the future")
	}
	sig, err := decode(h.Get(SyncSignatureHeader))
	if err != nil || !ed25519.Verify(key, syncRequestMessage(host, t), sig) {
		return invalid("the sync request's signature does not match")
	}
	return nil
}
