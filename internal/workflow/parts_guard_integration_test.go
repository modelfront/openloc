package workflow_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"openloc/internal/auth"
	mcppkg "openloc/internal/mcp"
	"openloc/internal/testutil"
)

// splitReimportXLIFF touches the segment at position 7, in ling2's part.
const splitReimportXLIFF = `<?xml version="1.0" encoding="UTF-8"?>
<xliff version="1.2" xmlns="urn:oasis:names:tc:xliff:document:1.2">
<file original="f.txt" source-language="en" target-language="de" datatype="plaintext"><body>
<trans-unit id="line:8"><source>Segment 7</source><target>Fremd importiert</target></trans-unit>
</body></file></xliff>`

// guardFixture is newPartsFixture split in two: ling1 holds positions 0–4,
// ling2 positions 5–9. Every row has a draft; positions 1 and 7 share their
// source, so a confirm in one propagates to the other.
type guardFixture struct {
	partsFixture
	fileID int64
	tr     map[int32]int64 // position → translation id
}

func newGuardFixture(t *testing.T, prefix string) guardFixture {
	t.Helper()
	f := newPartsFixture(t, prefix)
	ctx := context.Background()
	if code, _ := f.put(t, auth.RoleOwner, f.owner, []map[string]any{
		{"start_position": 0, "assigned_to": f.ling1},
		{"start_position": 5, "assigned_to": f.ling2},
	}); code != http.StatusOK {
		t.Fatalf("split = %d", code)
	}
	job, err := f.q.GetJob(ctx, f.jobID)
	if err != nil {
		t.Fatalf("get job: %v", err)
	}
	if _, err := f.pool.Exec(ctx, `UPDATE segments SET source_text = 'Repeat me' WHERE file_id = $1 AND position IN (1, 7)`, job.FileID); err != nil {
		t.Fatalf("repeat source: %v", err)
	}
	if _, err := f.pool.Exec(ctx, `UPDATE translations t SET active_text = 'Entwurf ' || s.position
		FROM segments s WHERE s.id = t.segment_id AND s.file_id = $1`, job.FileID); err != nil {
		t.Fatalf("drafts: %v", err)
	}
	rows, err := f.pool.Query(ctx, `SELECT s.position, t.id FROM translations t JOIN segments s ON s.id = t.segment_id WHERE s.file_id = $1`, job.FileID)
	if err != nil {
		t.Fatalf("read ids: %v", err)
	}
	defer rows.Close()
	tr := map[int32]int64{}
	for rows.Next() {
		var pos int32
		var id int64
		if err := rows.Scan(&pos, &id); err != nil {
			t.Fatalf("scan: %v", err)
		}
		tr[pos] = id
	}
	return guardFixture{partsFixture: f, fileID: job.FileID, tr: tr}
}

type rowState struct {
	text   string
	status string
	locked bool
}

func (f guardFixture) row(t *testing.T, pos int32) rowState {
	t.Helper()
	var s rowState
	var text *string
	if err := f.pool.QueryRow(context.Background(), `SELECT active_text, status::text, locked FROM translations WHERE id = $1`, f.tr[pos]).
		Scan(&text, &s.status, &s.locked); err != nil {
		t.Fatalf("read row %d: %v", pos, err)
	}
	if text != nil {
		s.text = *text
	}
	return s
}

func (f guardFixture) as(t *testing.T, userID int64, role, method, path string, body any) (int, string) {
	t.Helper()
	rec := testutil.DoRequestWithRole(t, f.router, method, path, body, userID, f.tenantID, role)
	return rec.Code, rec.Body.String()
}

