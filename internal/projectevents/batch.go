package projectevents

import (
	"context"
	"encoding/json"
	"fmt"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/logging"
)

// BatchRow is one event of an EmitBatch: the file and job it is about and
// its own details.
type BatchRow struct {
	FileID  int64
	JobID   int64
	Details map[string]any
}

// EmitBatch writes events of one project, type and actor in one statement:
// base gives ProjectID, TenantID, Type, ActorID and ActorName (its FileID,
// JobID and Details are ignored), each row the rest. Best effort, like Emit.
func EmitBatch(ctx context.Context, q db.Querier, base Event, rows []BatchRow) {
	if len(rows) == 0 {
		return
	}
	if err := insertBatch(ctx, q, base, rows); err != nil {
		logging.Warn(ctx, err, "project event emit failed", "project-event-emit-failed",
			logging.ProjectID(base.ProjectID), logging.Status(base.Type))
	}
}

func insertBatch(ctx context.Context, q db.Querier, base Event, rows []BatchRow) error {
	p := db.InsertProjectEventsParams{
		ProjectID: base.ProjectID, TenantID: base.TenantID, EventType: base.Type, ActorID: base.ActorID,
		FileIds: make([]int64, len(rows)), JobIds: make([]int64, len(rows)), Details: make([][]byte, len(rows)),
	}
	for i, r := range rows {
		details := withActorName(r.Details, base.ActorName)
		if details == nil {
			details = map[string]any{}
		}
		b, err := json.Marshal(details)
		if err != nil {
			return fmt.Errorf("marshal details: %w", err)
		}
		p.FileIds[i], p.JobIds[i], p.Details[i] = r.FileID, r.JobID, b
	}
	if err := q.InsertProjectEvents(ctx, p); err != nil {
		return fmt.Errorf("insert project events: %w", err)
	}
	return nil
}
