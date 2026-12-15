package segmentedit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"openloc/internal/database"
	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
)

// UnjoinRequest undoes the join that made the row of a translation.
type UnjoinRequest struct {
	TranslationID int64 `json:"translation_id"`
}

// joinUndo is what a join keeps in its history entry for its undo: the rows
// as they were (each a JSON array of rows as the database writes them), and
// the kept row's version right after the join.
type joinUndo struct {
	Version      time.Time         `json:"version"`
	Positions    []int32           `json:"positions"`
	Translations []json.RawMessage `json:"translations"`
	Segments     json.RawMessage   `json:"segments"`
	Numbering    json.RawMessage   `json:"numbering"`
}

// joinUndoDetails reads what a join of rows is about to change, before it
// changes anything, as the `undo` of its history entry; the version is set
// once the kept row is written.
func (s *Service) joinUndoDetails(ctx context.Context, q db.Querier, job db.Job, rows []row, positions []int32) (joinUndo, error) {
	translations := make([]int64, len(rows))
	segments := make([]int64, len(rows))
	for i, r := range rows {
		translations[i] = r.TranslationID
		segments[i] = r.SegmentID
	}
	raw, err := q.JoinSnapshot(ctx, db.JoinSnapshotParams{
		TranslationIds: translations, SegmentIds: segments,
		FileID: job.FileID, TargetLanguage: job.TargetLanguage, Positions: positions,
	})
	if err != nil {
		return joinUndo{}, err
	}
	var undo joinUndo
	if err := json.Unmarshal(raw, &undo); err != nil {
		return joinUndo{}, fmt.Errorf("read join snapshot: %w", err)
	}
	return undo, nil
}

// Unjoin undoes the join that made the row of req.TranslationID, while that
// join is still the row's last change: the rows come back as they were, with
// their translations and numbers, and the join's history entry goes. The
// comments and history the join moved stay on the kept row.
func (s *Service) Unjoin(ctx context.Context, job db.Job, tenantID, userID int64, req UnjoinRequest) (Result, error) {
	decision, err := s.checkJob(ctx, job, tenantID)
	if err != nil {
		return Result{}, err
	}
	rows, err := s.q.ListJobEditRowsByTranslations(ctx, db.ListJobEditRowsByTranslationsParams{
		FileID: job.FileID, TargetLanguage: job.TargetLanguage, TenantID: tenantID, PartActor: auth.PartActor(ctx), TranslationIds: []int64{req.TranslationID},
	})
	if err != nil {
		return Result{}, err
	}
	if len(rows) != 1 {
		return Result{}, pgx.ErrNoRows
	}
	if err := s.checkRow(ctx, tenantID, userID, rows[0]); err != nil {
		return Result{}, err
	}
	var restored []int64
	err = database.InJobsTx(ctx, s.pool, tenantID, []int64{job.ID}, func(tx pgx.Tx, q db.Querier) error {
		task, err := s.guard.ApplyInTx(ctx, tx, tenantID, decision)
		if err != nil {
			return err
		}
		if err := markViewsChanged(ctx, q, job.ID); err != nil {
			return err
		}
		entry, err := q.GetJoinUndo(ctx, db.GetJoinUndoParams{
			TranslationID: req.TranslationID, JobStepAssignmentID: activeStep(task),
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrUndoStale
		} else if err != nil {
			return err
		}
		restored, err = s.restoreJoin(ctx, q, job, req.TranslationID, entry)
		return err
	})
	if err != nil {
		return Result{}, err
	}
	return Result{TranslationIDs: restored}, nil
}

// restoreJoin writes a join's saved rows back and returns the translations
// it restored, the kept one first.
func (s *Service) restoreJoin(ctx context.Context, q db.Querier, job db.Job, keptID int64, entry db.GetJoinUndoRow) ([]int64, error) {
	var undo joinUndo
	if err := json.Unmarshal(entry.Undo, &undo); err != nil {
		return nil, fmt.Errorf("read join undo: %w", err)
	}
	ids := []int64{keptID}
	var kept json.RawMessage
	removed := make([]json.RawMessage, 0, len(undo.Translations))
	for _, t := range undo.Translations {
		var head struct {
			ID int64 `json:"id"`
		}
		if err := json.Unmarshal(t, &head); err != nil {
			return nil, fmt.Errorf("read join undo: %w", err)
		}
		if head.ID == keptID {
			kept = t
			continue
		}
		removed = append(removed, t)
		ids = append(ids, head.ID)
	}
	if kept == nil {
		return nil, fmt.Errorf("join undo of translation %d holds no kept row", keptID)
	}
	removedJSON, err := json.Marshal(removed)
	if err != nil {
		return nil, err
	}
	// Segments before the translations on them; the kept row moves back
	// before the segment the join made goes (a shared, imported one stays).
	steps := []func() error{
		func() error { return q.RestoreJoinSegments(ctx, undo.Segments) },
		func() error { return q.RestoreJoinKeptTranslation(ctx, kept) },
		func() error { return q.RestoreJoinTranslations(ctx, removedJSON) },
		func() error { return q.DeleteHistoryEntry(ctx, entry.ID) },
		func() error { return q.DeleteLanguageSegments(ctx, []int64{entry.SegmentID}) },
		func() error { return s.afterSourceChange(ctx, q, keptID) },
		func() error { return q.RestoreJoinNumbering(ctx, undo.Numbering) },
		// A row split or joined at these positions after the join keeps its
		// number: the saved numbers are put back, then made contiguous.
		func() error {
			for _, p := range undo.Positions {
				if err := q.RenumberLanguageRows(ctx, db.RenumberLanguageRowsParams{
					FileID: job.FileID, TargetLanguage: job.TargetLanguage, Position: p,
				}); err != nil {
					return err
				}
			}
			return nil
		},
	}
	for _, step := range steps {
		if err := step(); err != nil {
			return nil, err
		}
	}
	return ids, nil
}
