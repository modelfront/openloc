package extension

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"openloc/pkg/storeapi"
)

// LockFile is the name of the pin file, at the repository root and in the
// image's folder of pre-installed integrations.
const LockFile = "integrations.lock"

// lockHeader opens every lock file, also an empty one.
const lockHeader = `# integrations.lock: the pre-installed integrations the image holds and
# every server installs. One line per integration:
#   <id> <version> <SHA-256 of the signed zip>
# and, with them, one line for the Store Terms the image ships:
#   store-terms <version> <SHA-256 of store-terms-<version>.json>
# Written by ` + "`server integrations lock`" + ` from the Store's list;
# do not edit it by hand.
`

// termsLockID starts the Store Terms line, so no integration in a lock may
// have this id.
const termsLockID = "store-terms"

// Lock is a whole lock file: the integrations, and the Store Terms when the
// image ships them.
type Lock struct {
	Entries []LockEntry
	Terms   *TermsPin
}

// TermsPin is the lock's Store Terms line: the version of the terms and the
// SHA-256 of the file that holds them (storeapi.Terms as JSON, exactly as
// the Store serves it).
type TermsPin struct {
	Version string
	SHA256  string
}

// FileName is the terms file in the folder of pre-installed integrations.
func (p TermsPin) FileName() string { return termsLockID + "-" + p.Version + ".json" }

