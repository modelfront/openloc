package file

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/parser"
	"openloc/internal/reviewdoc"
	"openloc/internal/translation"
)

// A review file says nothing about status: a changed text goes back to
// review, or, with confirmChanged, is confirmed as a file import (so it stays
// out of TM). An unchanged row keeps its status either way.
func TestComputeReimportDiff_ConfirmChanged(t *testing.T) {
	rows := rowsFromFixtures(
		rowSpec{key: "a", status: db.TranslationStatusNeedsReview, activeText: "Old"},
		rowSpec{key: "b", status: db.TranslationStatusNeedsReview, activeText: "Same"},
	)
	incoming := []parser.Segment{{Key: "a", Target: "New"}, {Key: "b", Target: "Same"}}

	for _, tc := range []struct {
		confirm    bool
		wantStatus db.TranslationStatus
		wantVia    string
	}{
		{false, db.TranslationStatusNeedsReview, translation.ConfirmedViaUser},
		{true, db.TranslationStatusApproved, translation.ConfirmedViaFileImport},
	} {
		t.Run(fmt.Sprintf("confirm=%v", tc.confirm), func(t *testing.T) {
			result, plan := computeReimportDiff(rows, incoming, diffOptions{confirmChanged: tc.confirm})
			if result.Updated != 1 || result.UntouchedNoChange != 1 || len(plan) != 1 {
				t.Fatalf("want one update and one untouched row, got %+v (plan %d)", result, len(plan))
			}
			if plan[0].change.status != tc.wantStatus || plan[0].change.confirmedVia != tc.wantVia {
				t.Errorf("status %s via %s, want %s via %s",
					plan[0].change.status, plan[0].change.confirmedVia, tc.wantStatus, tc.wantVia)
			}
		})
	}
}

// confirmChanged never overrides a status the file states itself.
func TestComputeReimportDiff_ConfirmChangedKeepsFileStatus(t *testing.T) {
	rows := rowsFromFixtures(rowSpec{key: "a", status: db.TranslationStatusNeedsReview, activeText: "Old"})
	incoming := []parser.Segment{{Key: "a", Target: "New", Meta: &parser.SegmentMeta{StatusKnown: true}}}
	_, plan := computeReimportDiff(rows, incoming, diffOptions{confirmChanged: true})
	if len(plan) != 1 || plan[0].change.status != db.TranslationStatusNeedsReview {
		t.Fatalf("a file that states an unconfirmed status must stay in review, got %+v", plan)
	}
}

// The preview lists each change with its segment number (the row's place in
// the file), the source, old and new text as chip text, and both statuses.
func TestComputeReimportDiff_PreviewRows(t *testing.T) {
	rows := rowsFromFixtures(
		rowSpec{key: "a", status: db.TranslationStatusApproved, activeText: "Same"},
		rowSpec{key: "b", status: db.TranslationStatusApproved, activeText: "Save it", activeRich: `<g id="1">Save</g> it`},
	)
	rows[1].SourceText = "Save it"
	src := `<g id="1">Save</g> it`
	rows[1].SourceRichText = &src
	incoming := []parser.Segment{
		{Key: "a", Target: "Same"},
		{Key: "b", Target: "Speichern", TargetRichText: `<g id="1">Speichern</g>`},
	}
	result, _ := computeReimportDiff(rows, incoming, diffOptions{force: true})
	if len(result.Changes) != 1 {
		t.Fatalf("want one changed row, got %+v", result.Changes)
	}
	got := result.Changes[0]
	want := ReimportChangeRow{
		Key: "b", Number: "2", Source: "<1>Save</1> it", OldText: "<1>Save</1> it", NewText: "<1>Speichern</1>",
		OldStatus: "approved", NewStatus: "needs_review",
	}
	if got != want {
		t.Errorf("preview row\n got %+v\nwant %+v", got, want)
	}
}

// The preview list is capped; the count is not.
func TestComputeReimportDiff_PreviewCapped(t *testing.T) {
	n := MaxChangesListed + 5
	specs := make([]rowSpec, n)
	incoming := make([]parser.Segment, n)
	for i := range specs {
		key := fmt.Sprintf("k%d", i)
		specs[i] = rowSpec{key: key, status: db.TranslationStatusNeedsReview, activeText: "old"}
		incoming[i] = parser.Segment{Key: key, Target: "new"}
	}
	result, _ := computeReimportDiff(rowsFromFixtures(specs...), incoming, diffOptions{})
	if result.Updated != n || len(result.Changes) != MaxChangesListed || !result.ChangesTruncated {
		t.Errorf("updated %d, listed %d, truncated %v; want %d, %d, true",
			result.Updated, len(result.Changes), result.ChangesTruncated, n, MaxChangesListed)
	}
}

