package translationmemory

import db "openloc/internal/database/sqlcgen"

// A TM can serve a project in the reverse language pair (an en→it TM on an
// it→en project), read only. Its entries are turned into the project's
// direction where they are read, so everything after (scoring, the match
// panel, concordance) sees the segment's language on the source side.

// reversedEntry is an entry of a TM used in the reverse language pair, turned
// into the project's direction: its target is what the segment matches and
// its source is the suggestion. It drops the neighbour hashes, which
// describe the stored source side: a reversed match is never in context.
func reversedEntry(row db.GetTMEntriesByIDsRow) db.GetTMEntriesByIDsRow {
	row.SourceLanguage, row.TargetLanguage = row.TargetLanguage, row.SourceLanguage
	row.SourceText, row.TargetText = row.TargetText, row.SourceText
	row.SourceRichText, row.TargetRichText = row.TargetRichText, row.SourceRichText
	row.PrevSourceHash, row.NextSourceHash = nil, nil
	return row
}

// visibleTo reports whether project projectID may use the entry: a confirmed
// entry is every project's, a pending one only its own project's. The index
// filters the same way; this re-check holds even when the index lags.
func visibleTo(row db.GetTMEntriesByIDsRow, projectID int64) bool {
	return row.Status == db.TmEntryStatusConfirmed || (row.ProjectID != nil && *row.ProjectID == projectID)
}

// ConcordanceInProjectDirection swaps the sides of the concordance hits from
// the reverse pair (SettingsConcordanceSearch marks them `reversed`), so
// every hit reads in the searched direction.
func ConcordanceInProjectDirection(rows []db.SettingsConcordanceSearchRow) []db.SettingsConcordanceSearchRow {
	for i, r := range rows {
		if !r.Reversed {
			continue
		}
		r.SourceLanguage, r.TargetLanguage = r.TargetLanguage, r.SourceLanguage
		r.SourceText, r.TargetText = r.TargetText, r.SourceText
		r.SourceRichText, r.TargetRichText = r.TargetRichText, r.SourceRichText
		rows[i] = r
	}
	return rows
}
