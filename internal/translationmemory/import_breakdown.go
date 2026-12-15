package translationmemory

import (
	"encoding/json"
	"strconv"

	"openloc/internal/langcode"
	"openloc/internal/tmx"
)

// Reasons an import leaves a unit out (tm_import_units.reason).
const (
	// SkipDuplicateInTM: the TM already holds an identical entry.
	SkipDuplicateInTM = "duplicate_in_tm"
	// SkipDuplicateInFile: an earlier unit of the same file is identical.
	SkipDuplicateInFile = "duplicate_in_file"
	// SkipNotConfirmed: the file does not mark the unit confirmed, and the
	// import takes confirmed units only.
	SkipNotConfirmed = "not_confirmed"
	// SkipLocked: the file marks the unit translate="no".
	SkipLocked = "locked"
	// SkipNoTranslation: the unit has no target.
	SkipNoTranslation = "no_translation"
	// SkipFailed: the database refused the entry.
	SkipFailed = "failed"
	// SkipNoSource: a row of a sheet has a target but no source text.
	SkipNoSource = "no_source"
	// SkipUnreadable: a row of a CSV could not be read.
	SkipUnreadable = "unreadable"
	// SkipKeptExisting: the TM holds the unit's source with another target,
	// and the import kept that entry (OnConflict existing, or newest with
	// an older unit).
	SkipKeptExisting = "kept_existing"
	// SkipHeldForReview: the TM holds the unit's source with another target,
	// and the unit waits for a person to decide (OnConflict review).
	SkipHeldForReview = "held_for_review"
)

// maxFailedUnitIDs is how many failed units a breakdown names; the report
// lists every one.
const maxFailedUnitIDs = 20

// ImportBreakdown says what became of the units of an import
// (tm_imports.breakdown). The reason counts add up to the import's skipped
// count, and with its imported count to the units in the file. Overwritten
// and KeptBoth are the imported units that met a conflict: the rest of the
// imported units met none.
type ImportBreakdown struct {
	// Overwritten: imported units that replaced the target of the TM's
	// newest entry with their source.
	Overwritten int32 `json:"overwritten,omitempty"`
	// KeptBoth: imported units added beside an entry with their source and
	// another target.
	KeptBoth        int32 `json:"kept_both,omitempty"`
	KeptExisting    int32 `json:"kept_existing,omitempty"`
	HeldForReview   int32 `json:"held_for_review,omitempty"`
	DuplicateInTM   int32 `json:"duplicate_in_tm,omitempty"`
	DuplicateInFile int32 `json:"duplicate_in_file,omitempty"`
	NotConfirmed    int32 `json:"not_confirmed,omitempty"`
	// NotConfirmedStatuses splits NotConfirmed by the status the file gives
	// the unit, in the CAT tool's own words.
	NotConfirmedStatuses map[string]int32 `json:"not_confirmed_statuses,omitempty"`
	Locked               int32            `json:"locked,omitempty"`
	NoTranslation        int32            `json:"no_translation,omitempty"`
	NoSource             int32            `json:"no_source,omitempty"`
	Unreadable           int32            `json:"unreadable,omitempty"`
	Failed               int32            `json:"failed,omitempty"`
	// FailedUnitIDs names the first failed units: a unit's own id in the
	// file, or "#" and its place in the file when it has none.
	FailedUnitIDs []string `json:"failed_unit_ids,omitempty"`
	// OtherLanguagePairs counts the imported units whose language pair the TM
	// does not declare, by pair (source|target). A warning, not a skip: no
	// project looks such an entry up.
	OtherLanguagePairs map[string]int32 `json:"other_language_pairs,omitempty"`
	// ReportTruncated: the report holds only part of the units left out.
	ReportTruncated bool `json:"report_truncated,omitempty"`
}

// Skipped is the number of units the import left out.
func (b ImportBreakdown) Skipped() int32 {
	return b.KeptExisting + b.HeldForReview + b.DuplicateInTM + b.DuplicateInFile + b.NotConfirmed + b.Locked +
		b.NoTranslation + b.NoSource + b.Unreadable + b.Failed
}

