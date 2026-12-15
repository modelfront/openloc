// Package segmentedit splits and joins segments in one job (file + target
// language). A segment shared by every language of the file is never changed:
// the job gets language rows of its own (segments.target_language) and its
// translation moves onto them, so the file's other languages keep the import
// segmentation. Export folds the rows back into the file's original keys.
package segmentedit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"
	"unicode/utf16"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/hold"
	"openloc/internal/pipeline"
	"openloc/internal/taskedit"
)

// Service splits and joins the rows of a job.
type Service struct {
	q     db.Querier
	pool  *pgxpool.Pool
	guard *taskedit.Guard
	// storage holds the uploaded originals, which a join across sentences
	// reads as export does. nil refuses such a join.
	storage pipeline.FileStorage
}

func NewService(q db.Querier, pool *pgxpool.Pool, storage pipeline.FileStorage) *Service {
	return &Service{q: q, pool: pool, guard: taskedit.New(q, pool), storage: storage}
}

type row = db.ListJobEditRowsByTranslationsRow

// checkJob refuses an edit the pipeline or the job's current task does not
// allow. It returns the task the edit is recorded under.
func (s *Service) checkJob(ctx context.Context, job db.Job, tenantID int64) (taskedit.Decision, error) {
	if pipeline.IsPipelineRunning(job.Status, job.CurrentStep) {
		return taskedit.Decision{}, ErrPipelineRunning
	}
	return s.guard.Check(ctx, tenantID, taskedit.Ref{JobID: job.ID}, taskedit.Opts{NoReopen: true})
}

// markViewsChanged marks every view in progress the job is joined in as
// having a split or joined segment (its copy no longer matches the file, so
// it is never cancelled), and refuses a split, join or undo on a file of a
// view being cancelled: the cancel puts each segment back from the copy,
// and a new piece has none. The caller locked the job; the mark locks the
// views, so a cancel that flips one waits for this edit and then refuses,
// or this edit waits for the cancel and sees it.
func markViewsChanged(ctx context.Context, q db.Querier, jobID int64) error {
	views, err := q.MarkJobViewsSegmentsChanged(ctx, jobID)
	if err != nil {
		return fmt.Errorf("mark the job's views: %w", err)
	}
	for _, v := range views {
		if v.State == "cancelling" {
			return ErrViewCancelling
		}
	}
	return nil
}

// checkRow refuses a row that is locked, being pre-translated, held by
// another user, or outside the caller's open parts of a split task.
func (s *Service) checkRow(ctx context.Context, tenantID, userID int64, r row) error {
	switch {
	case r.OutsidePart:
		return taskedit.ErrOutsidePart
	case r.Locked:
		return ErrLocked
	case r.InFlightPhase.Valid:
		return ErrInFlight
	}
	held, err := hold.HeldByOther(ctx, s.q, tenantID, r.TranslationID, userID)
	if err != nil {
		return err
	}
	if held != nil {
		return held
	}
	return nil
}

// explainMissedWrite says why a guarded write matched no row: another user
// holds it, or it changed since the editor read it.
func (s *Service) explainMissedWrite(ctx context.Context, tenantID, userID, translationID int64) error {
	held, err := hold.HeldByOther(ctx, s.q, tenantID, translationID, userID)
	if err != nil {
		return err
	}
	if held != nil {
		return held
	}
	return ErrConflict
}

// moveTranslation moves a translation onto segmentID with text, or explains
// why the guarded write matched nothing.
func (s *Service) moveTranslation(ctx context.Context, q db.Querier, tenantID, userID int64, r row, segmentID int64, expected time.Time, text, rich *string) (db.Translation, error) {
	if err := q.SnapshotHistoryCounts(ctx, r.TranslationID); err != nil {
		return db.Translation{}, err
	}
	t, err := q.MoveEditedTranslation(ctx, db.MoveEditedTranslationParams{
		SegmentID: segmentID, ActiveText: text, ActiveRichText: rich, ActorID: &userID,
		ID: r.TranslationID, ExpectedUpdatedAt: timestamptz(expected),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return db.Translation{}, s.explainMissedWrite(ctx, tenantID, userID, r.TranslationID)
	}
	return t, err
}

// versionOr is the version a write checks: the one the caller read, or with
// none (an API client that does not send one) the row's version now.
func versionOr(expected time.Time, r row) time.Time {
	if expected.IsZero() {
		return r.UpdatedAt.Time
	}
	return expected
}

// exportKey is the original key a row rebuilds: its own key for a shared
// segment, the key it came from for a language row.
func exportKey(r row) string {
	if r.ExportKey != nil {
		return *r.ExportKey
	}
	if r.SegmentKey != nil {
		return *r.SegmentKey
	}
	return ""
}

// utf16Offset turns an offset in UTF-16 code units, as the editor counts, into
// a byte offset of s. ok is false when it falls outside s or inside a
// character.
func utf16Offset(s string, units int) (int, bool) {
	n := 0
	for i, r := range s {
		switch {
		case n == units:
			return i, true
		case n > units:
			return 0, false
		}
		n += utf16.RuneLen(r)
	}
	return len(s), n == units
}

func historyDetails(v map[string]any) ([]byte, error) {
	return json.Marshal(v)
}
