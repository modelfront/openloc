package extension

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const lockTestSHA = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func TestParseLock(t *testing.T) {
	got, err := ParseLock(strings.NewReader("# pins\n\n  deepl 1.2.0 " + lockTestSHA + "\ngoogle 2.0.0-rc.1 " + lockTestSHA + "\n"))
	if err != nil {
		t.Fatal(err)
	}
	want := []LockEntry{{"deepl", "1.2.0", lockTestSHA}, {"google", "2.0.0-rc.1", lockTestSHA}}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("ParseLock = %v, want %v", got, want)
	}

	for name, in := range map[string]string{
		"two fields":       "deepl 1.2.0\n",
		"four fields":      "deepl 1.2.0 " + lockTestSHA + " x\n",
		"bad id":           "Deepl 1.2.0 " + lockTestSHA + "\n",
		"not semver":       "deepl 1.2 " + lockTestSHA + "\n",
		"uppercase sha":    "deepl 1.2.0 " + strings.ToUpper(lockTestSHA) + "\n",
		"short sha":        "deepl 1.2.0 abc\n",
		"listed twice":     "deepl 1.2.0 " + lockTestSHA + "\ndeepl 1.3.0 " + lockTestSHA + "\n",
		"version with dir": "deepl ../1.2.0 " + lockTestSHA + "\n",
	} {
		if _, err := ParseLock(strings.NewReader(in)); err == nil {
			t.Errorf("%s: ParseLock accepted %q", name, in)
		}
	}
}

// The committed lock is exactly what `server integrations lock` writes.
func TestRepoLockIsFormatted(t *testing.T) {
	raw, err := os.ReadFile("../../" + LockFile)
	if err != nil {
		t.Fatal(err)
	}
	l, err := ParseLockFile(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if got := FormatLockFile(l); !bytes.Equal(got, raw) {
		t.Fatalf("%s is not as FormatLock writes it:\n%s", LockFile, got)
	}
}

func TestFormatLockSortsAndParses(t *testing.T) {
	in := []LockEntry{{"google", "1.0.0", lockTestSHA}, {"deepl", "1.0.0", lockTestSHA}}
	out := FormatLockFile(Lock{Entries: in, Terms: &TermsPin{Version: "2026-12-01", SHA256: lockTestSHA}})
	back, err := ParseLockFile(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	if len(back.Entries) != 2 || back.Entries[0].ID != "deepl" || back.Entries[1].ID != "google" {
		t.Fatalf("FormatLockFile then ParseLockFile = %v, want deepl then google", back.Entries)
	}
	if back.Terms == nil || *back.Terms != (TermsPin{"2026-12-01", lockTestSHA}) {
		t.Fatalf("the Store Terms line came back as %+v", back.Terms)
	}
}

// The Store Terms line sits beside the integrations without being one.
func TestParseLockFile_StoreTerms(t *testing.T) {
	l, err := ParseLockFile(strings.NewReader("deepl 1.2.0 " + lockTestSHA + "\nstore-terms 1.0 " + lockTestSHA + "\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Entries) != 1 || l.Entries[0].ID != "deepl" {
		t.Fatalf("entries = %v, want deepl only", l.Entries)
	}
	if l.Terms == nil || l.Terms.Version != "1.0" || l.Terms.FileName() != "store-terms-1.0.json" {
		t.Fatalf("terms = %+v", l.Terms)
	}
	if entries, err := ParseLock(strings.NewReader("store-terms 1.0 " + lockTestSHA + "\n")); err != nil || len(entries) != 0 {
		t.Fatalf("ParseLock = %v, %v; want no integration", entries, err)
	}

	for name, in := range map[string]string{
		"terms twice":         "store-terms 1.0 " + lockTestSHA + "\nstore-terms 1.1 " + lockTestSHA + "\n",
		"version with slash":  "store-terms ../1.0 " + lockTestSHA + "\n",
		"terms uppercase sha": "store-terms 1.0 " + strings.ToUpper(lockTestSHA) + "\n",
		"terms two fields":    "store-terms 1.0\n",
	} {
		if _, err := ParseLockFile(strings.NewReader(in)); err == nil {
			t.Errorf("%s: ParseLockFile accepted %q", name, in)
		}
	}
}

func TestCompareVersions(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want int
	}{
		{"1.0.0", "1.0.0", 0},
		{"1.0.0+build.2", "1.0.0+build.1", 0},
		{"1.10.0", "1.9.0", 1},
		{"2.0.0", "10.0.0", -1},
		{"1.0.0-rc.1", "1.0.0", -1},
		{"1.0.0-alpha", "1.0.0-alpha.1", -1},
		{"1.0.0-alpha.1", "1.0.0-alpha.beta", -1},
		{"1.0.0-rc.2", "1.0.0-rc.10", -1},
		{"1.0.0-beta", "1.0.0-alpha", 1},
		{"not-a-version", "0.0.1", -1},
	} {
		if got := compareVersions(c.a, c.b); sign(got) != c.want {
			t.Errorf("compareVersions(%q, %q) = %d, want %d", c.a, c.b, got, c.want)
		}
		if got := compareVersions(c.b, c.a); sign(got) != -c.want {
			t.Errorf("compareVersions(%q, %q) = %d, want %d", c.b, c.a, got, -c.want)
		}
	}
}

func sign(n int) int {
	switch {
	case n < 0:
		return -1
	case n > 0:
		return 1
	}
	return 0
}

// Every integration whose source is in the repository is pinned in the
// committed lock, so the image holds it.
func TestRepoLockPinsEveryIntegration(t *testing.T) {
	dirs, err := os.ReadDir("../../integrations")
	if errors.Is(err, os.ErrNotExist) {
		return // the public tree has no integration sources
	}
	if err != nil {
		t.Fatal(err)
	}
	entries, err := ReadLock("../..")
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range dirs {
		if _, err := os.Stat(filepath.Join("../../integrations", d.Name(), "Makefile")); err != nil {
			continue
		}
		if !slices.ContainsFunc(entries, func(e LockEntry) bool { return e.ID == d.Name() }) {
			t.Errorf("integrations/%s is not pinned in %s", d.Name(), LockFile)
		}
	}
}
