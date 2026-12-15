// Command extsign signs OpenLoc extension zips.
//
//	extsign keygen -out dev.key
//	extsign sign -key dev.key -o signed.zip extension.zip
//	extsign countersign -key marketplace.key -key-id <id> [-preinstalled] [-developer-name <name>] -o listed.zip signed.zip
//	extsign verify [-trusted "<id>:<base64 key>,..."] extension.zip
//
// A key file holds the base64 Ed25519 private key; keygen prints the public
// key. countersign is the marketplace's step: it needs a zip the developer
// signed.
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"openloc/pkg/extsdk"
	"openloc/pkg/extsign"
)

// Sizes match the server's upload limits, so a zip that signs here also
// unpacks there.
var limits = extsign.Limits{PerFile: 64 << 20, Total: 96 << 20}

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "extsign:", err)
		os.Exit(1)
	}
}

func run(args []string, out io.Writer) error {
	if len(args) == 0 {
		return errors.New("usage: extsign keygen|sign|countersign|verify [flags]")
	}
	switch args[0] {
	case "keygen":
		return keygen(args[1:], out)
	case "sign":
		return sign(args[1:], out)
	case "countersign":
		return countersign(args[1:], out)
	case "verify":
		return verify(args[1:], out)
	}
	return fmt.Errorf("unknown command %q", args[0])
}

func keygen(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("keygen", flag.ContinueOnError)
	path := fs.String("out", "", "file for the private key (created, mode 0600)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *path == "" {
		return errors.New("keygen: -out is required")
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(*path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintln(f, base64.StdEncoding.EncodeToString(priv)); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "public key: %s\n", base64.StdEncoding.EncodeToString(pub))
	return err
}

func sign(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("sign", flag.ContinueOnError)
	keyPath := fs.String("key", "", "developer private key file")
	outPath := fs.String("o", "", "signed zip to write")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *keyPath == "" || *outPath == "" || fs.NArg() != 1 {
		return errors.New("usage: extsign sign -key dev.key -o signed.zip extension.zip")
	}
	key, err := readKey(*keyPath)
	if err != nil {
		return err
	}
	files, digest, err := load(fs.Arg(0))
	if err != nil {
		return err
	}
	return write(*outPath, files, extsign.Sign(digest, key), out)
}

func countersign(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("countersign", flag.ContinueOnError)
	keyPath := fs.String("key", "", "marketplace private key file")
	keyID := fs.String("key-id", "", "id of the marketplace key, as servers list it in EXTENSION_TRUSTED_KEYS")
	preinstalled := fs.Bool("preinstalled", false, "mark the integration as pre-installed")
	developerName := fs.String("developer-name", "", "the developer's legal name")
	outPath := fs.String("o", "", "counter-signed zip to write")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *keyPath == "" || *keyID == "" || *outPath == "" || fs.NArg() != 1 {
		return errors.New("usage: extsign countersign -key mp.key -key-id <id> [-preinstalled] [-developer-name <name>] -o out.zip signed.zip")
	}
	key, err := readKey(*keyPath)
	if err != nil {
		return err
	}
	files, digest, err := load(fs.Arg(0))
	if err != nil {
		return err
	}
	sig, err := extsign.ReadSignature(files)
	if err != nil {
		return err
	}
	if sig == nil {
		return errors.New("the zip is not signed by its developer; run extsign sign first")
	}
	m, err := manifest(files)
	if err != nil {
		return err
	}
	// The developer signature must hold before the marketplace vouches for it.
	if _, err := extsign.Verify(files[extsign.SignatureFile], digest, m.ID, m.Version, nil); err != nil {
		return err
	}
	if err := extsign.Countersign(sig, digest, extsign.Statement{
		ExtID: m.ID, Version: m.Version, Preinstalled: *preinstalled, DeveloperName: *developerName,
	}, *keyID, key); err != nil {
		return err
	}
	return write(*outPath, files, *sig, out)
}

func verify(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("verify", flag.ContinueOnError)
	trustedFlag := fs.String("trusted", "", "trusted marketplace keys, <id>:<base64 key>, comma-separated")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errors.New("usage: extsign verify [-trusted ...] extension.zip")
	}
	trusted, err := extsign.ParseTrustedKeys(*trustedFlag)
	if err != nil {
		return err
	}
	files, digest, err := load(fs.Arg(0))
	if err != nil {
		return err
	}
	m, err := manifest(files)
	if err != nil {
		return err
	}
	res, err := extsign.Verify(files[extsign.SignatureFile], digest, m.ID, m.Version, trusted)
	if err != nil {
		return err
	}
	dev := "unsigned"
	if res.DeveloperKey != "" {
		dev = extsign.Fingerprint(res.DeveloperKey)
	}
	_, err = fmt.Fprintf(out, "%s %s: %s, developer key %s\n", m.ID, m.Version, res.Tier, dev)
	return err
}

func load(path string) (map[string][]byte, string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, "", err
	}
	files, err := extsign.ReadFiles(data, limits)
	if err != nil {
		return nil, "", err
	}
	digest, err := extsign.Digest(files)
	if err != nil {
		return nil, "", err
	}
	return files, digest, nil
}

func manifest(files map[string][]byte) (extsdk.Manifest, error) {
	var m extsdk.Manifest
	raw, ok := files["manifest.json"]
	if !ok {
		return m, errors.New("manifest.json is missing from the zip root")
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		return m, fmt.Errorf("manifest.json: %w", err)
	}
	if m.ID == "" || m.Version == "" {
		return m, errors.New("manifest.json needs an id and a version")
	}
	return m, nil
}

func write(path string, files map[string][]byte, sig extsign.Signature, out io.Writer) error {
	data, err := extsign.WriteZip(files, sig)
	if err != nil {
		return err
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "wrote %s\n", path)
	return err
}

func readKey(path string) (ed25519.PrivateKey, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
	if err != nil || len(b) != ed25519.PrivateKeySize {
		return nil, fmt.Errorf("%s is not a base64 Ed25519 private key", path)
	}
	return ed25519.PrivateKey(b), nil
}
