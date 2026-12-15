package reviewdoc

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Custom property names, the same in a Word and an Excel review file.
const (
	propVersion    = "openloc.format_version"
	propJobID      = "openloc.job_id"
	propFileID     = "openloc.file_id"
	propSourceLang = "openloc.source_language"
	propTargetLang = "openloc.target_language"
	propExportedAt = "openloc.exported_at"
)

// Instruction lines both formats show, in plain words for a reviewer who has
// never seen a CAT tool.
const (
	hintTags   = "• Red markers such as <1>, </1> or {2} are formatting tags. Keep each one. You may move them."
	hintLocked = "• Grey rows are locked. Changes in them are not imported."
	hintMatch  = "• The Match column says where a translation came from: a percentage is a translation memory match (100% and 101% are exact), MT is machine translation."
)

// prop is one custom property as text.
type prop struct{ name, val string }

// metaProps are the custom properties a review file of m carries, in order.
func metaProps(m Meta) []prop {
	return []prop{
		{propVersion, strconv.Itoa(FormatVersion)},
		{propJobID, strconv.FormatInt(m.JobID, 10)},
		{propFileID, strconv.FormatInt(m.FileID, 10)},
		{propSourceLang, m.SourceLanguage},
		{propTargetLang, m.TargetLanguage},
		{propExportedAt, m.ExportedAt.UTC().Format(time.RFC3339)},
	}
}

// setProp reads one custom property into m; other names are ignored.
func (m *Meta) setProp(name, value string) {
	v := strings.TrimSpace(value)
	switch name {
	case propJobID:
		m.JobID, _ = strconv.ParseInt(v, 10, 64)
	case propFileID:
		m.FileID, _ = strconv.ParseInt(v, 10, 64)
	case propSourceLang:
		m.SourceLanguage = v
	case propTargetLang:
		m.TargetLanguage = v
	case propExportedAt:
		m.ExportedAt, _ = time.Parse(time.RFC3339, v)
	}
}

// headingLine is the line above the table, the same in both formats: "en →
// fr, exported …".
func headingLine(m Meta) string {
	return m.SourceLanguage + " → " + m.TargetLanguage + ", exported " + m.ExportedAt.UTC().Format("2006-01-02 15:04") + " UTC"
}

// headingPattern matches a headingLine. It is anchored at the start, so a
// title that holds an arrow ("Review: Brochure EN → DE, v2.docx") never
// matches.
var headingPattern = regexp.MustCompile(`^[A-Za-z]{2,3}(?:-[A-Za-z0-9]{1,8})* → ([A-Za-z]{2,3}(?:-[A-Za-z0-9]{1,8})*), exported `)

// headerLanguage is the target language of the heading line, or "" for any
// other text.
func headerLanguage(p string) string {
	m := headingPattern.FindStringSubmatch(strings.TrimSpace(p))
	if m == nil {
		return ""
	}
	return m[1]
}
