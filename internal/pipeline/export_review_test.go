package pipeline

import (
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/ptr"
)

func TestReviewMatch(t *testing.T) {
	origin := func(o db.TranslationOrigin) db.NullTranslationOrigin {
		return db.NullTranslationOrigin{TranslationOrigin: o, Valid: true}
	}
	text := ptr.To("Bonjour")
	for _, tc := range []struct {
		name string
		row  db.ListAllForBilingualExportRow
		want string
	}{
		{"a person's translation", db.ListAllForBilingualExportRow{ActiveText: text}, ""},
		{"context match", db.ListAllForBilingualExportRow{ActiveText: text, Origin: origin(db.TranslationOriginTm), TmMatchPercent: ptr.To(int16(101))}, "101%"},
		{"fuzzy match", db.ListAllForBilingualExportRow{ActiveText: text, Origin: origin(db.TranslationOriginTm), TmMatchPercent: ptr.To(int16(87))}, "87%"},
		{"TM match without a score", db.ListAllForBilingualExportRow{ActiveText: text, Origin: origin(db.TranslationOriginTm)}, "100%"},
		{"edited TM match", db.ListAllForBilingualExportRow{ActiveText: text, Origin: origin(db.TranslationOriginTm), TmMatchPercent: ptr.To(int16(100)), OriginEdited: true}, "100%, edited"},
		{"machine translation", db.ListAllForBilingualExportRow{ActiveText: text, Origin: origin(db.TranslationOriginMt)}, "MT"},
		{"edited machine translation", db.ListAllForBilingualExportRow{ActiveText: text, Origin: origin(db.TranslationOriginMt), OriginEdited: true}, "MT, edited"},
		{"post-edited", db.ListAllForBilingualExportRow{ActiveText: text, Origin: origin(db.TranslationOriginApe), OriginEdited: true}, "APE"},
		{"from a bilingual file", db.ListAllForBilingualExportRow{ActiveText: text, Origin: origin(db.TranslationOriginFileImport)}, "File"},
		{"cleared match", db.ListAllForBilingualExportRow{Origin: origin(db.TranslationOriginTm), TmMatchPercent: ptr.To(int16(100))}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := reviewMatch(tc.row); got != tc.want {
				t.Errorf("reviewMatch = %q, want %q", got, tc.want)
			}
		})
	}
}
