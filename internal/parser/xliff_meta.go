package parser

import (
	"encoding/xml"
	"math"
	"strconv"
	"strings"
)

// Readers for the per-segment status a CAT tool writes into a bilingual
// file. Each dialect keeps it in its own attributes:
//
//   - SDLXLIFF: <sdl:seg id=mid conf locked origin percent> in sdl:seg-defs;
//     an edited match keeps the match on its <sdl:prev-origin> child
//   - memoQ:    mq:status, mq:percent, mq:locked on <trans-unit>
//   - Phrase:   m:confirmed, m:locked, m:score, m:trans-origin on <trans-unit>
//   - XLIFF 1.2: <target state state-qualifier>, approved="yes",
//     openloc:match-percent / openloc:locked, <alt-trans match-quality>

// Attribute namespaces, matched by URI or, when the file never declares
// one, by its usual prefix.
const (
	nsNone = iota
	nsSDL
	nsMemoQ
	nsPhrase
	nsOpenLoc
)

func attrNamespace(space string) int {
	switch {
	case space == "":
		return nsNone
	case space == "sdl" || strings.Contains(space, "sdl.com"):
		return nsSDL
	case space == "mq" || space == "MQXliff":
		return nsMemoQ
	case space == "m" || strings.Contains(space, "memsource.com"):
		return nsPhrase
	case space == "openloc" || space == xliffExtNamespace:
		return nsOpenLoc
	}
	return -1
}

// unitMeta is what a <trans-unit> carries about its target, collected while
// parsing; meta turns it into a SegmentMeta.
type unitMeta struct {
	unitAttrs   []xml.Attr
	targetAttrs []xml.Attr
	bestAltTM   *int16                       // highest <alt-trans match-quality>
	sdlSegs     map[string][]xml.Attr        // sdl:seg attributes by id (= mrk mid)
	sdlPrev     map[string][]xml.Attr        // first sdl:prev-origin of each sdl:seg
	sdlValues   map[string]map[string]string // sdlReadValues of each sdl:seg, by key
	lastSDLSeg  string                       // id of the sdl:seg being read
}

func (u *unitMeta) addSDLSeg(el xml.StartElement) {
	id := xmlAttr(el, "id")
	if id == "" {
		return
	}
	if u.sdlSegs == nil {
		u.sdlSegs = map[string][]xml.Attr{}
	}
	u.sdlSegs[id] = el.Attr
	u.lastSDLSeg = id
}

// addSDLPrevOrigin keeps the first sdl:prev-origin inside the current
// sdl:seg: the fill just before the current origin. Nested ones are older.
func (u *unitMeta) addSDLPrevOrigin(el xml.StartElement) {
	if u.lastSDLSeg == "" {
		return
	}
	if u.sdlPrev == nil {
		u.sdlPrev = map[string][]xml.Attr{}
	}
	if _, ok := u.sdlPrev[u.lastSDLSeg]; !ok {
		u.sdlPrev[u.lastSDLSeg] = el.Attr
	}
}

// sdlReadValues are the sdl:value keys of an sdl:seg the import reads: who
// confirmed it (OpenLoc's), and when Trados last edited it, which a segment
// cleared in Trados carries in place of its conf and origin. Trados' editor
// name (last_modified_by) is left unread: the import does not need it.
var sdlReadValues = map[string]bool{sdlApprovalKey: true, sdlModifiedOnKey: true}

const sdlModifiedOnKey = "modified_on"

// addSDLValue keeps an sdl:value of the current sdl:seg.
func (u *unitMeta) addSDLValue(key, v string) {
	if u.sdlValues == nil {
		u.sdlValues = map[string]map[string]string{}
	}
	if u.sdlValues[u.lastSDLSeg] == nil {
		u.sdlValues[u.lastSDLSeg] = map[string]string{}
	}
	u.sdlValues[u.lastSDLSeg][key] = strings.TrimSpace(v)
}

// endSDLSeg closes the current sdl:seg.
func (u *unitMeta) endSDLSeg() { u.lastSDLSeg = "" }

func (u *unitMeta) addAltTrans(el xml.StartElement) {
	if p, ok := parsePercent(xmlAttr(el, "match-quality"), 1); ok && (u.bestAltTM == nil || p > *u.bestAltTM) {
		u.bestAltTM = &p
	}
}