// A part's linguist writes nothing outside their part, whatever the route:
// a one-row write is refused, a write of chosen rows leaves the outside rows
// alone, and a write over the whole file is refused. Position 7 is ling2's.
func TestIntegrationSplitTaskGuardsEveryWrite(t *testing.T) {
	f := newGuardFixture(t, "split-guard")
	ling := auth.RoleLinguist
	outside, inside := f.tr[7], f.tr[2]
	files := fmt.Sprintf("/api/files/%d", f.fileID)
	jobs := fmt.Sprintf("/api/jobs/%d", f.jobID)
	updatedAt := func(pos int32) string {
		var ts time.Time
		if err := f.pool.QueryRow(context.Background(), `SELECT updated_at FROM translations WHERE id = $1`, f.tr[pos]).Scan(&ts); err != nil {
			t.Fatalf("updated_at: %v", err)
		}
		return ts.Format(time.RFC3339Nano)
	}
	if _, err := f.pool.Exec(context.Background(), `UPDATE translations SET locked = true WHERE id = $1`, f.tr[8]); err != nil {
		t.Fatalf("lock row 8: %v", err)
	}

	refused := []struct {
		name, method, path string
		body               any
	}{
		{"save draft", "PUT", fmt.Sprintf("%s/translations/%d/draft", files, outside), map[string]any{"human_text": "Fremd"}},
		{"save", "PUT", fmt.Sprintf("%s/translations/%d", files, outside), map[string]any{"human_text": "Fremd"}},
		{"clear one", "POST", fmt.Sprintf("%s/translations/%d/clear", files, outside), nil},
		{"unlock one", "POST", fmt.Sprintf("%s/translations/%d/unlock", files, f.tr[8]), nil},
		{"split segment", "POST", jobs + "/segments/split", map[string]any{"translation_id": outside, "offset": 3, "expected_updated_at": updatedAt(7)}},
		{"join across the border", "POST", jobs + "/segments/join", map[string]any{"rows": []map[string]any{
			{"translation_id": f.tr[4], "expected_updated_at": updatedAt(4)},
			{"translation_id": f.tr[5], "expected_updated_at": updatedAt(5)},
		}}},
		{"unjoin", "POST", jobs + "/segments/unjoin", map[string]any{"translation_id": outside}},
		{"apply TM", "POST", jobs + "/tm-apply", nil},
		{"apply MT", "POST", jobs + "/mt-apply", nil},
		{"clear the file", "POST", jobs + "/clear-translations", map[string]any{"scope": "all"}},
	}
	for _, c := range refused {
		code, body := f.as(t, f.ling1, ling, c.method, c.path, c.body)
		if code != http.StatusForbidden || !strings.Contains(body, `"code":"outside_part"`) {
			t.Errorf("%s outside the part = %d, want 403 outside_part: %s", c.name, code, body)
		}
	}
	// Updating the file from an XLIFF writes the whole file.
	rec := testutil.DoFileUploadWithRole(t, f.router, fmt.Sprintf("%s/reimport-xliff?lang=de", files), "edited.xliff", splitReimportXLIFF, f.ling1, f.tenantID, ling)
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), `"code":"outside_part"`) {
		t.Errorf("re-import by a part's linguist = %d, want 403 outside_part: %s", rec.Code, rec.Body.String())
	}
	// The assistant's unlock tool follows the same rule.
	ctx := auth.WithClaims(context.Background(), &auth.Claims{TenantID: f.tenantID, UserID: f.ling1, Role: ling})
	if _, err := mcppkg.NewDirectBackend(f.q).LockSegment(ctx, mcppkg.LockSegmentIn{TranslationID: f.tr[8], Unlock: true}); err == nil {
		t.Errorf("the MCP unlock of ling2's row 8 by ling1 went through")
	}

	skipped := []struct {
		name, method, path string
		body               any
	}{
		{"confirm selection", "POST", jobs + "/translations/confirm", map[string]any{"translation_ids": []int64{outside, inside}}},
		{"clear selection", "POST", jobs + "/translations/clear", map[string]any{"translation_ids": []int64{outside}}},
		{"unlock selection", "POST", jobs + "/translations/unlock", map[string]any{"translation_ids": []int64{f.tr[8]}}},
		{"batch draft", "PUT", files + "/translations/batch-draft", map[string]any{"fixes": []map[string]any{{"translation_id": outside, "human_text": "Fremd"}}}},
		{"find and replace", "POST", jobs + "/find-replace", map[string]any{"find": "Entwurf", "replace": "Fremd", "mode": "replace_all"}},
		{"confirm all", "POST", jobs + "/translations/confirm-all", nil},
		{"propagate", "POST", files + "/propagate", map[string]any{
			"source_text": "Repeat me", "target_language": "de", "human_text": "Fremd", "exclude_id": f.tr[1],
		}},
	}
	for _, c := range skipped {
		code, body := f.as(t, f.ling1, ling, c.method, c.path, c.body)
		if code != http.StatusOK {
			t.Errorf("%s = %d, want 200 with the outside rows skipped: %s", c.name, code, body)
		}
	}

	for pos := int32(5); pos <= 9; pos++ {
		got := f.row(t, pos)
		want := rowState{text: fmt.Sprintf("Entwurf %d", pos), status: "needs_review", locked: pos == 8}
		if got != want {
			t.Errorf("ling2's row %d = %+v, want %+v untouched", pos, got, want)
		}
	}
	if got := f.row(t, 2); got.status != "approved" {
		t.Errorf("ling1's own row 2 = %+v, want confirmed", got)
	}
}

