package pipeline

import (
	"context"
	"fmt"

	db "openloc/internal/database/sqlcgen"
)

// CopyTagOnlyTargets gives every untranslated, unlocked tag-only segment of
// one job its source tags as the target, a draft with origin file_import
// (CopyTagOnlyTargets in internal/translation/queries.sql). ids narrows it to
// a selection (nil = every row); a row a user other than actor holds is left
// alone; lockedSegments are the segments the uploaded file locks. The upload
// and pre-translation both run it.
func CopyTagOnlyTargets(ctx context.Context, q db.Querier, fileID int64, lang string, ids, lockedSegments []int64, actor *int64) error {
	if lockedSegments == nil {
		lockedSegments = []int64{}
	}
	if _, err := q.CopyTagOnlyTargets(ctx, db.CopyTagOnlyTargetsParams{
		FileID: fileID, TargetLanguage: lang, Ids: ids, LockedSegmentIds: lockedSegments,
		ActorID: actor, CreatedBy: actor,
	}); err != nil {
		return fmt.Errorf("copy tag-only targets (%s): %w", lang, err)
	}
	return nil
}
