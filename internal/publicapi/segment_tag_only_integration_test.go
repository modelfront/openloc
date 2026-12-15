package publicapi_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"openloc/internal/ptr"
	"openloc/internal/publicapi"
	"openloc/internal/testutil"
)

// A v1 confirm with no text confirms a tag-only segment's tags-only target as
// it stands. The same confirm of a segment with text and no target, or one
// sending empty text, is refused with 400, never a server error.
func TestIntegrationV1_ConfirmTagOnlySegment(t *testing.T) {
	pool, q, router, cleanup := newRouterWithPool(t)
	defer cleanup()
	f := newFixture(t, q, router, "SegTagOnly")
	ctx := context.Background()
	id := f.ids["translationID"]
	seg := fmt.Sprintf("%s/%d", f.path("/jobs/{jobID}/segments"), id)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}

	// A segment with text and no target: nothing to confirm.
	exec(`UPDATE translations SET active_text = NULL, active_rich_text = NULL WHERE id = $1`, id)
	rec := f.client.do(http.MethodPost, seg+"/confirm", map[string]any{}, f.key(t, "owner"))
	wantStatus(t, rec, http.StatusBadRequest)

	const tags = `<x id="1"></x>`
	exec(`UPDATE segments SET source_text = '', source_rich_text = $2
		WHERE id = (SELECT segment_id FROM translations WHERE id = $1)`, id, tags)
	exec(`UPDATE translations SET active_text = '', active_rich_text = $2 WHERE id = $1`, id, tags)
	rec = f.client.do(http.MethodPost, seg+"/confirm", map[string]any{"text": ""}, f.key(t, "owner"))
	wantStatus(t, rec, http.StatusBadRequest)

	rec = f.client.do(http.MethodPost, seg+"/confirm", map[string]any{}, f.key(t, "owner"))
	wantStatus(t, rec, http.StatusOK)
	got, err := q.GetTranslation(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != "approved" || ptr.Deref(got.ActiveText) != "" || ptr.Deref(got.ActiveRichText) != tags {
		t.Fatalf("confirm: status %s, text %v, rich %v; want approved with the tags", got.Status, got.ActiveText, got.ActiveRichText)
	}
}

// The v1 segment list shows a tag-only segment's tags and a target of tags
// alone; a draft with text "" and rich_text saves one on a tag-only segment
// only, as a 400 field error elsewhere, and rich_text with text is refused.
func TestIntegrationV1_TagOnlySegmentReadAndDraft(t *testing.T) {
	pool, q, router, cleanup := newRouterWithPool(t)
	defer cleanup()
	f := newFixture(t, q, router, "SegTagOnlyRW")
	ctx := context.Background()
	id := f.ids["translationID"]
	base := f.path("/jobs/{jobID}/segments")
	seg := fmt.Sprintf("%s/%d", base, id)
	const tags = `<x id="1"></x>`

	rec := f.client.do(http.MethodPut, seg+"/draft", map[string]any{"text": "", "rich_text": tags}, f.key(t, "owner"))
	wantStatus(t, rec, http.StatusBadRequest)
	rec = f.client.do(http.MethodPut, seg+"/draft", map[string]any{"text": "Hallo", "rich_text": tags}, f.key(t, "owner"))
	wantStatus(t, rec, http.StatusBadRequest)

	if _, err := pool.Exec(ctx, `UPDATE segments SET source_text = '', source_rich_text = $2
		WHERE id = (SELECT segment_id FROM translations WHERE id = $1)`, id, tags); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE translations SET active_text = NULL, active_rich_text = NULL WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	rec = f.client.do(http.MethodPut, seg+"/draft", map[string]any{"text": "", "rich_text": tags}, f.key(t, "owner"))
	wantStatus(t, rec, http.StatusOK)
	saved := testutil.DecodeData[publicapi.SegmentState](t, rec)
	if saved.TargetText == nil || *saved.TargetText != "" || ptr.Deref(saved.TargetRichText) != tags {
		t.Fatalf("draft = %+v, want the tags as target", saved)
	}

	rec = f.client.do(http.MethodGet, base, nil, f.key(t, "owner"))
	wantStatus(t, rec, http.StatusOK)
	segs := testutil.DecodeData[[]publicapi.Segment](t, rec)
	if len(segs) != 1 || ptr.Deref(segs[0].SourceRichText) != tags || segs[0].TargetText == nil || ptr.Deref(segs[0].TargetRichText) != tags {
		t.Fatalf("segments = %+v, want the tag-only segment's tags", segs)
	}
}

// errorField is the field a v1 error names.
func errorField(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var env struct {
		Error struct{ Field string } `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode error body %q: %v", rec.Body.String(), err)
	}
	return env.Error.Field
}

// A v1 confirm with text "" and rich_text confirms a tag-only segment's tags;
// on a text segment it is a 400 on text, and rich_text with words a 400 on
// rich_text.
func TestIntegrationV1_ConfirmTagOnlyWithRichText(t *testing.T) {
	pool, q, router, cleanup := newRouterWithPool(t)
	defer cleanup()
	f := newFixture(t, q, router, "SegTagOnlyConfirmRich")
	ctx := context.Background()
	id := f.ids["translationID"]
	seg := fmt.Sprintf("%s/%d", f.path("/jobs/{jobID}/segments"), id)
	const tags = `<x id="1"></x>`

	rec := f.client.do(http.MethodPost, seg+"/confirm", map[string]any{"text": "", "rich_text": tags}, f.key(t, "owner"))
	wantStatus(t, rec, http.StatusBadRequest)
	if got := errorField(t, rec); got != "text" {
		t.Errorf("tags-only confirm on a text segment: field %q, want text", got)
	}
	rec = f.client.do(http.MethodPost, seg+"/confirm", map[string]any{"text": "Hallo", "rich_text": tags}, f.key(t, "owner"))
	wantStatus(t, rec, http.StatusBadRequest)
	if got := errorField(t, rec); got != "rich_text" {
		t.Errorf("rich_text with words: field %q, want rich_text", got)
	}

	if _, err := pool.Exec(ctx, `UPDATE segments SET source_text = '', source_rich_text = $2
		WHERE id = (SELECT segment_id FROM translations WHERE id = $1)`, id, tags); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE translations SET active_text = NULL, active_rich_text = NULL WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	rec = f.client.do(http.MethodPost, seg+"/confirm", map[string]any{"text": "", "rich_text": tags}, f.key(t, "owner"))
	wantStatus(t, rec, http.StatusOK)
	got, err := q.GetTranslation(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != "approved" || got.ActiveText == nil || *got.ActiveText != "" || ptr.Deref(got.ActiveRichText) != tags {
		t.Fatalf("confirm: status %s, text %v, rich %v; want approved with the tags", got.Status, got.ActiveText, got.ActiveRichText)
	}
}
