// Package extsign signs and checks extension zips.
//
// A zip may carry signature.json at its root: the developer's Ed25519
// signature over the package digest, and optionally a marketplace statement,
// signed by a marketplace key, that makes it Verified. The digest covers
// every entry except signature.json, so nothing can be added to or changed in
// a signed zip.
package extsign

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
)

// SignatureFile is the name of the signature at the zip root.
const SignatureFile = "signature.json"

// Trust levels. Only a trusted marketplace statement gives Verified;
// everything else is Sideloaded (shown as "Custom").
const (
	TierVerified   = "verified"
	TierSideloaded = "sideloaded"
)

// Tiers lists every trust level, most trusted first.
var Tiers = []string{TierVerified, TierSideloaded}

// Levels of statements signed before Verified was the only one. A statement
// with tierOfficial verifies as Verified, one with tierCommunity as
// Sideloaded; Result.Marketplace still says the store signed it.
const (
	tierOfficial  = "official"
	tierCommunity = "community"
)

// The prefixes keep a developer signature from passing as a marketplace one
// and the other way round.
const (
	developerPrefix   = "openloc-extension-v1\n"
	marketplacePrefix = "openloc-marketplace-v1\n"
)

// Signature is signature.json.
type Signature struct {
	Developer   DeveloperSig    `json:"developer"`
	Marketplace *MarketplaceSig `json:"marketplace,omitempty"`
}

// DeveloperSig is the developer's signature over the package digest.
type DeveloperSig struct {
	PublicKey string `json:"public_key"`
	Signature string `json:"signature"`
}

// MarketplaceSig is a marketplace's signature over a Statement.
type MarketplaceSig struct {
	KeyID string `json:"key_id"`
	// Statement is the base64 of the statement JSON exactly as signed.
	Statement string `json:"statement"`
	Signature string `json:"signature"`
}

// Statement is what the marketplace vouches for. A server that does not know
// a field skips it: the signature covers the statement's bytes as signed.
type Statement struct {
	ExtID        string `json:"ext_id"`
	Version      string `json:"version"`
	Tier         string `json:"tier"`
	Digest       string `json:"digest"`
	DeveloperKey string `json:"developer_key"`
	// Preinstalled marks an integration that OpenLoc's image holds and
	// installs for the whole server.
	Preinstalled bool `json:"preinstalled,omitempty"`
	// DeveloperName is the developer's legal name.
	DeveloperName string `json:"developer_name,omitempty"`
	// Listing is the integration's Store listing when the marketplace
	// signed: what a server shows when it cannot ask the marketplace. A
	// server older than this field skips it.
	Listing *Listing `json:"listing,omitempty"`
}

// Listing is how the marketplace presents an integration.
type Listing struct {
	Name        string `json:"name"`
	Summary     string `json:"summary,omitempty"`
	Description string `json:"description,omitempty"`
	// Icon is the logo, a square PNG; base64 in the JSON.
	Icon []byte `json:"icon,omitempty"`
}

// Digest is the hex SHA-256 over one line per entry except signature.json,
// sorted by name: "<hex sha256 of content>  <name>\n".
func Digest(files map[string][]byte) (string, error) {
	names := make([]string, 0, len(files))
	for name := range files {
		if name == SignatureFile {
			continue
		}
		if name == "" || strings.ContainsAny(name, "\n\r") {
			return "", fmt.Errorf("the zip has an entry with an invalid name")
		}
		names = append(names, name)
	}
	sort.Strings(names)
	h := sha256.New()
	for _, name := range names {
		sum := sha256.Sum256(files[name])
		fmt.Fprintf(h, "%s  %s\n", hex.EncodeToString(sum[:]), name)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Sign returns the developer signature for a package digest.
func Sign(digest string, key ed25519.PrivateKey) Signature {
	pub := key.Public().(ed25519.PublicKey)
	return Signature{Developer: DeveloperSig{
		PublicKey: encode(pub),
		Signature: encode(ed25519.Sign(key, []byte(developerPrefix+digest))),
	}}
}

// Countersign adds the marketplace statement to a developer signature. st
// gives the id, the version, the mark, the developer's name and the listing;
// the tier is Verified, and the digest and developer key are taken from the
// signature, so they cannot disagree.
func Countersign(sig *Signature, digest string, st Statement, keyID string, key ed25519.PrivateKey) error {
	if keyID == "" {
		return fmt.Errorf("key id is required")
	}
	st.Tier, st.Digest, st.DeveloperKey = TierVerified, digest, sig.Developer.PublicKey
	stmt, err := json.Marshal(st)
	if err != nil {
		return err
	}
	sig.Marketplace = &MarketplaceSig{
		KeyID:     keyID,
		Statement: encode(stmt),
		Signature: encode(ed25519.Sign(key, append([]byte(marketplacePrefix), stmt...))),
	}
	return nil
}

// Result is what a checked signature proves.
type Result struct {
	// DeveloperKey is the base64 developer public key; empty when unsigned.
	DeveloperKey string
	Tier         string
	// Marketplace is true when a trusted marketplace key signed the
	// statement, also one of an old level that verifies as Sideloaded.
	Marketplace bool
	// Preinstalled, DeveloperName and Listing are the statement's.
	Preinstalled  bool
	DeveloperName string
	Listing       *Listing
}

// ErrInvalid is a signature that is present but does not check out.
var ErrInvalid = errors.New("invalid signature")

func invalid(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, a...))
}

