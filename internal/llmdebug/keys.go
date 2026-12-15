package llmdebug

// Object keys and call ids.
//
// A key is <prefix>/t/<tenant>/<unix-ms>-<batch>-<calls>-<host>.ndjson:
//
//   - One folder per organization, so an org's page lists and reads only its
//     own objects. Folder 0 holds the calls made outside any organization.
//   - The unix-ms is zero-padded to 13 digits and comes first, so name order
//     is time order across pods.
//   - <calls> is how many entries the object holds, so the reader and the
//     prune count calls without opening objects.
//   - <host> is the writing pod. Pods share the bucket, and a put replaces a
//     whole object, so two pods must never mint the same key.
//
// Each object also gets an empty marker <prefix>/feed/<unix-ms>-<batch>-
// <tenant>-<calls>-<host>, batch and tenant zero-padded to 20 digits, which
// names it: the cross-org feed lists the
// markers, in time order, instead of every org's folder, and the prune keeps
// markers for the newest calls only.
//
// A call id is the object key below the prefix plus the call's line in the
// object, base64url-encoded. It stays valid until the prune deletes the object.

import (
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// tenantsDir is the folder below the prefix that holds one folder per org;
// feedDir holds the markers of the cross-org feed.
const (
	tenantsDir = "t"
	feedDir    = "feed"
)

// object is a key Store wrote, parsed.
type object struct {
	key    string
	tenant int64
	ms     int64
	batch  uint64
	calls  int
	host   string
}

// tenantPrefix is the folder of one org's objects.
func tenantPrefix(prefix string, tenantID int64) string {
	return fmt.Sprintf("%s/%s/%d/", prefix, tenantsDir, tenantID)
}

// allTenantsPrefix is the folder of every org's objects.
func allTenantsPrefix(prefix string) string {
	return prefix + "/" + tenantsDir + "/"
}

// feedPrefix is the folder of the cross-org feed's markers.
func feedPrefix(prefix string) string {
	return prefix + "/" + feedDir + "/"
}

func objectKey(prefix string, tenantID int64, at time.Time, batch uint64, calls int, host string) string {
	return keyOf(prefix, tenantID, at.UnixMilli(), batch, calls, strings.ReplaceAll(host, "/", "_"))
}

func keyOf(prefix string, tenantID, ms int64, batch uint64, calls int, host string) string {
	return fmt.Sprintf("%s%013d-%d-%d-%s.ndjson", tenantPrefix(prefix, tenantID), ms, batch, calls, host)
}

// feedKey is the marker of o in the cross-org feed. The batch comes before the
// tenant and both are zero-padded, so one pod's markers of one millisecond
// sort in the order it wrote them. Markers of different pods in one
// millisecond, like those of a pod with a slower clock, can land behind a
// reader's cursor; its relist picks them up.
func feedKey(prefix string, o object) string {
	return fmt.Sprintf("%s%013d-%020d-%020d-%d-%s", feedPrefix(prefix), o.ms, o.batch, o.tenant, o.calls, o.host)
}

// parseFeedKey reads a marker and returns the object it names.
func parseFeedKey(prefix, key string) (object, bool) {
	name, ok := strings.CutPrefix(key, feedPrefix(prefix))
	if !ok || strings.Contains(name, "/") {
		return object{}, false
	}
	parts := strings.SplitN(name, "-", 5)
	if len(parts) != 5 || len(parts[0]) != 13 {
		return object{}, false
	}
	batch, err := strconv.ParseUint(parts[1], 10, 64)
	if err != nil {
		return object{}, false
	}
	tenant, err := strconv.ParseInt(parts[2], 10, 64)
	if err != nil || tenant < 0 {
		return object{}, false
	}
	// The object's own key checks every part the same way parseKey does.
	ms, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return object{}, false
	}
	calls, err := strconv.Atoi(parts[3])
	if err != nil {
		return object{}, false
	}
	return parseKey(prefix, keyOf(prefix, tenant, ms, batch, calls, parts[4]))
}

// parseKey reads a key Store wrote. Any other key is not ours: false.
func parseKey(prefix, key string) (object, bool) {
	rest, ok := strings.CutPrefix(key, allTenantsPrefix(prefix))
	if !ok {
		return object{}, false
	}
	tenantPart, name, ok := strings.Cut(rest, "/")
	if !ok || strings.Contains(name, "/") {
		return object{}, false
	}
	tenant, err := strconv.ParseInt(tenantPart, 10, 64)
	if err != nil || tenant < 0 || strconv.FormatInt(tenant, 10) != tenantPart {
		return object{}, false
	}
	name, ok = strings.CutSuffix(name, ".ndjson")
	if !ok {
		return object{}, false
	}
	parts := strings.SplitN(name, "-", 4)
	if len(parts) != 4 || len(parts[0]) != 13 || parts[3] == "" {
		return object{}, false
	}
	ms, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return object{}, false
	}
	batch, err := strconv.ParseUint(parts[1], 10, 64)
	if err != nil {
		return object{}, false
	}
	calls, err := strconv.Atoi(parts[2])
	if err != nil || calls <= 0 {
		return object{}, false
	}
	return object{key: key, tenant: tenant, ms: ms, batch: batch, calls: calls, host: parts[3]}, true
}

// callID names line (0-based, counting non-empty lines) of the object.
func callID(prefix string, o object, line int) string {
	rel := strings.TrimPrefix(o.key, prefix+"/")
	return base64.RawURLEncoding.EncodeToString([]byte(rel + "#" + strconv.Itoa(line)))
}

// parseCallID reverses callID. Only a key Store could have written comes
// back, so an id can never point the reader at another object.
func parseCallID(prefix, id string) (object, int, bool) {
	raw, err := base64.RawURLEncoding.DecodeString(id)
	if err != nil {
		return object{}, 0, false
	}
	rel, lineStr, ok := strings.Cut(string(raw), "#")
	if !ok {
		return object{}, 0, false
	}
	line, err := strconv.Atoi(lineStr)
	if err != nil || line < 0 {
		return object{}, 0, false
	}
	o, ok := parseKey(prefix, prefix+"/"+rel)
	if !ok || line >= o.calls {
		return object{}, 0, false
	}
	return o, line, true
}