// Inside their part a linguist edits as before; a manager edits anywhere.
func TestIntegrationSplitTaskGuardAllowsOwnPartAndManagers(t *testing.T) {
	f := newGuardFixture(t, "split-guard-ok")
	code, body := f.as(t, f.ling1, auth.RoleLinguist, "PUT", fmt.Sprintf("/api/files/%d/translations/%d/draft", f.fileID, f.tr[3]), map[string]any{"human_text": "Eigen"})
	if code != http.StatusOK {
		t.Fatalf("draft in own part = %d: %s", code, body)
	}
	code, body = f.as(t, f.owner, auth.RoleOwner, "PUT", fmt.Sprintf("/api/files/%d/translations/%d/draft", f.fileID, f.tr[7]), map[string]any{"human_text": "Chef"})
	if code != http.StatusOK {
		t.Fatalf("manager draft in ling2's part = %d: %s", code, body)
	}
	if f.row(t, 3).text != "Eigen" || f.row(t, 7).text != "Chef" {
		t.Fatalf("rows 3 and 7 = %q, %q", f.row(t, 3).text, f.row(t, 7).text)
	}
}

// A completed part is closed to its own linguist too.
func TestIntegrationSplitTaskGuardCompletedPart(t *testing.T) {
	f := newGuardFixture(t, "split-guard-done")
	if _, err := f.pool.Exec(context.Background(), `UPDATE job_step_parts SET status = 'completed' WHERE assigned_to = $1`, f.ling1); err != nil {
		t.Fatalf("complete part: %v", err)
	}
	code, _ := f.as(t, f.ling1, auth.RoleLinguist, "PUT", fmt.Sprintf("/api/files/%d/translations/%d/draft", f.fileID, f.tr[3]), map[string]any{"human_text": "Spät"})
	if code != http.StatusForbidden {
		t.Fatalf("draft in a completed own part = %d, want 403", code)
	}
}

// Moving the border moves the right to write: after the manager gives
// position 5–6 to ling1, ling1 writes there and ling2 no longer does.
func TestIntegrationSplitTaskGuardFollowsTheBorder(t *testing.T) {
	f := newGuardFixture(t, "split-guard-move")
	parts, err := f.q.ListTaskParts(context.Background(), f.taskID)
	if err != nil {
		t.Fatalf("list parts: %v", err)
	}
	if code, _ := f.put(t, auth.RoleOwner, f.owner, []map[string]any{
		{"id": parts[0].ID, "start_position": 0, "assigned_to": f.ling1},
		{"id": parts[1].ID, "start_position": 7, "assigned_to": f.ling2},
	}); code != http.StatusOK {
		t.Fatalf("move border = %d", code)
	}
	path := fmt.Sprintf("/api/files/%d/translations/%d/draft", f.fileID, f.tr[6])
	if code, _ := f.as(t, f.ling1, auth.RoleLinguist, "PUT", path, map[string]any{"human_text": "Jetzt meins"}); code != http.StatusOK {
		t.Errorf("ling1 on row 6 after the move = %d, want 200", code)
	}
	if code, _ := f.as(t, f.ling2, auth.RoleLinguist, "PUT", path, map[string]any{"human_text": "Nicht mehr"}); code != http.StatusForbidden {
		t.Errorf("ling2 on row 6 after the move = %d, want 403", code)
	}
}

// Linguists sharing a split file can @-mention each other in a segment
// comment, as two linguists of one task can.
func TestIntegrationSplitTaskLinguistsMentionEachOther(t *testing.T) {
	f := newGuardFixture(t, "split-mention")
	rec := testutil.DoRequestWithRole(t, f.router, "GET", fmt.Sprintf("/api/translations/%d/comments/mentionable", f.tr[2]), nil, f.ling1, f.tenantID, auth.RoleLinguist)
	testutil.AssertStatus(t, rec, http.StatusOK)
	if !strings.Contains(rec.Body.String(), "split-mention-l2@test.com") {
		t.Errorf("ling2 is not offered to ling1 as a mention: %s", rec.Body.String())
	}
}

// The Tasks page's Step filter offers the step of a linguist's part.
func TestIntegrationSplitTaskStepInTasksFilter(t *testing.T) {
	f := newGuardFixture(t, "split-steps")
	rec := testutil.DoRequestWithRole(t, f.router, "GET", "/api/tasks/steps", nil, f.ling1, f.tenantID, auth.RoleLinguist)
	testutil.AssertStatus(t, rec, http.StatusOK)
	if !strings.Contains(rec.Body.String(), `"Translate"`) {
		t.Errorf("the Step filter lacks the Translate step of ling1's part: %s", rec.Body.String())
	}
}