// termsVersionPattern keeps the version usable in a file name.
var termsVersionPattern = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z._-]{0,63}$`)

func (p TermsPin) validate() error {
	if !termsVersionPattern.MatchString(p.Version) {
		return fmt.Errorf("store terms: version %q is not a plain version", p.Version)
	}
	if !sha256Pattern.MatchString(p.SHA256) {
		return fmt.Errorf("store terms: %q is not a lowercase hex SHA-256", p.SHA256)
	}
	return nil
}

// LockEntry is one line of the lock.
type LockEntry struct {
	ID      string
	Version string
	SHA256  string
}

// ZipName is the entry's file name in the folder of pre-installed
// integrations.
func (e LockEntry) ZipName() string { return e.ID + "-" + e.Version + ".zip" }

var sha256Pattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

func (e LockEntry) validate() error {
	if !idPattern.MatchString(e.ID) {
		return fmt.Errorf("id %q is not a valid integration id", e.ID)
	}
	if _, ok := parseSemver(e.Version); !ok {
		return fmt.Errorf("%s: version %q is not a semantic version", e.ID, e.Version)
	}
	if !sha256Pattern.MatchString(e.SHA256) {
		return fmt.Errorf("%s: %q is not a lowercase hex SHA-256", e.ID, e.SHA256)
	}
	return nil
}

// ParseLock reads a lock file's integrations.
func ParseLock(r io.Reader) ([]LockEntry, error) {
	l, err := ParseLockFile(r)
	return l.Entries, err
}

// ParseLockFile reads a lock file. Blank lines and lines starting with # are
// skipped; an id may appear once, and so may the Store Terms line.
func ParseLockFile(r io.Reader) (Lock, error) {
	var out Lock
	seen := map[string]bool{}
	sc := bufio.NewScanner(r)
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Fields(line)
		if len(f) != 3 {
			return Lock{}, fmt.Errorf("%s line %d: want <id> <version> <sha256>", LockFile, n)
		}
		if seen[f[0]] {
			return Lock{}, fmt.Errorf("%s line %d: %s is listed twice", LockFile, n, f[0])
		}
		seen[f[0]] = true
		if f[0] == termsLockID {
			p := TermsPin{Version: f[1], SHA256: f[2]}
			if err := p.validate(); err != nil {
				return Lock{}, fmt.Errorf("%s line %d: %w", LockFile, n, err)
			}
			out.Terms = &p
			continue
		}
		e := LockEntry{ID: f[0], Version: f[1], SHA256: f[2]}
		if err := e.validate(); err != nil {
			return Lock{}, fmt.Errorf("%s line %d: %w", LockFile, n, err)
		}
		out.Entries = append(out.Entries, e)
	}
	if err := sc.Err(); err != nil {
		return Lock{}, fmt.Errorf("read %s: %w", LockFile, err)
	}
	return out, nil
}

// ReadLock reads the integrations of dir's lock. A missing folder or lock
// pins nothing.
func ReadLock(dir string) ([]LockEntry, error) {
	l, err := ReadLockFile(dir)
	return l.Entries, err
}

// ReadLockFile reads dir's lock. A missing folder or lock pins nothing.
func ReadLockFile(dir string) (Lock, error) {
	if dir == "" {
		return Lock{}, nil
	}
	f, err := os.Open(filepath.Join(dir, LockFile))
	if errors.Is(err, os.ErrNotExist) {
		return Lock{}, nil
	}
	if err != nil {
		return Lock{}, err
	}
	defer f.Close()
	return ParseLockFile(f)
}

// FormatLock writes a lock file of integrations only, sorted by id.
func FormatLock(entries []LockEntry) []byte { return FormatLockFile(Lock{Entries: entries}) }

// FormatLockFile writes a lock file, sorted by id, the Store Terms line last.
func FormatLockFile(l Lock) []byte {
	sorted := slices.Clone(l.Entries)
	slices.SortFunc(sorted, func(a, b LockEntry) int { return strings.Compare(a.ID, b.ID) })
	var b bytes.Buffer
	b.WriteString(lockHeader)
	for _, e := range sorted {
		fmt.Fprintf(&b, "%s %s %s\n", e.ID, e.Version, e.SHA256)
	}
	if l.Terms != nil {
		fmt.Fprintf(&b, "%s %s %s\n", termsLockID, l.Terms.Version, l.Terms.SHA256)
	}
	return b.Bytes()
}

// maxPreinstalledList caps the store's answer.
const maxPreinstalledList = 1 << 20

// FetchLock asks the store's keyless list of pre-installed integrations and
// returns it as lock entries. storeURL is https, or http on localhost for
// tests.
func FetchLock(ctx context.Context, client *http.Client, storeURL string) ([]LockEntry, error) {
	raw, err := storeGet(ctx, client, storeURL, storeapi.PathPreinstalled, maxPreinstalledList)
	if err != nil {
		return nil, err
	}
	var list storeapi.PreinstalledList
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, fmt.Errorf("read the Store's list: %w", err)
	}
	out := make([]LockEntry, 0, len(list.Integrations))
	seen := map[string]bool{}
	for _, p := range list.Integrations {
		e := LockEntry{ID: p.ID, Version: p.Version, SHA256: strings.ToLower(p.SHA256)}
		if e.ID == termsLockID {
			return nil, fmt.Errorf("the Store's list names an integration %s, the lock's word for the Store Terms", termsLockID)
		}
		if err := e.validate(); err != nil {
			return nil, fmt.Errorf("the Store's list: %w", err)
		}
		if seen[e.ID] {
			return nil, fmt.Errorf("the Store's list names %s twice", e.ID)
		}
		seen[e.ID] = true
		out = append(out, e)
	}
	return out, nil
}

// maxTermsBytes caps the Store Terms file.
const maxTermsBytes = 1 << 20

// FetchTermsPin asks the store's keyless Store Terms and returns their lock
// line, the version they carry and the SHA-256 of the answer's bytes, with
// those bytes: the file, named TermsPin.FileName, the image ships.
func FetchTermsPin(ctx context.Context, client *http.Client, storeURL string) (TermsPin, []byte, error) {
	raw, err := storeGet(ctx, client, storeURL, storeapi.PathTerms, maxTermsBytes)
	if err != nil {
		return TermsPin{}, nil, err
	}
	t, err := DecodeTerms(raw)
	if err != nil {
		return TermsPin{}, nil, fmt.Errorf("the Store's terms: %w", err)
	}
	sum := sha256.Sum256(raw)
	p := TermsPin{Version: t.Version, SHA256: hex.EncodeToString(sum[:])}
	if err := p.validate(); err != nil {
		return TermsPin{}, nil, fmt.Errorf("the Store's terms: %w", err)
	}
	return p, raw, nil
}

// DecodeTerms reads a Store Terms file; both fields must be set.
func DecodeTerms(raw []byte) (storeapi.Terms, error) {
	var t storeapi.Terms
	if err := json.Unmarshal(raw, &t); err != nil {
		return storeapi.Terms{}, fmt.Errorf("decode: %w", err)
	}
	if strings.TrimSpace(t.Version) == "" || strings.TrimSpace(t.Markdown) == "" {
		return storeapi.Terms{}, errors.New("version and text are both required")
	}
	return t, nil
}

// storeGet reads one keyless path of the store, at most limit bytes.
// storeURL is https, or http on localhost for tests.
func storeGet(ctx context.Context, client *http.Client, storeURL, path string, limit int64) ([]byte, error) {
	u, err := url.Parse(storeURL)
	if err != nil || u.Host == "" || !(u.Scheme == "https" || u.Scheme == "http" && isLocalHost(u.Hostname())) {
		return nil, fmt.Errorf("the Store URL must be an https:// origin")
	}
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(storeURL, "/")+path, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("ask the Store: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the Store answered %s for %s", resp.Status, path)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("read the Store's answer: %w", err)
	}
	if int64(len(raw)) > limit {
		return nil, fmt.Errorf("the Store's answer for %s is larger than %d bytes", path, limit)
	}
	return raw, nil
}

func isLocalHost(h string) bool { return h == "localhost" || h == "127.0.0.1" || h == "::1" }

// semver is a parsed MAJOR.MINOR.PATCH[-PRERELEASE][+BUILD].
type semver struct {
	core [3]uint64
	pre  []string
}

var semverPattern = regexp.MustCompile(`^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(?:-([0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*))?(?:\+[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?$`)

func parseSemver(v string) (semver, bool) {
	m := semverPattern.FindStringSubmatch(v)
	if m == nil {
		return semver{}, false
	}
	var s semver
	for i := range 3 {
		n, err := strconv.ParseUint(m[i+1], 10, 64)
		if err != nil {
			return semver{}, false
		}
		s.core[i] = n
	}
	if m[4] != "" {
		s.pre = strings.Split(m[4], ".")
	}
	return s, true
}

// compareVersions orders two semantic versions as semver.org does; a
// version that does not parse sorts below every one that does.
func compareVersions(a, b string) int {
	va, okA := parseSemver(a)
	vb, okB := parseSemver(b)
	switch {
	case !okA && !okB:
		return strings.Compare(a, b)
	case !okA:
		return -1
	case !okB:
		return 1
	}
	if c := slices.Compare(va.core[:], vb.core[:]); c != 0 {
		return c
	}
	// A release is newer than any of its pre-releases.
	switch {
	case len(va.pre) == 0 && len(vb.pre) == 0:
		return 0
	case len(va.pre) == 0:
		return 1
	case len(vb.pre) == 0:
		return -1
	}
	for i := 0; i < len(va.pre) && i < len(vb.pre); i++ {
		if c := comparePreIdent(va.pre[i], vb.pre[i]); c != 0 {
			return c
		}
	}
	return len(va.pre) - len(vb.pre)
}

// comparePreIdent compares numeric identifiers as numbers, below
// alphanumeric ones, which compare as text.
func comparePreIdent(a, b string) int {
	na, errA := strconv.ParseUint(a, 10, 64)
	nb, errB := strconv.ParseUint(b, 10, 64)
	switch {
	case errA == nil && errB == nil:
		if na == nb {
			return 0
		}
		if na < nb {
			return -1
		}
		return 1
	case errA == nil:
		return -1
	case errB == nil:
		return 1
	}
	return strings.Compare(a, b)
}
