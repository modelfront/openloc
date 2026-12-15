package mcp_test

import (
	"context"
	"strings"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/ptr"
)

// The assistant's confirm with no text confirms a tag-only segment's
// tags-only target as it stands, tags kept. On a segment with text and no
// target it is refused with a tool error, never a server error.
func TestIntegrationMCPConfirmTagOnlySegment(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	s := connect(t, f.url, writeToken(t, f, f.tenantA.ID, f.ownerA.ID))
	translationID, _ := firstTranslation(t, s, f.jobA.ID)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := f.pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	args := map[string]any{"translation_id": translationID}

	exec(`UPDATE translations SET active_text = NULL, active_rich_text = NULL WHERE id = $1`, translationID)
	if isErr, _ := confirmedCall(t, s, "openloc_confirm_translation", args, nil); !isErr {
		t.Fatal("confirmed a segment with text and no target")
	}

	// A stored target of blanks has no text to confirm either: a tool error
	// that says so, not an internal one.
	exec(`UPDATE translations SET active_text = '  ', active_rich_text = NULL WHERE id = $1`, translationID)
	if isErr, text := confirmedCall(t, s, "openloc_confirm_translation", args, nil); !isErr || !strings.Contains(text, "no translation to confirm") {
		t.Fatalf("confirm of a blank target: isErr=%v %q, want the no-translation tool error", isErr, text)
	}

	const tags = `<x id="1"></x>`
	exec(`UPDATE segments SET source_text = '', source_rich_text = $2
		WHERE id = (SELECT segment_id FROM translations WHERE id = $1)`, translationID, tags)
	exec(`UPDATE translations SET active_text = '', active_rich_text = $2 WHERE id = $1`, translationID, tags)
	if isErr, text := confirmedCall(t, s, "openloc_confirm_translation", args, nil); isErr {
		t.Fatalf("confirm tags-only target: %s", text)
	}
	got := readTranslation(t, f, f.tenantA.ID, translationID)
	if got.Status != db.TranslationStatusApproved || ptr.Deref(got.ActiveText) != "" || ptr.Deref(got.ActiveRichText) != tags {
		t.Fatalf("confirm: status %s, text %v, rich %v; want approved with the tags", got.Status, got.ActiveText, got.ActiveRichText)
	}
}

// Clear previews a tag-only segment's tags-only target as a translation to
// clear.
func TestIntegrationMCPClearPreviewTagOnlyTarget(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	s := connect(t, f.url, writeToken(t, f, f.tenantA.ID, f.ownerA.ID))
	translationID, _ := firstTranslation(t, s, f.jobA.ID)
	const tags = `<x id="1"></x>`
	for _, sql := range []string{
		`UPDATE segments SET source_text = '', source_rich_text = $2 WHERE id = (SELECT segment_id FROM translations WHERE id = $1)`,
		`UPDATE translations SET active_text = '', active_rich_text = $2 WHERE id = $1`,
	} {
		if _, err := f.pool.Exec(ctx, sql, translationID, tags); err != nil {
			t.Fatal(err)
		}
	}
	var g guardedOut
	if isErr, text := callTool(t, s, "openloc_clear_segment", map[string]any{"translation_id": translationID}, &g); isErr {
		t.Fatalf("clear preview of a tags-only target: %s", text)
	}
	if g.Status != "needs_confirmation" || g.Preview == nil {
		t.Fatalf("want a preview, got %+v", g)
	}
}
