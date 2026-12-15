package translation_test

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/ptr"
	"openloc/internal/testutil"
)

// changedSegment is one entry of a replace's `changed`, as the browser reads it.
type changedSegment struct {
	TranslationID int64   `json:"translation_id"`
	Text          string  `json:"text"`
	RichText      *string `json:"rich_text"`
	UpdatedAt     string  `json:"updated_at"`
}

func (f *frFixture) replaceChanged(t *testing.T, body map[string]any) []changedSegment {
	t.Helper()
	rec := testutil.DoRequest(t, f.router, "POST", fmt.Sprintf("/api/jobs/%d/find-replace", f.job.ID), body, f.userID, f.tenantID)
	testutil.AssertStatus(t, rec, http.StatusOK)
	var resp struct {
		Data struct {
			Changed []changedSegment `json:"changed"`
			FileID  int64            `json:"file_id"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &resp)
	if resp.Data.FileID != f.fileID {
		t.Errorf("file_id = %d, want the job's file %d", resp.Data.FileID, f.fileID)
	}
	return resp.Data.Changed
}

// A replace returns every segment it wrote with the text and tags from before
// the write, and the updated_at the write gave it. Segments it left alone —
// no match, locked, a match across a tag — are not in the list.
func TestIntegrationFindReplace_ReturnsWhatItChanged(t *testing.T) {
	f := newFRFixture(t)
	plain := f.row(t, f.fileID, "Hello World", nil, db.TranslationStatusApproved)
	tagged := f.row(t, f.fileID, "Hello there", ptr.To(`<g id="1">Hello</g> there`), db.TranslationStatusNeedsReview)
	f.row(t, f.fileID, "Hello across", ptr.To(`<g id="1">Hel</g>lo across`), db.TranslationStatusNeedsReview)
	locked := f.row(t, f.fileID, "Hello locked", nil, db.TranslationStatusApproved)
	f.row(t, f.fileID, "Goodbye", nil, db.TranslationStatusNeedsReview)
	if _, err := f.pool.Exec(context.Background(), "UPDATE translations SET locked = true WHERE id = $1", locked); err != nil {
		t.Fatal(err)
	}

	changed := f.replaceChanged(t, map[string]any{"find": "Hello", "replace": "Hola", "case_sensitive": true})

	byID := map[int64]changedSegment{}
	for _, c := range changed {
		byID[c.TranslationID] = c
	}
	if len(changed) != 2 || len(byID) != 2 {
		t.Fatalf("changed = %+v, want exactly the plain and the tagged row", changed)
	}
	if c := byID[plain]; c.Text != "Hello World" || c.RichText != nil {
		t.Errorf("plain row before = %q / %v, want the text before the replace and no tags", c.Text, testutil.Show(c.RichText))
	}
	if c := byID[tagged]; c.Text != "Hello there" || c.RichText == nil || *c.RichText != `<g id="1">Hello</g> there` {
		t.Errorf("tagged row before = %q / %v, want the tagged form before the replace", c.Text, testutil.Show(c.RichText))
	}
	for _, id := range []int64{plain, tagged} {
		var stored time.Time
		if err := f.pool.QueryRow(context.Background(), "SELECT updated_at FROM translations WHERE id = $1", id).Scan(&stored); err != nil {
			t.Fatal(err)
		}
		got, err := time.Parse(time.RFC3339Nano, byID[id].UpdatedAt)
		if err != nil || !got.Equal(stored) {
			t.Errorf("row %d updated_at = %q (%v), want the write's %s", id, byID[id].UpdatedAt, err, stored)
		}
	}
}

// Undo is the batch draft save fed back with `changed`: each segment gets its
// old text and tags back as a draft. A segment someone edited after the
// replace no longer has the updated_at the replace gave it, so it comes back
// as a conflict and keeps the newer edit.
func TestIntegrationFindReplace_UndoThroughBatchDraft(t *testing.T) {
	f := newFRFixture(t)
	plain := f.row(t, f.fileID, "Hello World", nil, db.TranslationStatusApproved)
	tagged := f.row(t, f.fileID, "Hello there", ptr.To(`<g id="1">Hello</g> there`), db.TranslationStatusNeedsReview)
	edited := f.row(t, f.fileID, "Hello again", nil, db.TranslationStatusNeedsReview)

	changed := f.replaceChanged(t, map[string]any{"find": "Hello", "replace": "Hola", "case_sensitive": true})
	if len(changed) != 3 {
		t.Fatalf("changed = %+v, want 3 rows", changed)
	}
	if _, err := f.pool.Exec(context.Background(),
		"UPDATE translations SET active_text = 'Edited since', updated_at = now() WHERE id = $1", edited); err != nil {
		t.Fatal(err)
	}

	fixes := make([]map[string]any, 0, len(changed))
	for _, c := range changed {
		fixes = append(fixes, map[string]any{
			"translation_id": c.TranslationID, "human_text": c.Text, "human_rich_text": c.RichText,
			"expected_updated_at": c.UpdatedAt,
		})
	}
	rec := testutil.DoRequest(t, f.router, "PUT", fmt.Sprintf("/api/files/%d/translations/batch-draft", f.fileID),
		map[string]any{"fixes": fixes}, f.userID, f.tenantID)
	testutil.AssertStatus(t, rec, http.StatusOK)
	var resp struct {
		Data struct {
			Applied   []struct{ ID int64 } `json:"applied"`
			Conflicts []int64              `json:"conflicts"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &resp)
	if len(resp.Data.Applied) != 2 || len(resp.Data.Conflicts) != 1 || resp.Data.Conflicts[0] != edited {
		t.Fatalf("undo = %d applied, conflicts %v; want 2 applied and [%d]", len(resp.Data.Applied), resp.Data.Conflicts, edited)
	}

	if got := f.read(t, plain); *got.text != "Hello World" || got.rich != nil || got.status != db.TranslationStatusNeedsReview {
		t.Errorf("plain row = %q / %v / %s, want its old text back as a draft", *got.text, testutil.Show(got.rich), got.status)
	}
	if got := f.read(t, tagged); *got.text != "Hello there" || got.rich == nil || *got.rich != `<g id="1">Hello</g> there` {
		t.Errorf("tagged row = %q / %v, want its old tagged form back", *got.text, testutil.Show(got.rich))
	}
	if got := f.read(t, edited); *got.text != "Edited since" {
		t.Errorf("edited row = %q, want the edit made after the replace kept", *got.text)
	}
}
