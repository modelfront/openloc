package translation

import (
	"context"
	"errors"
	"fmt"
	"strings"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/parser"
	"openloc/internal/ptr"
)

// ErrEmptyTarget: a write with no text. Only a segment made of tags alone may
// take a target that is its tags alone; every other target needs text.
var ErrEmptyTarget = errors.New("human_text is required")

// ErrRichTextWithText: an API or assistant write sent rich text with words.
// Those writes take plain text; rich text is only the tags of a tag-only
// segment's target, sent with empty text.
var ErrRichTextWithText = errors.New("rich_text is only for a segment made only of tags: send it with empty text")

// segmentGetter is the one read CheckTarget needs.
type segmentGetter interface {
	GetSegment(ctx context.Context, id int64) (db.Segment, error)
}

// CheckTarget returns the text to store for a write of text and rich on t,
// or ErrEmptyTarget. A target with no text is allowed only when it holds
// tags and t's segment is tag-only; it is stored as '' with the tags in the
// rich text (the translations_empty_target_has_tags rule). Every write path
// (editor, batch draft, API, assistant) checks through it.
func CheckTarget(ctx context.Context, q segmentGetter, t db.Translation, text string, rich *string) (string, error) {
	if strings.TrimSpace(text) != "" {
		return text, nil
	}
	// Tags alone: text hidden in the rich text (a run outside the tags, or
	// in a <g>) would be exported while the row reads as having none.
	if !parser.TagOnly(text, ptr.Deref(rich)) || strings.TrimSpace(parser.RichVisibleText(ptr.Deref(rich))) != "" {
		return "", ErrEmptyTarget
	}
	// Unscoped by signature; the translation was loaded tenant-scoped.
	seg, err := q.GetSegment(ctx, t.SegmentID)
	if err != nil {
		return "", fmt.Errorf("get segment: %w", err)
	}
	if !parser.TagOnly(seg.SourceText, ptr.Deref(seg.SourceRichText)) {
		return "", ErrEmptyTarget
	}
	return "", nil
}

// CheckTarget is CheckTarget on the service's queries.
func (s *Service) CheckTarget(ctx context.Context, t db.Translation, text string, rich *string) (string, error) {
	return CheckTarget(ctx, s.queries, t, text, rich)
}

// APIRichText is the rich text a plain-text write (the customer API, the
// assistant) stores: the caller's rich text when the write has no text (a
// tag-only segment's tags, checked by CheckTarget), else kept — the row's
// own tags for unchanged text, or nil. Rich text sent with words is
// ErrRichTextWithText.
func APIRichText(text string, rich, kept *string) (*string, error) {
	if rich == nil || *rich == "" {
		return kept, nil
	}
	if strings.TrimSpace(text) != "" {
		return nil, ErrRichTextWithText
	}
	return rich, nil
}
