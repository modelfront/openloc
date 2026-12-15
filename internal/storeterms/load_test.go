package storeterms

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"openloc/internal/extension"
)

const termsJSON = `{"version":"2026-12-01","markdown":"# Store Terms"}`

// writeDir writes a lock whose store-terms line pins version and sum, and
// the terms file with content (none when content is empty).
func writeDir(t *testing.T, version, sum, content string) string {
	t.Helper()
	dir := t.TempDir()
	pin := &extension.TermsPin{Version: version, SHA256: sum}
	if err := os.WriteFile(filepath.Join(dir, extension.LockFile), extension.FormatLockFile(extension.Lock{Terms: pin}), 0o644); err != nil {
		t.Fatal(err)
	}
	if content != "" {
		if err := os.WriteFile(filepath.Join(dir, pin.FileName()), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func sum(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

// The text shown is the one the lock pins, byte for byte.
func TestLoad(t *testing.T) {
	got, err := Load(writeDir(t, "2026-12-01", sum(termsJSON), termsJSON))
	if err != nil || got == nil || got.Version != "2026-12-01" || got.Markdown != "# Store Terms" {
		t.Fatalf("Load = %+v, %v", got, err)
	}

	for name, c := range map[string]struct{ version, sum, content, want string }{
		"missing file":  {"2026-12-01", sum(termsJSON), "", "no such file"},
		"changed file":  {"2026-12-01", sum(termsJSON), strings.Replace(termsJSON, "Store", "Shop", 1), "SHA-256"},
		"other version": {"2027-01-01", sum(termsJSON), termsJSON, "carries version"},
		"no text":       {"1", sum(`{"version":"1","markdown":" "}`), `{"version":"1","markdown":" "}`, "required"},
	} {
		if _, err := Load(writeDir(t, c.version, c.sum, c.content)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: Load error = %v, want it to mention %q", name, err, c.want)
		}
	}
}

// No store-terms line, or no lock at all: no terms, so no step.
func TestLoad_NoTerms(t *testing.T) {
	dir := t.TempDir()
	if got, err := Load(dir); got != nil || err != nil {
		t.Fatalf("Load without a lock = %+v, %v", got, err)
	}
	if err := os.WriteFile(filepath.Join(dir, extension.LockFile), extension.FormatLock(nil), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := Load(dir); got != nil || err != nil {
		t.Fatalf("Load with an empty lock = %+v, %v", got, err)
	}
}