// Verify checks raw signature.json against the package. raw nil means the
// zip is unsigned: Sideloaded, no developer key. A marketplace statement
// signed by a key not in trusted is ignored (Sideloaded); one signed by a
// trusted key must match the package exactly.
func Verify(raw []byte, digest, extID, version string, trusted map[string]ed25519.PublicKey) (Result, error) {
	if raw == nil {
		return Result{Tier: TierSideloaded}, nil
	}
	var sig Signature
	if err := json.Unmarshal(raw, &sig); err != nil {
		return Result{}, invalid("%s is not valid JSON", SignatureFile)
	}
	devKey, err := publicKey(sig.Developer.PublicKey)
	if err != nil {
		return Result{}, invalid("the developer public key is not an Ed25519 key")
	}
	devSig, err := decode(sig.Developer.Signature)
	if err != nil || !ed25519.Verify(devKey, []byte(developerPrefix+digest), devSig) {
		return Result{}, invalid("the developer signature does not match the zip")
	}
	res := Result{DeveloperKey: sig.Developer.PublicKey, Tier: TierSideloaded}
	m := sig.Marketplace
	if m == nil {
		return res, nil
	}
	mpKey, ok := trusted[m.KeyID]
	if !ok {
		return res, nil
	}
	stmt, err := decode(m.Statement)
	if err != nil {
		return Result{}, invalid("the marketplace statement is not base64")
	}
	mpSig, err := decode(m.Signature)
	if err != nil || !ed25519.Verify(mpKey, append([]byte(marketplacePrefix), stmt...), mpSig) {
		return Result{}, invalid("the marketplace signature does not match")
	}
	var st Statement
	if err := json.Unmarshal(stmt, &st); err != nil {
		return Result{}, invalid("the marketplace statement is not valid JSON")
	}
	switch {
	case st.Digest != digest:
		return Result{}, invalid("the marketplace statement is for other contents")
	case st.ExtID != extID || st.Version != version:
		return Result{}, invalid("the marketplace statement is for %s %s, not %s %s", st.ExtID, st.Version, extID, version)
	case st.DeveloperKey != sig.Developer.PublicKey:
		return Result{}, invalid("the marketplace statement names another developer key")
	}
	switch st.Tier {
	case TierVerified, tierOfficial:
		res.Tier = TierVerified
	case tierCommunity:
	default:
		return Result{}, invalid("the marketplace statement names an unknown trust level")
	}
	res.Marketplace, res.Preinstalled, res.DeveloperName, res.Listing = true, st.Preinstalled, st.DeveloperName, st.Listing
	return res, nil
}

// ParseTrustedKeys reads "<key_id>:<base64 public key>" pairs, comma-separated.
func ParseTrustedKeys(s string) (map[string]ed25519.PublicKey, error) {
	out := map[string]ed25519.PublicKey{}
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		id, b64, ok := strings.Cut(part, ":")
		id = strings.TrimSpace(id)
		if !ok || id == "" {
			return nil, fmt.Errorf("trusted key %q is not <key_id>:<base64 key>", part)
		}
		key, err := publicKey(strings.TrimSpace(b64))
		if err != nil {
			return nil, fmt.Errorf("trusted key %q: %w", id, err)
		}
		if _, dup := out[id]; dup {
			return nil, fmt.Errorf("trusted key id %q appears twice", id)
		}
		out[id] = key
	}
	return out, nil
}

// Fingerprint is a short, stable name for a base64 public key: the first 16
// hex characters of its SHA-256.
func Fingerprint(publicKey string) string {
	if publicKey == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(publicKey))
	return hex.EncodeToString(sum[:8])
}

func publicKey(s string) (ed25519.PublicKey, error) {
	b, err := decode(s)
	if err != nil || len(b) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("not a base64 Ed25519 public key")
	}
	return ed25519.PublicKey(b), nil
}

func encode(b []byte) string { return base64.StdEncoding.EncodeToString(b) }

func decode(s string) ([]byte, error) { return base64.StdEncoding.DecodeString(s) }
