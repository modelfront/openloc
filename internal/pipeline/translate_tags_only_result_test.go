package pipeline

import (
	"context"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/mt"
	"openloc/internal/ptr"
)

// tagsOnlyEngine is a tag-aware engine that answers a tagged text with its
// tags and no words, and a plain text with a translation.
type tagsOnlyEngine struct{}

func (tagsOnlyEngine) Name() string { return "tags-only" }
func (tagsOnlyEngine) Translate(ctx context.Context, req mt.TranslateRequest) ([]mt.TranslateResult, error) {
	return prefixEngine{}.Translate(ctx, req)
}
func (tagsOnlyEngine) TranslateTagged(_ context.Context, req mt.TranslateRequest) ([]mt.TranslateResult, error) {
	out := make([]mt.TranslateResult, len(req.Texts))
	for i := range req.Texts {
		out[i] = mt.TranslateResult{Text: `<x id="1"></x>`}
	}
	return out, nil
}

// An MT result of tags alone translates nothing of a source with text: the
// row is not written and not counted.
func TestTranslateFile_TagsOnlyMTResultLeavesRowUntranslated(t *testing.T) {
	mq := newMockQuerier()
	mq.addFileProject(1, 10, nil, "en", []string{"de"})
	mq.untranslated[1] = []db.ListUntranslatedByFileRow{
		{ID: 100, SegmentID: 1, TargetLanguage: "de", SourceText: "Hello ", SourceRichText: ptr.To(`Hello <x id="1"></x>`)},
		{ID: 101, SegmentID: 2, TargetLanguage: "de", SourceText: "World"},
	}
	svc := newService(mq, &passthroughTxRunner{q: mq}, nil, fixedEngine(tagsOnlyEngine{}))

	out, err := svc.TranslateFile(context.Background(), 1, 1, "en", "de", nil, FullPipeline)
	if err != nil {
		t.Fatalf("TranslateFile: %v", err)
	}
	if len(mq.updateMTCalls) != 1 || mq.updateMTCalls[0].ID != 101 {
		t.Fatalf("MT writes = %+v, want only the plain row 101", mq.updateMTCalls)
	}
	if out.MTTranslated != 1 {
		t.Errorf("MTTranslated = %d, want 1", out.MTTranslated)
	}
}
