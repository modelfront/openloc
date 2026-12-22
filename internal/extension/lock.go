package extension

import (
	"bufio"
	"bytes"
	"context"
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
# Written by ` + "`server integrations lock`" + ` from the Store's list;
# do not edit it by hand.
`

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

// ParseLock reads a lock file. Blank lines and lines starting with # are
// skipped; an id may appear once.
func ParseLock(r io.Reader) ([]LockEntry, error) {
	var out []LockEntry
	seen := map[string]bool{}
	sc := bufio.NewScanner(r)
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Fields(line)
		if len(f) != 3 {
			return nil, fmt.Errorf("%s line %d: want <id> <version> <sha256>", LockFile, n)
		}
		if seen[f[0]] {
			return nil, fmt.Errorf("%s line %d: %s is listed twice", LockFile, n, f[0])
		}
		seen[f[0]] = true
		e := LockEntry{ID: f[0], Version: f[1], SHA256: f[2]}
		if err := e.validate(); err != nil {
			return nil, fmt.Errorf("%s line %d: %w", LockFile, n, err)
		}
		out = append(out, e)
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("read %s: %w", LockFile, err)
	}
	return out, nil
}

// ReadLock reads dir's lock. A missing folder or lock pins nothing.
func ReadLock(dir string) ([]LockEntry, error) {
	if dir == "" {
		return nil, nil
	}
	f, err := os.Open(filepath.Join(dir, LockFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return ParseLock(f)
}

// FormatLock writes a lock file, sorted by id.
func FormatLock(entries []LockEntry) []byte {
	sorted := slices.Clone(entries)
	slices.SortFunc(sorted, func(a, b LockEntry) int { return strings.Compare(a.ID, b.ID) })
	var b bytes.Buffer
	b.WriteString(lockHeader)
	for _, e := range sorted {
		fmt.Fprintf(&b, "%s %s %s\n", e.ID, e.Version, e.SHA256)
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
