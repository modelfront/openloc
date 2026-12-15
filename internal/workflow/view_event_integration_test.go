package workflow_test

import (
	"context"
	"testing"
)

// createdEvent reads the History line of the view's creation: the number of
// tasks it names and who it names.
func (f viewFixture) createdEvent(t *testing.T, viewID int64) (tasks string, actor *int64) {
	t.Helper()
	if err := f.pool.QueryRow(context.Background(), `SELECT details->>'tasks', actor_id FROM project_events
		WHERE project_id = $1 AND event_type = 'workflow.filtered_view_created' AND (details->>'view_id')::bigint = $2`,
		f.projectID, viewID).Scan(&tasks, &actor); err != nil {
		t.Fatalf("read the created event: %v", err)
	}
	return tasks, actor
}

// The History line of a view's creation counts the tasks the view has once
// built, Not captured included when segments were left for it, and names the
// manager who created it.
func TestIntegrationViewCreatedEventCountsItsTasks(t *testing.T) {
	f := newViewFixture(t, "view-created-event")
	// Repetitions and TM 99–101 leave A2, B2 and C0 for Not captured.
	v := f.standard(t)
	if tasks, actor := f.createdEvent(t, v.ID); tasks != "3" || actor == nil || *actor != f.owner {
		t.Errorf("created event = %s tasks by %v, want 3 by the owner %d", tasks, actor, f.owner)
	}

	g := newViewFixture(t, "view-created-all")
	// Every segment has a TM match, so TM 0–101 takes them all: no Not
	// captured task.
	if _, err := g.pool.Exec(context.Background(), `UPDATE translations SET tm_match_percent = 90 WHERE id = ANY($1)`, g.trIDs()); err != nil {
		t.Fatal(err)
	}
	w := g.create(t, []map[string]any{{"kind": "tm_match", "min_match": 0, "max_match": 101, "assigned_to": g.ling2}})
	if tasks, _ := g.createdEvent(t, w.ID); tasks != "1" {
		t.Errorf("created event with no segment left = %s tasks, want 1", tasks)
	}
}

// trIDs is every translation of the fixture.
func (f viewFixture) trIDs() []int64 {
	ids := make([]int64, 0, len(f.tr))
	for _, id := range f.tr {
		ids = append(ids, id)
	}
	return ids
}
