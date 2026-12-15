package envfile

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func writeTemp(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestSet_ReplacesAssignedKeysAndKeepsEverythingElse(t *testing.T) {
	p := writeTemp(t, "# database\nPOSTGRES_PASSWORD=abc123\n\nGOOGLE_CLIENT_ID=\n# GOOGLE_CLIENT_SECRET=old\nBASE_URL=http://x # the address\n")
	if err := Set(p, map[string]string{"GOOGLE_CLIENT_ID": "id.apps.example.com", "GOOGLE_CLIENT_SECRET": "placeholder-value"}); err != nil {
		t.Fatal(err)
	}
	want := "# database\nPOSTGRES_PASSWORD=abc123\n\nGOOGLE_CLIENT_ID=id.apps.example.com\n# GOOGLE_CLIENT_SECRET=old\nBASE_URL=http://x # the address\n\n# Saved by the setup page\nGOOGLE_CLIENT_SECRET=placeholder-value\n"
	if got := read(t, p); got != want {
		t.Fatalf("file:\n%s\nwant:\n%s", got, want)
	}
}

func TestSet_KeepsCRLFAndQuotesUnsafeValues(t *testing.T) {
	p := writeTemp(t, "A=1\r\nMICROSOFT_CLIENT_SECRET=x\r\n")
	if err := Set(p, map[string]string{"MICROSOFT_CLIENT_SECRET": "a b$c#d"}); err != nil {
		t.Fatal(err)
	}
	if got, want := read(t, p), "A=1\r\nMICROSOFT_CLIENT_SECRET='a b$c#d'\r\n"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if v := Parse([]byte(read(t, p)))["MICROSOFT_CLIENT_SECRET"]; v != "a b$c#d" {
		t.Fatalf("parse back: %q", v)
	}
}

func TestSet_RefusesValuesItCannotHoldAndLeavesTheFile(t *testing.T) {
	p := writeTemp(t, "A=1\n")
	for _, v := range []string{"it's", "two\nlines"} {
		if err := Set(p, map[string]string{"B": v}); !errors.Is(err, ErrValue) {
			t.Fatalf("value %q: expected ErrValue, got %v", v, err)
		}
	}
	if got := read(t, p); got != "A=1\n" {
		t.Fatalf("file changed: %q", got)
	}
}

func TestSet_MissingFileIsAnError(t *testing.T) {
	if err := Set(filepath.Join(t.TempDir(), "none"), map[string]string{"A": "1"}); err == nil {
		t.Fatal("expected an error for a missing file")
	}
}

func TestParse_LastAssignmentWinsAndExportIsRead(t *testing.T) {
	got := Parse([]byte("A=1\nexport A=2\nB=\"q v\"\n#C=3\n"))
	if got["A"] != "2" || got["B"] != "q v" || got["C"] != "" {
		t.Fatalf("got %v", got)
	}
}

// fullDisk is a file whose first write stops partway, as on a full disk.
type fullDisk struct {
	content []byte
	failed  bool
}

func (f *fullDisk) WriteAt(b []byte, off int64) (int, error) {
	if !f.failed {
		f.failed = true
		n := len(b) / 2
		copy(f.content[off:], b[:n])
		return n, errors.New("no space left on device")
	}
	if need := int(off) + len(b); need > len(f.content) {
		f.content = append(f.content, make([]byte, need-len(f.content))...)
	}
	copy(f.content[off:], b)
	return len(b), nil
}

func (f *fullDisk) Truncate(size int64) error { f.content = f.content[:size]; return nil }
func (f *fullDisk) Sync() error               { return nil }

func TestWriteInPlace_AFailedWritePutsTheOldContentBack(t *testing.T) {
	old := []byte("POSTGRES_PASSWORD=db-pass\nJWT_SECRET=jwt\n")
	f := &fullDisk{content: append([]byte(nil), old...)}
	err := writeInPlace(f, old, []byte("POSTGRES_PASSWORD=db-pass\nJWT_SECRET=jwt\nGOOGLE_CLIENT_ID=id\nGOOGLE_CLIENT_SECRET=secret\n"))
	if err == nil {
		t.Fatal("a failed write must be reported")
	}
	if string(f.content) != string(old) {
		t.Fatalf("the old content must be back, got %q", f.content)
	}
}

func TestSet_ShorterContentLeavesNoTail(t *testing.T) {
	p := writeTemp(t, "GOOGLE_CLIENT_ID=a-long-client-id-value\n")
	if err := Set(p, map[string]string{"GOOGLE_CLIENT_ID": "short"}); err != nil {
		t.Fatal(err)
	}
	if got := read(t, p); got != "GOOGLE_CLIENT_ID=short\n" {
		t.Fatalf("got %q", got)
	}
}
