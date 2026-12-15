package parser

import (
	"regexp"
	"strconv"
	"strings"
)

// SDLXLIFF keeps a segment's confirmation and lock on its <sdl:seg id=mid>
// in the unit's sdl:seg-defs. The export sets conf and locked on that start
// tag. A TM or MT fill OpenLoc made replaces the match attributes there. A
// segment a person edited after the TM or MT fill the file records
// becomes an edit of that match, as the CAT tool writes one: origin
// interactive, and the fill's origin attributes move to a new first
// sdl:prev-origin, which takes in the one already there. Everything else in
// the element stays as it is. A segment without an sdl:seg gets none.
//
// Who confirmed the segment is an sdl:value of its sdl:seg (sdlApprovalKey),
// where Trados keeps per-segment metadata such as SegmentIdentityHash. It is
// replaced on every export and dropped when the segment is not confirmed.

// sdlSegTag matches a prefixed <x:seg …> start tag; "seg" followed by
// whitespace, / or > excludes sdl:seg-defs.
var sdlSegTag = regexp.MustCompile(`<\w+:seg(\s[^>]*?)?/?>`)

// sdlConfirmed are the conf values a confirmed segment keeps rather than
// being written as Translated, so a reviewer's sign-off is not undone.
var sdlConfirmed = map[string]bool{"Translated": true, "ApprovedTranslation": true, "ApprovedSignOff": true}

// setSDLSegState writes st onto the sdl:seg for mid in unit, and reports
// whether unit has one.
func setSDLSegState(unit, mid string, st SegmentState) (string, bool) {
	for _, m := range sdlSegTag.FindAllStringIndex(unit, -1) {
		tag := unit[m[0]:m[1]]
		if id, ok := tagAttr(tag, "id"); !ok || id != mid {
			continue
		}
		conf, _ := tagAttr(tag, "conf")
		switch {
		case st.Confirmed && !sdlConfirmed[conf]:
			conf = "Translated"
		case !st.Confirmed && st.MayClear && sdlConfirmed[conf], conf == "":
			conf = "Draft"
		}
		tag = setTagAttr(tag, "conf", conf)
		switch {
		case st.Locked:
			tag = setTagAttr(tag, "locked", "true")
		case st.MayClear:
			tag = removeTagAttr(tag, "locked")
		}
		if st.Fill != "" {
			tag = setSDLFill(tag, st.Fill, st.FillPercent)
		}
		if st.Edited && isSDLFill(tag) {
			unit = markSDLSegEdited(unit, m[0], m[1], tag)
		} else {
			unit = unit[:m[0]] + tag + unit[m[1]:]
		}
		approval := ""
		if st.Confirmed {
			approval = st.Approval
		}
		return setSDLSegApproval(unit, mid, approval), true
	}
	return unit, false
}

// sdlApprovalKey is the sdl:value key of who confirmed a segment
// (ApprovalType).
const sdlApprovalKey = "OpenLocApproval"

// sdlApprovalValueRE matches an approval sdl:value, whatever the prefix.
var sdlApprovalValueRE = regexp.MustCompile(`<\w+:value\s+key\s*=\s*["']` + sdlApprovalKey + `["']\s*>[^<]*</\w+:value>`)

// sdlApprovalValue is the approval sdl:value element, "" for no approval.
func sdlApprovalValue(prefix, approval string) string {
	if approval == "" {
		return ""
	}
	return `<` + prefix + `:value key="` + sdlApprovalKey + `">` + xmlEscapeText(approval) + `</` + prefix + `:value>`
}

// setSDLSegApproval replaces the approval value of the sdl:seg for mid in
// unit with approval, or removes it when approval is "".
func setSDLSegApproval(unit, mid, approval string) string {
	return editSDLSeg(unit, mid, func(prefix, tag, content string) (string, string) {
		return tag, sdlApprovalValueRE.ReplaceAllString(content, "") + sdlApprovalValue(prefix, approval)
	})
}