// meta returns the metadata of the segment with the given mrk mid ("" for a
// unit without seg-source), or nil when the file says nothing about it.
func (u *unitMeta) meta(mid string) *SegmentMeta {
	byNS := map[int]map[string]string{}
	for _, a := range u.unitAttrs {
		ns := attrNamespace(a.Name.Space)
		if byNS[ns] == nil {
			byNS[ns] = map[string]string{}
		}
		byNS[ns][a.Name.Local] = a.Value
	}
	var m *SegmentMeta
	switch attrs, ok := u.sdlSegs[mid]; {
	case ok && mid != "":
		m = sdlMeta(attrs, u.sdlPrev[mid])
	case byNS[nsMemoQ]["status"] != "" || byNS[nsMemoQ]["percent"] != "":
		m = memoQMeta(byNS[nsMemoQ])
	case byNS[nsPhrase]["confirmed"] != "" || byNS[nsPhrase]["score"] != "":
		m = phraseMeta(byNS[nsPhrase])
	default:
		m = xliff12Meta(byNS[nsNone]["approved"], byNS[nsOpenLoc], u.targetAttrs, u.bestAltTM)
	}
	// The approval says which kind of confirmation it is, whatever tool last
	// saved the file: an SDLXLIFF segment's sdl:value, else the unit's
	// marker.
	approval := byNS[nsOpenLoc]["approval"]
	values := u.sdlValues[mid]
	if v := values[sdlApprovalKey]; v != "" && mid != "" {
		approval = v
	}
	if m != nil && approval != "" {
		m.Approval = approval
		m.Raw["openloc:approval"] = approval
	}
	if v := values[sdlModifiedOnKey]; m != nil && mid != "" && v != "" {
		m.Raw[sdlModifiedOnKey] = v
	}
	return m
}

func sdlMeta(attrs, prev []xml.Attr) *SegmentMeta {
	raw := map[string]string{"dialect": "sdlxliff"}
	for _, a := range attrs {
		if a.Name.Local != "id" {
			raw[a.Name.Local] = a.Value
		}
	}
	// An sdl:seg always states the confirmation: no conf is Not translated.
	m := &SegmentMeta{Raw: raw, StatusKnown: true}
	switch raw["conf"] {
	case "Translated", "ApprovedTranslation", "ApprovedSignOff":
		m.Confirmed = true
	}
	m.Locked = raw["locked"] == "true"
	m.setSDLOrigin(raw["origin"], raw["percent"], raw["text-match"])
	// Only a translator's edit keeps the earlier fill's match: propagated or
	// copied-source text did not come from that fill.
	if raw["origin"] != "interactive" || prev == nil {
		return m
	}
	prevEl := xml.StartElement{Attr: prev}
	prevOrigin, prevPercent := xmlAttr(prevEl, "origin"), xmlAttr(prevEl, "percent")
	edit := &SegmentMeta{}
	edit.setSDLOrigin(prevOrigin, prevPercent, xmlAttr(prevEl, "text-match"))
	if edit.Origin == MetaOriginTM || edit.Origin == MetaOriginMT {
		m.Origin, m.MatchPercent, m.Edited = edit.Origin, edit.MatchPercent, true
		raw["prev-origin"] = prevOrigin
		if prevPercent != "" {
			raw["prev-percent"] = prevPercent
		}
	}
	return m
}

// setSDLOrigin maps an sdl:seg or sdl:prev-origin origin, percent and
// text-match.
func (m *SegmentMeta) setSDLOrigin(origin, percent, textMatch string) {
	switch origin {
	case "tm":
		m.setTM(percent, 1)
		// A context match: a 100% match on the source and the text around it.
		if textMatch == sdlContextMatch && m.MatchPercent != nil && *m.MatchPercent == 100 {
			p := int16(101)
			m.MatchPercent = &p
		}
	case "document-match":
		// Trados' perfect match: the same text in the same document context.
		p := int16(101)
		m.Origin, m.MatchPercent = MetaOriginTM, &p
	case "mt", "nmt", "adaptive-mt":
		m.Origin = MetaOriginMT
	case "auto-propagated":
		// A propagated fill carries the match of the segment it was copied
		// from, when Trados recorded one.
		if p, ok := parsePercent(percent, 1); ok {
			m.Origin, m.MatchPercent = MetaOriginTM, &p
		} else {
			m.Origin = MetaOriginHuman
		}
	case "interactive", "source":
		m.Origin = MetaOriginHuman
	}
}

func memoQMeta(attrs map[string]string) *SegmentMeta {
	m := &SegmentMeta{Raw: withDialect(attrs, "memoq", "status", "percent", "locked")}
	status := attrs["status"]
	m.Confirmed = strings.HasSuffix(status, "Confirmed") || status == memoQProofread
	m.StatusKnown = m.Confirmed || memoQUnconfirmed[status]
	m.Locked = isTruthy(attrs["locked"]) || attrs["locked"] == "locked"
	switch {
	case strings.Contains(status, "Machine"):
		m.Origin = MetaOriginMT
	default:
		if p, ok := parsePercent(attrs["percent"], 1); ok && p > 0 {
			m.Origin, m.MatchPercent = MetaOriginTM, &p
		}
	}
	return m
}

