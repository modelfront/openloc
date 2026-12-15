package mcp_test

import (
	"context"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/ptr"
)

// tagOnlyMCP is a job whose first segment is made only of tags (no source
// text) and has no target, and whose second is a text segment with no target.
type tagOnlyMCP struct {
	f             *fixture
	s             sessionT
	tagOnly, text int64
}

const mcpTags = `<x id="1"></x>`

func newTagOnlyMCP(t *testing.T) tagOnlyMCP {
	t.Helper()
	f := newFixture(t)
	s := connect(t, f.url, writeToken(t, f, f.tenantA.ID, f.ownerA.ID))
	tagOnly, _ := firstTranslation(t, s, f.jobA.ID)
	text := secondTranslation(t, s, f.jobA.ID)
	ctx := context.Background()
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`UPDATE segments SET source_text = '', source_rich_text = $2 WHERE id = (SELECT segment_id FROM translations WHERE id = $1)`, []any{tagOnly, mcpTags}},
		{`UPDATE translations SET active_text = NULL, active_rich_text = NULL WHERE id = ANY($1)`, []any{[]int64{tagOnly, text}}},
	} {
		if _, err := f.pool.Exec(ctx, q.sql, q.args...); err != nil {
			t.Fatal(err)
		}
	}
	return tagOnlyMCP{f: f, s: s, tagOnly: tagOnly, text: text}
}

// openloc_list_segments shows a tag-only segment's tags and tells a target of
// tags alone from no target.
func TestIntegrationMCPListSegmentsShowsTags(t *testing.T) {
	m := newTagOnlyMCP(t)
	if _, err := m.f.pool.Exec(context.Background(), `UPDATE translations SET active_text = '', active_rich_text = $2 WHERE id = $1`, m.tagOnly, mcpTags); err != nil {
		t.Fatal(err)
	}
	var out struct {
		Segments []struct {
			TranslationID  int64  `json:"translation_id"`
			SourceText     string `json:"source_text"`
			SourceRichText string `json:"source_rich_text"`
			TargetText     string `json:"target_text"`
			TargetRichText string `json:"target_rich_text"`
			HasTarget      bool   `json:"has_target"`
		} `json:"segments"`
	}
	if isErr, text := callTool(t, m.s, "openloc_list_segments", map[string]any{"job_id": m.f.jobA.ID}, &out); isErr {
		t.Fatalf("list_segments: %s", text)
	}
	seen := 0
	for _, seg := range out.Segments {
		switch seg.TranslationID {
		case m.tagOnly:
			seen++
			if seg.SourceText != "" || seg.SourceRichText != mcpTags || seg.TargetText != "" || seg.TargetRichText != mcpTags || !seg.HasTarget {
				t.Errorf("tag-only segment = %+v, want its tags as source and target", seg)
			}
		case m.text:
			seen++
			if seg.HasTarget || seg.TargetRichText != "" {
				t.Errorf("untranslated segment = %+v, want has_target false", seg)
			}
		}
	}
	if seen != 2 {
		t.Fatalf("listed %d of the two segments", seen)
	}
}

// openloc_save_draft and openloc_save_drafts_batch save a target of tags
// alone on a tag-only segment and refuse one on a text segment.
func TestIntegrationMCPDraftTagsOnlyTarget(t *testing.T) {
	m := newTagOnlyMCP(t)
	read := func(id int64) db.Translation {
		t.Helper()
		return readTranslation(t, m.f, m.f.tenantA.ID, id)
	}

	if isErr, text := callTool(t, m.s, "openloc_save_draft", map[string]any{"translation_id": m.tagOnly, "text": "", "rich_text": mcpTags}, nil); isErr {
		t.Fatalf("draft tags-only on a tag-only segment: %s", text)
	}
	if got := read(m.tagOnly); ptr.Deref(got.ActiveText) != "" || got.ActiveText == nil || ptr.Deref(got.ActiveRichText) != mcpTags {
		t.Errorf("tag-only draft stored %v / %v", got.ActiveText, got.ActiveRichText)
	}
	if isErr, _ := callTool(t, m.s, "openloc_save_draft", map[string]any{"translation_id": m.text, "text": "", "rich_text": mcpTags}, nil); !isErr {
		t.Error("a text segment took a target of tags alone")
	}
	if isErr, _ := callTool(t, m.s, "openloc_save_draft", map[string]any{"translation_id": m.text, "text": "Hallo", "rich_text": mcpTags}, nil); !isErr {
		t.Error("rich_text with text was accepted")
	}

	var res struct {
		Applied []struct {
			TranslationID int64 `json:"translation_id"`
		} `json:"applied"`
		Rejected []int64 `json:"rejected"`
	}
	if _, err := m.f.pool.Exec(context.Background(), `UPDATE translations SET active_text = NULL, active_rich_text = NULL WHERE id = $1`, m.tagOnly); err != nil {
		t.Fatal(err)
	}
	if isErr, text := callTool(t, m.s, "openloc_save_drafts_batch", map[string]any{"job_id": m.f.jobA.ID, "drafts": []map[string]any{
		{"translation_id": m.tagOnly, "text": "", "rich_text": mcpTags},
		{"translation_id": m.text, "text": "", "rich_text": mcpTags},
	}}, &res); isErr {
		t.Fatalf("save_drafts_batch: %s", text)
	}
	if len(res.Applied) != 1 || res.Applied[0].TranslationID != m.tagOnly || len(res.Rejected) != 1 || res.Rejected[0] != m.text {
		t.Errorf("batch = %+v, want the tag-only one applied and the text one rejected", res)
	}
	if got := read(m.tagOnly); ptr.Deref(got.ActiveRichText) != mcpTags {
		t.Errorf("batch stored rich %v", got.ActiveRichText)
	}
}
