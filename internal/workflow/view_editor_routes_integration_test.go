package workflow_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"openloc/internal/auth"
	"openloc/internal/testutil/apptest"
)

// editorGroup is the project editor's route group.
const editorGroup = "/api/projects/{projectID}/editor/"

// The project editor routes that write, or that carry no row: they are not
// reads to narrow, each for the reason given.
var editorRoutesNotRead = map[string]string{
	"GET /holds/stream": "its events say only that holds changed, and name no row",
	"POST /propagate":   "a write; the server keeps a linguist's writes inside their task",
	"POST /complete":    "a write; a view task completes through its own route",
	"POST /run-qa":      "a write; TestIntegrationViewEditorQARunKeepsToTheTask covers it",
}

// Every read of the project editor, opened on a created task, leaves out a
// row another task holds. Each case first reads the same route as a manager
// with no task named, which must return that row: the setup reaches it. The
// route list comes from the router, so a new route fails here until it is a
// case or a named exception.
func TestIntegrationViewEditorRoutesKeepToTheTask(t *testing.T) {
	f := newViewFixture(t, "view-editor-routes")
	v := f.standard(t)
	reps := taskOf(t, v, "repetitions")
	ctx := context.Background()
	segOf := func(tr int64) int64 {
		var id int64
		if err := f.pool.QueryRow(ctx, `SELECT segment_id FROM translations WHERE id = $1`, tr).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	// A2 is the Rest task's (ling3); ling1 holds A0 and B0.
	foreign, own := f.tr["A2"], f.tr["A0"]
	foreignSeg, ownSeg := segOf(foreign), segOf(own)
	for _, stmt := range []struct {
		sql  string
		args []any
	}{
		{`UPDATE segments SET source_text = 'Repeated line.', segment_key = 'k-foreign' WHERE id = $1`, []any{foreignSeg}},
		{`UPDATE translations SET active_text = 'FOREIGN target', status = 'approved' WHERE id = $1`, []any{foreign}},
		{`UPDATE segments SET source_rich_text = 'See <ph id="1" ref_key="k-foreign">x</ph>' WHERE id = $1`, []any{ownSeg}},
		{`INSERT INTO translation_history (translation_id, kind, created_by, text) VALUES ($1, 'human', $2, 'FOREIGN target')`, []any{foreign, f.ling3}},
		{`INSERT INTO segment_comments (translation_id, user_id, content) VALUES ($1, $2, 'FOREIGN comment')`, []any{foreign, f.ling3}},
		{`INSERT INTO translation_holds (translation_id, tenant_id, job_id, user_id, tab_id, acquired_at, expires_at)
			VALUES ($1, $2, $3, $4, 'tab', now(), now() + interval '1 hour')`, []any{foreign, f.tenantID, f.jobs[0], f.ling3}},
		{`INSERT INTO qa_results (translation_id, check_type, severity, message, ignored)
			VALUES ($1, 'number_consistency', 'error', 'FOREIGN finding', false)`, []any{foreign}},
	} {
		if _, err := f.pool.Exec(ctx, stmt.sql, stmt.args...); err != nil {
			t.Fatalf("%s: %v", stmt.sql, err)
		}
	}
	f.withQAProfile(t)

	hasID := func(key string, id int64) func(string) bool {
		return func(body string) bool { return strings.Contains(body, fmt.Sprintf(`"%s":%d`, key, id)) }
	}
	text := func(body string) bool { return strings.Contains(body, "FOREIGN") }
	// The routes that answer columns of segment ids.
	hasSegment := func(body string) bool {
		var resp struct {
			Data struct {
				SegmentIDs []int64 `json:"segment_ids"`
			} `json:"data"`
		}
		return json.Unmarshal([]byte(body), &resp) == nil && slices.Contains(resp.Data.SegmentIDs, foreignSeg)
	}
	cases := map[string]struct {
		query string
		leaks func(body string) bool
	}{
		"GET /index": {"", func(body string) bool {
			var resp struct {
				Data struct {
					TranslationIDs []int64 `json:"translation_ids"`
				} `json:"data"`
			}
			return json.Unmarshal([]byte(body), &resp) == nil && slices.Contains(resp.Data.TranslationIDs, foreign)
		}},
		"GET /rows":              {fmt.Sprintf("&segment_ids=%d,%d", ownSeg, foreignSeg), text},
		"GET /search":            {"&q=FOREIGN", hasSegment},
		"GET /refs":              {"", text},
		"GET /word":              {"&word=FOREIGN", text},
		"GET /fuzzy":             {fmt.Sprintf("&segment_id=%d", ownSeg), text},
		"GET /comment-counts":    {"", hasID("translation_id", foreign)},
		"GET /edits":             {"", hasSegment},
		"GET /holds":             {"", hasID("translation_id", foreign)},
		"GET /qa-report":         {"", hasID("translation_id", foreign)},
		"POST /qa-report/export": {"", text},
	}

	var routes []string
	if err := chi.Walk(apptest.NewTestRouter(f.pool), func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		if rest, ok := strings.CutPrefix(route, editorGroup); ok {
			routes = append(routes, method+" /"+rest)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(routes) == 0 {
		t.Fatal("no project editor route found")
	}
	for _, route := range routes {
		if _, skip := editorRoutesNotRead[route]; skip {
			continue
		}
		c, ok := cases[route]
		if !ok {
			t.Errorf("%s: a project editor route with no case here; add one, or name why it reads no row", route)
			continue
		}
		method, path, _ := strings.Cut(route, " ")
		url := func(viewTask string) string {
			return fmt.Sprintf("/api/projects/%d/editor%s?jobs=%d,%d%s%s", f.projectID, path, f.jobs[0], f.jobs[1], viewTask, c.query)
		}
		code, body := f.as(t, f.owner, auth.RoleOwner, method, url(""), nil)
		if code != http.StatusOK || !c.leaks(body) {
			t.Errorf("%s with no task named = %d and does not return the other task's row: the case reaches nothing: %.300s", route, code, body)
			continue
		}
		code, body = f.as(t, f.ling1, auth.RoleLinguist, method, url(fmt.Sprintf("&view_task=%d", reps.ID)), nil)
		if code != http.StatusOK || c.leaks(body) {
			t.Errorf("%s on ling1's task = %d and returns another task's row: %.300s", route, code, body)
		}
	}
}