// sdlEditRecordRE matches the sdl:values in which Trados records who last
// edited a segment and when, whatever the prefix.
var sdlEditRecordRE = regexp.MustCompile(`<\w+:value\s+key\s*=\s*["'](?:last_modified_by|modified_on)["']\s*>[^<]*</\w+:value>`)

// clearSDLSegRecord removes from the sdl:seg for mid in unit what records an
// edit of its target: its state (conf), its match and Trados' edit record.
// The export applies it to a segment it leaves empty, so a download records
// an edit only where Trados made one after it (the import's sdlClearsTarget).
func clearSDLSegRecord(unit, mid string) string {
	return editSDLSeg(unit, mid, func(_, tag, content string) (string, string) {
		tag = removeTagAttr(tag, "conf")
		for _, name := range sdlMatchAttrs {
			tag = removeTagAttr(tag, name)
		}
		return tag, sdlEditRecordRE.ReplaceAllString(content, "")
	})
}

// editSDLSeg rewrites the sdl:seg for mid in unit: edit gets its namespace
// prefix, its start tag (always as an open tag) and its content, and returns
// both new. An sdl:seg left with no content closes itself.
func editSDLSeg(unit, mid string, edit func(prefix, tag, content string) (string, string)) string {
	for _, m := range sdlSegTag.FindAllStringIndex(unit, -1) {
		tag := unit[m[0]:m[1]]
		if id, ok := tagAttr(tag, "id"); !ok || id != mid {
			continue
		}
		prefix := tag[1:strings.IndexByte(tag, ':')]
		open, content, after := tag, "", m[1]
		if strings.HasSuffix(tag, "/>") {
			open = strings.TrimSuffix(strings.TrimSuffix(tag, "/>"), " ") + ">"
		} else if el, ok := findElement(unit, prefix+":seg", m[0]); ok {
			content, after = unit[m[1]:el.contentEnd], el.contentEnd+len("</"+prefix+":seg>")
		} else {
			return unit
		}
		nextOpen, next := edit(prefix, open, content)
		switch {
		case nextOpen == open && next == content:
			return unit
		case next == "":
			return unit[:m[0]] + strings.TrimSuffix(nextOpen, ">") + "/>" + unit[after:]
		}
		return unit[:m[0]] + nextOpen + next + "</" + prefix + ":seg>" + unit[after:]
	}
	return unit
}

// sdlFillOrigins are the sdl:seg origins of a TM or MT fill.
var sdlFillOrigins = map[string]bool{"tm": true, "document-match": true, "mt": true, "nmt": true, "adaptive-mt": true}

// isSDLFill says the sdl:seg start tag records a TM or MT fill. An
// auto-propagated fill with a percent carries the match it was copied from,
// and the import reads it as that match.
func isSDLFill(tag string) bool {
	origin, _ := tagAttr(tag, "origin")
	if origin == "auto-propagated" {
		_, ok := tagAttr(tag, "percent")
		return ok
	}
	return sdlFillOrigins[origin]
}

// sdlContextMatch is the text-match of a context match, which Trados writes
// as a 100% TM match.
const sdlContextMatch = "SourceAndTarget"

// setSDLFill writes OpenLoc's fill (MetaOriginTM with its percent, or
// MetaOriginMT) as the sdl:seg start tag's match, in place of the one it has.
func setSDLFill(tag, fill string, percent *int16) string {
	for _, name := range sdlMatchAttrs {
		tag = removeTagAttr(tag, name)
	}
	if fill != MetaOriginTM {
		return setTagAttr(tag, "origin", "mt")
	}
	tag = setTagAttr(tag, "origin", "tm")
	switch {
	case percent == nil:
	case *percent > 100:
		tag = setTagAttr(tag, "percent", "100")
		tag = setTagAttr(tag, "text-match", sdlContextMatch)
	default:
		tag = setTagAttr(tag, "percent", strconv.Itoa(int(*percent)))
	}
	return tag
}