// leave counts one unit the import left out.
func (b *ImportBreakdown) leave(u skippedUnit) {
	switch u.reason {
	case SkipKeptExisting:
		b.KeptExisting++
	case SkipHeldForReview:
		b.HeldForReview++
	case SkipDuplicateInTM:
		b.DuplicateInTM++
	case SkipDuplicateInFile:
		b.DuplicateInFile++
	case SkipNotConfirmed:
		b.NotConfirmed++
		if b.NotConfirmedStatuses == nil {
			b.NotConfirmedStatuses = map[string]int32{}
		}
		b.NotConfirmedStatuses[u.status]++
	case SkipLocked:
		b.Locked++
	case SkipNoTranslation:
		b.NoTranslation++
	case SkipNoSource:
		b.NoSource++
	case SkipUnreadable:
		b.Unreadable++
	case SkipFailed:
		b.Failed++
		if len(b.FailedUnitIDs) < maxFailedUnitIDs {
			b.FailedUnitIDs = append(b.FailedUnitIDs, u.name())
		}
	}
}

// otherPair counts one imported unit in a language pair the TM does not
// declare.
func (b *ImportBreakdown) otherPair(source, target string) {
	if b.OtherLanguagePairs == nil {
		b.OtherLanguagePairs = map[string]int32{}
	}
	b.OtherLanguagePairs[source+"|"+target]++
}

// Raw is the breakdown as stored on the import row.
func (b ImportBreakdown) Raw() json.RawMessage {
	out, err := json.Marshal(b)
	if err != nil {
		// Counts, strings and string-keyed maps always marshal.
		return json.RawMessage("{}")
	}
	return out
}

// ParseImportBreakdown reads an import row's breakdown; an unreadable one is
// empty.
func ParseImportBreakdown(raw json.RawMessage) ImportBreakdown {
	var b ImportBreakdown
	if err := json.Unmarshal(raw, &b); err != nil {
		return ImportBreakdown{}
	}
	return b
}

// importUnit is one unit of an imported file that can become a TM entry.
type importUnit struct {
	tmx.Entry
	// id is the unit's own id in the file (a TMX tuid, an XLIFF unit id); ""
	// when it has none.
	id string
	// pos is the unit's place in the file, from 1: for a sheet, its row.
	pos int32
	// skip, when set, is the reason the source itself rules the unit out.
	skip string
}

// skipped is the unit as one the import leaves out for reason.
func (u importUnit) skipped(reason string) skippedUnit {
	return skippedUnit{
		pos: u.pos, id: u.id, reason: reason,
		sourceLang: u.SourceLang, targetLang: u.TargetLang,
		source: u.SourceText, target: u.TargetText,
		sourceRich: u.SourceRichText, targetRich: u.TargetRichText,
	}
}

// unitKey is what makes two units identical: the languages, both texts and
// their inline tags. The tags count in the form TMX writes them, so a unit is
// the same unit whether its tags are stored as XLIFF or as TMX.
type unitKey struct {
	text textKey
	tags tagKey
}

// textKey is a unit's languages and its texts without their tags.
type textKey struct{ sourceLang, targetLang, source, target string }

// tagKey is the inline tags of a unit's source and target, each as
// tmx.TagForm.
type tagKey struct{ source, target string }

func tagsOf(sourceRich, targetRich string) tagKey {
	return tagKey{tmx.TagForm(sourceRich), tmx.TagForm(targetRich)}
}

func (u importUnit) key() unitKey {
	return unitKey{
		text: textKey{u.SourceLang, u.TargetLang, u.SourceText, u.TargetText},
		tags: tagsOf(u.SourceRichText, u.TargetRichText),
	}
}

// skippedUnit is one unit an import left out, as its report lists it.
type skippedUnit struct {
	pos    int32
	id     string
	reason string
	// status is the status the file gives a unit left out as not confirmed.
	status                 string
	sourceLang, targetLang string
	source, target         string
	// sourceRich and targetRich are the texts with their inline tags; "" for
	// a text without any.
	sourceRich, targetRich string
}

// name is how a breakdown names the unit: its id, or its place in the file.
func (u skippedUnit) name() string {
	if u.id != "" {
		return u.id
	}
	return "#" + strconv.Itoa(int(u.pos))
}

// declaredPairs is the language pairs a TM declares, as a project's lookups
// read them: by base language, and a TM that names no source, or no target,
// takes any.
type declaredPairs struct {
	source  string
	targets map[string]bool
}

func newDeclaredPairs(source *string, targets []string) declaredPairs {
	d := declaredPairs{}
	if source != nil {
		d.source = langcode.BaseLang(*source)
	}
	if len(targets) > 0 {
		d.targets = make(map[string]bool, len(targets))
		for _, t := range targets {
			d.targets[langcode.BaseLang(t)] = true
		}
	}
	return d
}

// has reports whether the TM declares the pair.
func (d declaredPairs) has(source, target string) bool {
	if d.source != "" && langcode.BaseLang(source) != d.source {
		return false
	}
	return d.targets == nil || d.targets[langcode.BaseLang(target)]
}
