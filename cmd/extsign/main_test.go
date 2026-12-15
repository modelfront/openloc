package main

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func runOK(t *testing.T, args ...string) string {
	t.Helper()
	var out bytes.Buffer
	if err := run(args, &out); err != nil {
		t.Fatalf("extsign %s: %v", strings.Join(args, " "), err)
	}
	return out.String()
}

// keygen → sign → countersign → verify, the way a developer and the
// marketplace use the tool.
func TestRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := func(n string) string { return filepath.Join(dir, n) }
	plain, err := writePlain(map[string][]byte{
		"manifest.json":  []byte(`{"id":"acme","version":"1.2.0"}`),
		"extension.wasm": []byte("\x00asm\x01\x00\x00\x00"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path("ext.zip"), plain, 0o644); err != nil {
		t.Fatal(err)
	}

	runOK(t, "keygen", "-out", path("dev.key"))
	mpOut := runOK(t, "keygen", "-out", path("mp.key"))
	mpPub := strings.TrimSpace(strings.TrimPrefix(mpOut, "public key:"))

	if got := runOK(t, "verify", path("ext.zip")); !strings.Contains(got, "sideloaded, developer key unsigned") {
		t.Fatalf("unsigned verify = %q", got)
	}
	runOK(t, "sign", "-key", path("dev.key"), "-o", path("signed.zip"), path("ext.zip"))
	runOK(t, "countersign", "-key", path("mp.key"), "-key-id", "mp1", "-preinstalled", "-o", path("listed.zip"), path("signed.zip"))

	if got := runOK(t, "verify", "-trusted", "mp1:"+mpPub, path("listed.zip")); !strings.Contains(got, "acme 1.2.0: verified") {
		t.Fatalf("trusted verify = %q", got)
	}
	if got := runOK(t, "verify", path("listed.zip")); !strings.Contains(got, ": sideloaded") {
		t.Fatalf("untrusted verify = %q", got)
	}
	var out bytes.Buffer
	if err := run([]string{"countersign", "-key", path("mp.key"), "-key-id", "mp1", "-preinstalled", "-o", path("x.zip"), path("ext.zip")}, &out); err == nil {
		t.Fatal("countersigning an unsigned zip succeeded")
	}
}

// writePlain writes a zip with exactly files, no signature.json.
func writePlain(files map[string][]byte) ([]byte, error) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			return nil, err
		}
		if _, err := w.Write(body); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