// A row the reader refused is neither changed nor missing; the result lists
// it once, with its reason.
func TestComputeReimportDiff_RejectedRowIsNotMissing(t *testing.T) {
	rows := rowsFromFixtures(
		rowSpec{key: "a", status: db.TranslationStatusNeedsReview, activeText: "Old"},
		rowSpec{key: "b", status: db.TranslationStatusNeedsReview, activeText: "Old"},
	)
	rejected := []RejectedRow{{Key: "b", Number: "2", Reason: reviewdoc.RejectTags}, {Number: "9", Reason: reviewdoc.RejectUnknownRow}}
	result, plan := computeReimportDiff(rows, []parser.Segment{{Key: "a", Target: "New"}},
		diffOptions{rejected: rejectedKeys(rejected)})
	result.addRejected(rejected)
	if result.MissingFromUpload != 0 || result.Updated != 1 || len(plan) != 1 {
		t.Errorf("rejected row counted wrong: %+v", result)
	}
	if result.Rejected != 2 || len(result.RejectedRows) != 2 || result.RejectedRows[0].Reason != reviewdoc.RejectTags {
		t.Errorf("rejected rows not reported: %+v", result.RejectedRows)
	}
}

// A change taken back at apply time (another user opened the row) leaves the
// preview list too.
func TestReimportResult_UnplanDropsPreviewRow(t *testing.T) {
	rows := rowsFromFixtures(
		rowSpec{key: "a", status: db.TranslationStatusNeedsReview, activeText: "Old"},
		rowSpec{key: "b", status: db.TranslationStatusNeedsReview, activeText: "Old"},
	)
	result, plan := computeReimportDiff(rows, []parser.Segment{{Key: "a", Target: "New"}, {Key: "b", Target: "New"}}, diffOptions{})
	result.unplan(plan[0])
	if len(result.Changes) != 1 || result.Changes[0].Key != "b" || result.SkippedHeld != 1 {
		t.Errorf("after unplan: changes %+v, held %d", result.Changes, result.SkippedHeld)
	}
}

// The preview lists the changes as a JSON array the UI reads; a file that
// changes nothing must send an empty list, never null.
func TestComputeReimportDiff_NoChangeSendsAnEmptyList(t *testing.T) {
	rows := rowsFromFixtures(rowSpec{key: "a", status: db.TranslationStatusNeedsReview, activeText: "Same"})
	incoming := []parser.Segment{{Key: "a", Target: "Same"}}

	result, _ := computeReimportDiff(rows, incoming, diffOptions{})
	body, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), `"changes":[]`) {
		t.Errorf("result JSON = %s, want \"changes\":[]", body)
	}
}

// The snapshot names the approvals and locks of the rows the file matches: an
// apply checks it so nothing that changed after the preview is overwritten
// unseen, while work elsewhere in the file does not hold the import up.
func TestComputeReimportDiff_SnapshotFollowsApprovalsAndLocks(t *testing.T) {
	incoming := []parser.Segment{{Key: "a", Target: "New"}}
	snapshot := func(specs ...rowSpec) string {
		result, _ := computeReimportDiff(rowsFromFixtures(specs...), incoming, diffOptions{})
		return result.Snapshot
	}
	draft := func(key string) rowSpec { return rowSpec{key: key, status: db.TranslationStatusNeedsReview} }
	base := snapshot(draft("a"), draft("b"))
	if base == "" {
		t.Fatal("no snapshot")
	}
	if again := snapshot(draft("a"), draft("b")); again != base {
		t.Errorf("same rows, other snapshot: %s vs %s", again, base)
	}
	if approved := snapshot(rowSpec{key: "a", status: db.TranslationStatusApproved}, draft("b")); approved == base {
		t.Error("an approval of a matched row does not change the snapshot")
	}
	if locked := snapshot(rowSpec{key: "a", status: db.TranslationStatusNeedsReview, locked: true}, draft("b")); locked == base {
		t.Error("a lock of a matched row does not change the snapshot")
	}
	// A person confirming an AI approval makes it an approval force overwrites;
	// an AI approval alone is not one.
	autoApproved := snapshot(rowSpec{key: "a", status: db.TranslationStatusAutoApproved}, draft("b"))
	if autoApproved != base {
		t.Error("an AI approval of a matched row changes the snapshot, though force does not decide over it")
	}
	if confirmed := snapshot(rowSpec{key: "a", status: db.TranslationStatusApproved}, draft("b")); confirmed == autoApproved {
		t.Error("a person confirming an AI-approved matched row does not change the snapshot")
	}
	if elsewhere := snapshot(draft("a"), rowSpec{key: "b", status: db.TranslationStatusApproved, locked: true}); elsewhere != base {
		t.Error("an approval or lock of a row the file does not match changes the snapshot")
	}
}
