package portal

import (
	"testing"

	db "openloc/internal/database/sqlcgen"
)

// A language whose segment count arrives late must not pull the progress of
// the whole request down when it arrives: until then it counts as a language
// with nothing translated yet.
func TestBuildRequest_ProgressDoesNotDropWhenACountArrives(t *testing.T) {
	n := func(v int32) *int32 { return &v }
	job := func(lang string, translated, total *int32) jobRow {
		return jobRow{ID: int64(len(lang)), FileID: 1, TargetLanguage: lang, Status: "in_progress", TranslatedCount: translated, TotalCount: total}
	}
	p := db.Project{ID: 1, Name: "a.txt"}

	before := buildRequest(p, []jobRow{job("de", n(8), n(10)), job("fr", nil, nil)})
	after := buildRequest(p, []jobRow{job("de", n(8), n(10)), job("fr", n(0), n(10))})

	if before.Status != StatusRunning || after.Status != StatusRunning {
		t.Fatalf("status = %q, %q, want running", before.Status, after.Status)
	}
	if after.Progress < before.Progress {
		t.Errorf("progress dropped from %d to %d when the second language got its count", before.Progress, after.Progress)
	}
	if before.Progress != 40 {
		t.Errorf("progress = %d, want 40 (one language 80%% done, one not started)", before.Progress)
	}
}

// A finished language counts in full, whatever its segment count says.
func TestBuildRequest_ProgressCountsAFinishedLanguageInFull(t *testing.T) {
	n := func(v int32) *int32 { return &v }
	r := buildRequest(db.Project{ID: 1, Name: "a.txt"}, []jobRow{
		{ID: 1, FileID: 1, TargetLanguage: "de", Status: "completed", TranslatedCount: n(3), TotalCount: n(10)},
		{ID: 2, FileID: 1, TargetLanguage: "fr", Status: "in_progress"},
	})
	if r.Progress != 50 {
		t.Errorf("progress = %d, want 50", r.Progress)
	}
}
