package extension

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image/png"

	"openloc/pkg/extsdk"
	"openloc/pkg/extsign"
)

const (
	// MaxZipBytes caps an uploaded zip.
	MaxZipBytes = 32 << 20
	// maxWasmBytes caps the unpacked WASM module.
	maxWasmBytes     = 64 << 20
	maxManifestBytes = 64 << 10
	// MaxIconBytes caps the icon PNG.
	MaxIconBytes = 64 << 10
	minIconPx    = 16
	maxIconPx    = 512
)

// unpackLimits caps the whole unpacked zip: the module plus room for the
// manifest, icon and anything else the digest covers.
var unpackLimits = extsign.Limits{PerFile: maxWasmBytes, Total: maxWasmBytes + 32<<20}

// Package is a validated extension zip.
type Package struct {
	Manifest extsdk.Manifest
	Wasm     []byte
	// SHA256 is the hex digest of the WASM module; it keys the compile cache.
	SHA256 string
	// Icon is the manifest's icon PNG, nil when it names none.
	Icon []byte
	// Digest covers every entry but signature.json (extsign.Digest).
	Digest string
	// Signature is the raw signature.json, nil when the zip is unsigned.
	Signature []byte
}

// ReadPackage unpacks and validates an extension zip. It does not check the
// signature; Trust does.
func ReadPackage(data []byte) (Package, error) {
	var p Package
	if len(data) > MaxZipBytes {
		return p, fmt.Errorf("the file is larger than %d MB", MaxZipBytes>>20)
	}
	files, err := extsign.ReadFiles(data, unpackLimits)
	if err != nil {
		return p, err
	}
	raw, ok := files["manifest.json"]
	if !ok {
		return p, fmt.Errorf("manifest.json is missing from the zip root")
	}
	if len(raw) > maxManifestBytes {
		return p, fmt.Errorf("manifest.json is too large")
	}
	if p.Manifest, err = ParseManifest(raw); err != nil {
		return p, err
	}
	if p.Wasm, ok = files[p.Manifest.Entry]; !ok {
		return p, fmt.Errorf("%s is missing from the zip root", p.Manifest.Entry)
	}
	if !bytes.HasPrefix(p.Wasm, []byte("\x00asm")) {
		return p, fmt.Errorf("%s is not a WASM module", p.Manifest.Entry)
	}
	sum := sha256.Sum256(p.Wasm)
	p.SHA256 = hex.EncodeToString(sum[:])
	if p.Manifest.Icon != "" {
		icon, ok := files[p.Manifest.Icon]
		if !ok {
			return p, fmt.Errorf("%s is missing from the zip root", p.Manifest.Icon)
		}
		if p.Icon, err = CheckIcon(p.Manifest.Icon, icon); err != nil {
			return p, err
		}
	}
	if p.Digest, err = extsign.Digest(files); err != nil {
		return p, err
	}
	p.Signature = files[extsign.SignatureFile]
	return p, nil
}

// Trust checks the package's signature against the trusted marketplace keys.
// A signature that is present but wrong is an error, never a lower level.
func (p Package) Trust(trusted map[string]ed25519.PublicKey) (extsign.Result, error) {
	return extsign.Verify(p.Signature, p.Digest, p.Manifest.ID, p.Manifest.Version, trusted)
}

// CheckIcon checks a logo is a square PNG of a sensible size, for the icon in
// a zip and for one given apart from it. name names it in the error. Only
// the header is decoded.
func CheckIcon(name string, b []byte) ([]byte, error) {
	if len(b) > MaxIconBytes {
		return nil, fmt.Errorf("%s must be at most %d KB", name, MaxIconBytes>>10)
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		return nil, fmt.Errorf("%s is not a PNG image", name)
	}
	if cfg.Width != cfg.Height || cfg.Width < minIconPx || cfg.Width > maxIconPx {
		return nil, fmt.Errorf("%s must be square, %d to %d pixels wide", name, minIconPx, maxIconPx)
	}
	return b, nil
}

// load returns the module, for Call.Wasm.
func (p Package) load(context.Context) ([]byte, error) { return p.Wasm, nil }