func phraseMeta(attrs map[string]string) *SegmentMeta {
	m := &SegmentMeta{Raw: withDialect(attrs, "phrase", "confirmed", "locked", "score", "trans-origin")}
	// m:confirmed is 0, or the workflow level that confirmed the segment.
	switch level, err := strconv.Atoi(attrs["confirmed"]); {
	case err == nil:
		m.Confirmed, m.StatusKnown = level > 0, true
	case attrs["confirmed"] != "":
		m.Confirmed, m.StatusKnown = isTruthy(attrs["confirmed"]), isTruthy(attrs["confirmed"]) || isFalsy(attrs["confirmed"])
	}
	m.Locked = isTruthy(attrs["locked"])
	// Phrase scores are fractions: 1.0 is a 100% match, 1.01 a context match.
	switch strings.ToLower(attrs["trans-origin"]) {
	case "mt":
		m.Origin = MetaOriginMT
	case "tm":
		m.setTM(attrs["score"], 100)
	default:
		if p, ok := parsePercent(attrs["score"], 100); ok && p > 0 {
			m.Origin, m.MatchPercent = MetaOriginTM, &p
		}
	}
	return m
}

func xliff12Meta(approved string, openloc map[string]string, target []xml.Attr, bestAlt *int16) *SegmentMeta {
	raw := map[string]string{"dialect": "xliff"}
	for _, a := range target {
		if a.Name.Space == "" && (a.Name.Local == "state" || a.Name.Local == "state-qualifier") {
			raw[a.Name.Local] = a.Value
		}
	}
	if approved != "" {
		raw["approved"] = approved
	}
	for _, k := range []string{"match-percent", "locked"} {
		if v := openloc[k]; v != "" {
			raw["openloc:"+k] = v
		}
	}
	if bestAlt != nil {
		raw["alt-trans-match-quality"] = strconv.Itoa(int(*bestAlt))
	}
	if len(raw) == 1 {
		return nil
	}

	m := &SegmentMeta{Raw: raw}
	switch raw["state"] {
	case "translated", "reviewed", "final", "signed-off":
		m.Confirmed, m.StatusKnown = true, true
	case "new", "needs-translation", "needs-l10n", "needs-adaptation",
		"needs-review-translation", "needs-review-l10n", "needs-review-adaptation":
		m.StatusKnown = true
	}
	switch approved {
	case "yes":
		m.Confirmed, m.StatusKnown = true, true
	case "no":
		m.StatusKnown = true
	}
	m.Locked = isTruthy(openloc["locked"])

	percent := bestAlt
	if p, ok := parsePercent(openloc["match-percent"], 1); ok {
		percent = &p
	}
	switch raw["state-qualifier"] {
	case "exact-match", "fuzzy-match", "leveraged-tm", "id-match", "leveraged-inherited":
		m.Origin = MetaOriginTM
		if percent == nil && raw["state-qualifier"] == "exact-match" {
			p := int16(100)
			percent = &p
		}
	case "leveraged-mt", "mt-suggestion":
		m.Origin = MetaOriginMT
	case "":
		if percent != nil {
			m.Origin = MetaOriginTM
		}
	}
	if m.Origin == MetaOriginTM {
		m.MatchPercent = percent
	}
	return m
}

// setTM marks a TM origin with the score in s, multiplied by scale.
func (m *SegmentMeta) setTM(s string, scale float64) {
	m.Origin = MetaOriginTM
	if p, ok := parsePercent(s, scale); ok {
		m.MatchPercent = &p
	}
}

// parsePercent reads a score such as "87", "87%" or, with scale 100, "0.87"
// as a whole percent in 0–101. A score above 101 (memoQ's 102% double
// context match) counts as a context match, 101.
func parsePercent(s string, scale float64) (int16, bool) {
	s = strings.TrimSuffix(strings.TrimSpace(s), "%")
	if s == "" {
		return 0, false
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, false
	}
	p := math.Round(f * scale)
	if p < 0 || math.IsNaN(p) {
		return 0, false
	}
	p = math.Min(p, 101)
	return int16(p), true
}

func isTruthy(s string) bool {
	switch strings.ToLower(s) {
	case "1", "true", "yes":
		return true
	}
	return false
}

func isFalsy(s string) bool {
	switch strings.ToLower(s) {
	case "0", "false", "no":
		return true
	}
	return false
}

// memoQProofread is the Reviewer 2 confirmation, the only confirmed mq:status
// without the Confirmed suffix.
const memoQProofread = "Proofread"

// memoQUnconfirmed are the mq:status values of a segment nobody confirmed;
// any other value that is not a confirmation says nothing.
var memoQUnconfirmed = map[string]bool{
	"NotStarted": true, "Edited": true, "PartiallyEdited": true, "Pretranslated": true,
	"MachineTranslated": true, "AssembledFromFragments": true, "Rejected": true,
}

// withDialect copies the named attributes that are set, plus the dialect.
func withDialect(attrs map[string]string, dialect string, keys ...string) map[string]string {
	raw := map[string]string{"dialect": dialect}
	for _, k := range keys {
		if v := attrs[k]; v != "" {
			raw[k] = v
		}
	}
	return raw
}
