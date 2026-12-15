package testutil

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// MachineOnlyState describes what the sweep reads of a project, for a test failure message.
func MachineOnlyState(t testing.TB, pool *pgxpool.Pool, projectID int64) string {
	t.Helper()
	var out string
	if err := pool.QueryRow(context.Background(), `
		SELECT format('steps %s; jobs %s; events %s; written after close %s; person write on jobs %s; history kinds %s; edited by a person %s; step edited %s; person comments %s; ignored QA %s',
		  (SELECT coalesce(string_agg(ws.step_type, ',' ORDER BY ws.step_order), '-') FROM workflow_steps ws
		     JOIN projects p ON p.settings_profile_id = ws.settings_profile_id WHERE p.id = $1),
		  (SELECT coalesce(string_agg(j.target_language || '=' || j.status, ','), '-') FROM jobs j
		     JOIN files f ON f.id = j.file_id WHERE f.project_id = $1),
		  (SELECT coalesce(string_agg(e.event_type, ',' ORDER BY e.id), '-') FROM project_events e WHERE e.project_id = $1),
		  (SELECT coalesce(string_agg(j.target_language || ' +' || (st.last_activity_at - j.updated_at)::text, ','), '-')
		     FROM jobs j JOIN files f ON f.id = j.file_id
		     JOIN job_translation_stats st ON st.file_id = j.file_id AND st.target_language = j.target_language
		     WHERE f.project_id = $1 AND st.last_activity_at > j.updated_at),
		  (SELECT coalesce(string_agg(j.target_language, ','), '-') FROM jobs j
		     JOIN files f ON f.id = j.file_id WHERE f.project_id = $1 AND j.person_write_at IS NOT NULL),
		  (SELECT coalesce(string_agg(DISTINCT h.kind::text, ','), '-') FROM translation_history h
		     JOIN translations tr ON tr.id = h.translation_id JOIN segments s ON s.id = tr.segment_id
		     JOIN files f ON f.id = s.file_id WHERE f.project_id = $1),
		  (SELECT count(*) FROM translations tr JOIN segments s ON s.id = tr.segment_id JOIN files f ON f.id = s.file_id
		     WHERE f.project_id = $1 AND tr.edited_by IS NOT NULL),
		  (SELECT count(*) FROM translations tr JOIN segments s ON s.id = tr.segment_id JOIN files f ON f.id = s.file_id
		     WHERE f.project_id = $1 AND tr.step_edited),
		  (SELECT count(*) FROM segment_comments sc JOIN translations tr ON tr.id = sc.translation_id
		     JOIN segments s ON s.id = tr.segment_id JOIN files f ON f.id = s.file_id WHERE f.project_id = $1 AND sc.user_id IS NOT NULL),
		  (SELECT count(*) FROM qa_results qr JOIN translations tr ON tr.id = qr.translation_id
		     JOIN segments s ON s.id = tr.segment_id JOIN files f ON f.id = s.file_id WHERE f.project_id = $1 AND qr.ignored))`, projectID).Scan(&out); err != nil {
		t.Fatalf("read project %d: %v", projectID, err)
	}
	return out
}
