package file

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"openloc/internal/auth"
	"openloc/internal/comments"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/ptr"
	"openloc/internal/textutil"
)

// Limits on what a review file's comment may store. The author column allows
// 200 characters; a comment longer than maxImportedCommentRunes is cut.
const (
	maxExternalAuthorRunes  = 200
	maxImportedCommentRunes = 10000
)

// importedCommentRow is one element of InsertImportedComments' @rows.
type importedCommentRow struct {
	TranslationID  int64  `json:"translation_id"`
	Content        string `json:"content"`
	ExternalAuthor string `json:"external_author"`
}

// importComments adds req.Comments to the rows they name, as comments of the
// importer naming the reviewer, and returns how many were added. A comment on
// a key the file does not have, or one already on the segment, is skipped. A
// dry run adds them in a savepoint it rolls back, so its count is the apply's.
func importComments(ctx context.Context, tx pgx.Tx, rows []db.ListTranslationsByFileForReimportRow, req ReimportRequest, dryRun bool) (int, error) {
	if len(req.Comments) == 0 {
		return 0, nil
	}
	ids := make(map[string]int64, len(rows))
	for _, r := range rows {
		if k := ptr.Deref(r.SegmentKey); k != "" {
			ids[k] = r.TranslationID
		}
	}
	var in []importedCommentRow
	for _, c := range req.Comments {
		id, ok := ids[c.Key]
		// A token typed in Word mentions nobody.
		text := textutil.ClipRunes(comments.PlainText(strings.TrimSpace(c.Text)), maxImportedCommentRunes)
		if !ok || text == "" {
			continue
		}
		author := strings.TrimSpace(c.Author)
		if author == "" {
			author = strings.TrimSpace(req.Reviewer)
		}
		in = append(in, importedCommentRow{
			TranslationID: id, Content: text, ExternalAuthor: textutil.ClipRunes(author, maxExternalAuthorRunes),
		})
	}
	in, err := withoutTeamMentions(ctx, db.New(tx), req.TenantID, in)
	if err != nil {
		return 0, err
	}
	if len(in) == 0 {
		return 0, nil
	}
	raw, err := json.Marshal(in)
	if err != nil {
		return 0, fmt.Errorf("encode imported comments: %w", err)
	}
	params := db.InsertImportedCommentsParams{
		Rows: raw, UserID: req.EditedBy, VendorTenantID: auth.ActingVendorID(ctx),
	}
	if !dryRun {
		n, err := db.New(tx).InsertImportedComments(ctx, params)
		if err != nil {
			return 0, fmt.Errorf("add imported comments: %w", err)
		}
		return int(n), nil
	}
	sp, err := tx.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("open comment preview savepoint: %w", err)
	}
	n, err := db.New(sp).InsertImportedComments(ctx, params)
	if rbErr := sp.Rollback(ctx); err == nil && rbErr != nil {
		err = rbErr
	}
	if err != nil {
		return 0, fmt.Errorf("count imported comments: %w", err)
	}
	return int(n), nil
}

// withoutTeamMentions drops the incoming comments that are a comment the
// segment has or had with a mention in it. The file shows such a comment with
// the person's name, so it is known again by its text with today's names; one
// whose person was renamed since the export comes back as the reviewer's.
func withoutTeamMentions(ctx context.Context, q db.Querier, tenantID int64, in []importedCommentRow) ([]importedCommentRow, error) {
	ids := make([]int64, 0, len(in))
	seen := make(map[int64]bool, len(in))
	for _, c := range in {
		if !seen[c.TranslationID] {
			seen[c.TranslationID] = true
			ids = append(ids, c.TranslationID)
		}
	}
	if len(ids) == 0 {
		return in, nil
	}
	stored, err := q.ListMentionCommentsByTranslationIDs(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("list comments with mentions: %w", err)
	}
	if len(stored) == 0 {
		return in, nil
	}
	contents := make([]string, len(stored))
	for i, c := range stored {
		contents[i] = c.Content
	}
	shown, err := comments.NewService(q).RenderAll(ctx, tenantID, contents)
	if err != nil {
		return nil, fmt.Errorf("name the mentions of stored comments: %w", err)
	}
	type key struct {
		translationID int64
		text          string
	}
	team := make(map[key]bool, len(stored))
	for i, c := range stored {
		team[key{c.TranslationID, sameSpacing(shown[i])}] = true
	}
	out := in[:0]
	for _, c := range in {
		if !team[key{c.TranslationID, sameSpacing(c.Content)}] {
			out = append(out, c)
		}
	}
	return out, nil
}

// sameSpacing is s with every run of white space as one space and none at
// the ends, as InsertImportedComments compares comments.
func sameSpacing(s string) string {
	return strings.Join(strings.Fields(s), " ")
}