// sdlMatchAttrs are the attributes that describe the fill, in the order an
// sdl:prev-origin carries them.
var sdlMatchAttrs = []string{"origin", "origin-system", "percent", "struct-match", "text-match"}

// markSDLSegEdited rewrites the sdl:seg whose start tag is unit[start:end],
// with tag its new start tag, as an edit of the fill tag describes.
func markSDLSegEdited(unit string, start, end int, tag string) string {
	prefix := tag[1:strings.IndexByte(tag, ':')]
	prev := "<" + prefix + ":prev-origin"
	for _, name := range sdlMatchAttrs {
		if v, ok := tagAttr(tag, name); ok {
			prev += ` ` + name + `="` + strings.ReplaceAll(v, `"`, "&quot;") + `"`
			tag = removeTagAttr(tag, name)
		}
	}
	tag = setTagAttr(tag, "origin", "interactive")

	content, after := "", end
	if strings.HasSuffix(tag, "/>") {
		tag = strings.TrimSuffix(strings.TrimSuffix(tag, "/>"), " ") + ">"
	} else if el, ok := findElement(unit, prefix+":seg", start); ok {
		content, after = unit[end:el.contentEnd], el.contentEnd+len("</"+prefix+":seg>")
	}
	if older, ok := findElement(content, prefix+":prev-origin", 0); ok && strings.TrimSpace(content[:older.start]) == "" {
		olderEnd := older.contentEnd
		if !older.selfClosing {
			olderEnd += len("</" + prefix + ":prev-origin>")
		}
		prev += ">" + content[older.start:olderEnd] + "</" + prefix + ":prev-origin>"
		content = content[:older.start] + content[olderEnd:]
	} else {
		prev += "/>"
	}
	return unit[:start] + tag + prev + content + "</" + prefix + ":seg>" + unit[after:]
}

// exportAttr matches the attributes the export reads or writes on a start tag
// (SDLXLIFF sdl:seg, XLIFF 2 <segment>), double- or single-quoted.
var exportAttr = map[string]*regexp.Regexp{
	"id":            attrPattern("id"),
	"conf":          attrPattern("conf"),
	"locked":        attrPattern("locked"),
	"origin":        attrPattern("origin"),
	"origin-system": attrPattern("origin-system"),
	"percent":       attrPattern("percent"),
	"struct-match":  attrPattern("struct-match"),
	"text-match":    attrPattern("text-match"),
	"state":         attrPattern("state"),
	"subState":      attrPattern("subState"),
	// The approval marker on a unit and its namespace on the root.
	"openloc:approval": attrPattern("openloc:approval"),
	"xmlns:openloc":    attrPattern("xmlns:openloc"),
}

func attrPattern(name string) *regexp.Regexp {
	return regexp.MustCompile(`\s` + regexp.QuoteMeta(name) + `\s*=\s*(?:"([^"]*)"|'([^']*)')`)
}

// tagAttr returns the value of the named attribute of a start tag.
func tagAttr(tag, name string) (string, bool) {
	m := exportAttr[name].FindStringSubmatchIndex(tag)
	switch {
	case m == nil:
		return "", false
	case m[2] >= 0:
		return tag[m[2]:m[3]], true
	default:
		return tag[m[4]:m[5]], true
	}
}

// setTagAttr sets the named attribute of a start tag to an XML-safe value.
func setTagAttr(tag, name, value string) string {
	attr := ` ` + name + `="` + value + `"`
	if loc := exportAttr[name].FindStringIndex(tag); loc != nil {
		return tag[:loc[0]] + attr + tag[loc[1]:]
	}
	end := len(tag) - 1
	if strings.HasSuffix(tag, "/>") {
		end--
	}
	return tag[:end] + attr + tag[end:]
}

func removeTagAttr(tag, name string) string {
	return exportAttr[name].ReplaceAllString(tag, "")
}
