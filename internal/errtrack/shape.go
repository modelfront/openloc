package errtrack

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"
)

var (
	quotedRe = regexp.MustCompile(`"[^"]*"|'[^']*'`)
	parenRe  = regexp.MustCompile(`\([^()]*\)`)
	uuidRe   = regexp.MustCompile(`(?i)\b[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\b`)
	tokenRe  = regexp.MustCompile(`[^\s:,;=\[\]()"']+`)
)

// errorShape is the error text with the values that change from one
// occurrence of the same bug to the next taken out: quoted and parenthesised
// values (file names, keys, a database row's values), UUIDs, and every word
// that holds a digit, a path or host separator, a language pair arrow, or a
// capital letter after its first character (sizes, indexes, ids, paths, host
// names, vendor request ids, line numbers that move with each deploy).
func errorShape(text string) string {
	s := quotedRe.ReplaceAllString(text, `""`)
	s = parenRe.ReplaceAllString(s, "()")
	s = uuidRe.ReplaceAllString(s, "#")
	s = tokenRe.ReplaceAllStringFunc(s, func(w string) string {
		if isValueWord(w) {
			return "#"
		}
		return w
	})
	return strings.ToLower(s)
}

func isValueWord(w string) bool {
	if strings.ContainsAny(w, "0123456789/\\@→") || strings.Contains(strings.Trim(w, "."), ".") {
		return true
	}
	hasLower, innerUpper := false, false
	for i, r := range w {
		hasLower = hasLower || unicode.IsLower(r)
		innerUpper = innerUpper || (i > 0 && unicode.IsUpper(r))
	}
	return hasLower && innerUpper
}

// errorShapeHash keeps the fingerprint short: the first 8 hex characters of
// the shape's SHA-256, or "" for an empty text.
func errorShapeHash(text string) string {
	if strings.TrimSpace(text) == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(errorShape(text)))
	return hex.EncodeToString(sum[:4])
}

// A value the shape cannot recognise would open a fault, and send an alert,
// on every occurrence. So a group (one task or route of one tenant) adds at
// most maxNewShapesPerWindow new shapes a day per replica; its other new
// errors share the group's "other" fault. Shapes it already knows keep their
// faults and use none of that room, so recurring errors never hide a new one.
//
// Memory is bounded: a group remembers its maxKnownShapes most recently seen
// shapes, and a shape counts as new again only after that many newer ones.
// At the group cap the map resets.
const (
	maxNewShapesPerWindow = 3
	shapeWindow           = 24 * time.Hour
	shapeOther            = "other"
	maxKnownShapes        = 320
	maxTrackedGroups      = 4096
)

type shapeTracker struct {
	mu     sync.Mutex
	groups map[string]*shapeSet
	now    func() time.Time // injectable for tests
}

type shapeSet struct {
	start time.Time            // the current window
	added int                  // new shapes added in the current window
	known map[string]time.Time // shape → last seen
}

var defaultShapes = &shapeTracker{groups: make(map[string]*shapeSet), now: time.Now}

func (t *shapeTracker) reset() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.groups = make(map[string]*shapeSet)
}

// admit returns shape when the group knows it, or has room for a new shape
// in the current window, and shapeOther otherwise.
func (t *shapeTracker) admit(group, shape string) string {
	if shape == "" {
		return shape
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	now := t.now()
	set, ok := t.groups[group]
	if !ok {
		if len(t.groups) >= maxTrackedGroups {
			t.groups = make(map[string]*shapeSet)
		}
		set = &shapeSet{start: now, known: make(map[string]time.Time)}
		t.groups[group] = set
	}
	if _, known := set.known[shape]; known {
		set.known[shape] = now
		return shape
	}
	if now.Sub(set.start) >= shapeWindow {
		set.start, set.added = now, 0
	}
	if set.added >= maxNewShapesPerWindow {
		return shapeOther
	}
	if len(set.known) >= maxKnownShapes {
		delete(set.known, oldestKey(set.known))
	}
	set.added++
	set.known[shape] = now
	return shape
}

func oldestKey(m map[string]time.Time) string {
	var key string
	var at time.Time
	for k, t := range m {
		if key == "" || t.Before(at) {
			key, at = k, t
		}
	}
	return key
}
