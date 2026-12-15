package workflow_test

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// viewFixture is three files of one project (A, B, C), each a job on its
// Translate step (in progress, the owner's) before a Review step, sharing
// the project's two workflow steps. Three linguists may take en→de.
//
//	A: 0 "Repeated line" TM 100, 1 "Alpha" TM 99, 2 "Beta"
//	B: 0 "Repeated line",        1 "Gamma" TM 101, 2 "Delta" TM 40
//	C: 0 "Epsilon",              1 "Zeta" TM 100
//
// Repetitions take A0 and B0 (every occurrence, across files); TM 99–101
// takes A0 too, so the first filter listed wins it. A segment has one word
// per word of its source text.
type viewFixture struct {
	pool                *pgxpool.Pool
	q                   db.Querier
	router              http.Handler
	owner, tenantID     int64
	ling1, ling2, ling3 int64
	projectID           int64
	jobs                [3]int64 // A, B, C
	files               [3]int64
	translate, review   [3]int64 // the tasks of each job
	stepTranslate       int64    // the workflow step the Translate tasks share
	tr                  map[string]int64
}

func newViewFixture(t *testing.T, prefix string) viewFixture {
	t.Helper()
	pool, q, cleanup := testutil.SetupTestDB(t)
	t.Cleanup(cleanup)
	return buildViewFixture(t, pool, q, prefix)
}

// buildViewFixture seeds a fixture's org, project and files on a database a
// test already has, so two orgs can share it.
func buildViewFixture(t *testing.T, pool *pgxpool.Pool, q db.Querier, prefix string) viewFixture {
	t.Helper()
	ctx := context.Background()
	owner, tenantID := testutil.RegisterUser(t, q, prefix)
	f := viewFixture{pool: pool, q: q, router: apptest.NewTestRouter(pool), owner: owner, tenantID: tenantID, tr: map[string]int64{}}
	for i, dst := range []*int64{&f.ling1, &f.ling2, &f.ling3} {
		u := testutil.SeedUserWithRole(t, q, tenantID, fmt.Sprintf("%s-l%d@test.com", prefix, i+1), "pw", auth.RoleLinguist)
		testutil.SeedLanguagePair(t, q, tenantID, u.ID, "en", "de")
		*dst = u.ID
	}
	proj := testutil.SeedProject(t, q, tenantID, prefix+" project", "en", []string{"de"})
	f.projectID = proj.ID
	type seg struct {
		text string
		tm   *int16
	}
	pct := func(v int16) *int16 { return &v }
	contents := [3][]seg{
		{{"Repeated line", pct(100)}, {"Alpha", pct(99)}, {"Beta", nil}},
		{{"Repeated line", nil}, {"Gamma", pct(101)}, {"Delta", pct(40)}},
		{{"Epsilon", nil}, {"Zeta", pct(100)}},
	}
	var stepReview int64
	for i, segs := range contents {
		name := string(rune('A' + i))
		file := testutil.SeedFile(t, q, proj.ID, prefix+"-"+name+".txt", db.FileFormatTxt)
		job := testutil.SeedJob(t, q, file.ID, "de")
		f.files[i], f.jobs[i] = file.ID, job.ID
		for pos, s := range segs {
			sg := testutil.SeedSegment(t, q, file.ID, s.text, int32(pos))
			tr := testutil.SeedTranslation(t, q, sg.ID, "de", db.TranslationStatusNeedsReview)
			if _, err := pool.Exec(ctx, `UPDATE translations SET tm_match_percent = $2, active_text = $3 WHERE id = $1`,
				tr.ID, s.tm, "Entwurf "+name+fmt.Sprint(pos)); err != nil {
				t.Fatalf("set translation: %v", err)
			}
			f.tr[fmt.Sprintf("%s%d", name, pos)] = tr.ID
		}
		if _, err := pool.Exec(ctx, `UPDATE segments SET word_count = array_length(regexp_split_to_array(source_text, '\s+'), 1) WHERE file_id = $1`, file.ID); err != nil {
			t.Fatalf("set word counts: %v", err)
		}
		if i == 0 {
			ids := testutil.SeedWorkflow(t, q, proj.SettingsProfileID, job.ID,
				testutil.WorkflowStepSpec{Name: "Translate", Assignee: &owner, Status: "in_progress"},
				testutil.WorkflowStepSpec{Name: "Review"},
			)
			f.translate[0], f.review[0] = ids[0], ids[1]
			for _, id := range ids {
				a, err := q.GetCurrentStepForJob(ctx, id)
				if err != nil {
					t.Fatalf("read step: %v", err)
				}
				if a.StepName == "Translate" {
					f.stepTranslate = a.WorkflowStepID
				} else {
					stepReview = a.WorkflowStepID
				}
			}
			continue
		}
		f.translate[i] = testutil.AssignStep(t, q, job.ID, f.stepTranslate, testutil.WorkflowStepSpec{Assignee: &owner, Status: "in_progress"})
		f.review[i] = testutil.AssignStep(t, q, job.ID, stepReview, testutil.WorkflowStepSpec{})
	}
	return f
}

func (f viewFixture) as(t *testing.T, userID int64, role, method, path string, body any) (int, string) {
	t.Helper()
	rec := testutil.DoRequestWithRole(t, f.router, method, path, body, userID, f.tenantID, role)
	return rec.Code, rec.Body.String()
}

func (f viewFixture) viewsPath() string {
	return fmt.Sprintf("/api/projects/%d/views", f.projectID)
}

type viewTaskJSON struct {
	ID         int64  `json:"id"`
	Kind       string `json:"kind"`
	AssignedTo *int64 `json:"assigned_to"`
	Status     string `json:"status"`
	Segments   int32  `json:"segments"`
	Words      int32  `json:"words"`
}

type viewJSON struct {
	ID            int64   `json:"id"`
	State         string  `json:"state"`
	FailureReason *string `json:"failure_reason"`
	DoneAt        *string `json:"done_at"`
	Members       []struct {
		TaskID int64  `json:"task_id"`
		JobID  int64  `json:"job_id"`
		Status string `json:"status"`
	} `json:"members"`
	Tasks []viewTaskJSON `json:"tasks"`
}

// create makes a view of the three Translate tasks as the owner: filters in
// order, each with its linguist, the rest to ling3.
func (f viewFixture) create(t *testing.T, tasks []map[string]any) viewJSON {
	t.Helper()
	rec := testutil.DoRequestWithRole(t, f.router, "POST", f.viewsPath(), map[string]any{
		"task_ids": f.translate[:], "tasks": tasks, "rest": map[string]any{"assigned_to": f.ling3},
	}, f.owner, f.tenantID, auth.RoleOwner)
	testutil.AssertStatus(t, rec, http.StatusCreated)
	var resp struct {
		Data viewJSON `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &resp)
	return resp.Data
}

// standard is the view of most tests: repetitions to ling1, TM 99–101 to
// ling2, the rest (A2, B2, C0) to ling3.
func (f viewFixture) standard(t *testing.T) viewJSON {
	t.Helper()
	return f.create(t, []map[string]any{
		{"kind": "repetitions", "assigned_to": f.ling1},
		{"kind": "tm_match", "min_match": 99, "max_match": 101, "assigned_to": f.ling2},
	})
}

func (f viewFixture) get(t *testing.T, viewID int64, query string) viewJSON {
	t.Helper()
	rec := testutil.DoRequestWithRole(t, f.router, "GET", fmt.Sprintf("/api/views/%d%s", viewID, query), nil, f.owner, f.tenantID, auth.RoleOwner)
	testutil.AssertStatus(t, rec, http.StatusOK)
	var resp struct {
		Data viewJSON `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &resp)
	return resp.Data
}

func (f viewFixture) taskPath(viewID, taskID int64, action string) string {
	p := fmt.Sprintf("/api/views/%d/tasks/%d", viewID, taskID)
	if action != "" {
		p += "/" + action
	}
	return p
}

// taskStatus reads one job step assignment's status.
func (f viewFixture) taskStatus(t *testing.T, taskID int64) string {
	t.Helper()
	var s string
	if err := f.pool.QueryRow(context.Background(), `SELECT status FROM job_step_assignments WHERE id = $1`, taskID).Scan(&s); err != nil {
		t.Fatalf("task status: %v", err)
	}
	return s
}

// text reads one translation's working text.
func (f viewFixture) text(t *testing.T, name string) string {
	t.Helper()
	var s *string
	if err := f.pool.QueryRow(context.Background(), `SELECT active_text FROM translations WHERE id = $1`, f.tr[name]).Scan(&s); err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	if s == nil {
		return ""
	}
	return *s
}

// status reads a translation's status by its fixture name ("A0").
func (f viewFixture) status(t *testing.T, name string) string {
	t.Helper()
	var s string
	if err := f.pool.QueryRow(context.Background(), `SELECT status::text FROM translations WHERE id = $1`, f.tr[name]).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

// rowTasks reads, from the multi-file editor's index of the three files,
// the kind of the created task holding each row ("A0": "repetitions").
func (f viewFixture) rowTasks(t *testing.T, v viewJSON) map[string]string {
	t.Helper()
	kindOf := map[int64]string{}
	for _, task := range f.get(t, v.ID, "").Tasks {
		kindOf[task.ID] = task.Kind
	}
	path := fmt.Sprintf("/api/projects/%d/editor/index?jobs=%d,%d,%d", f.projectID, f.jobs[0], f.jobs[1], f.jobs[2])
	rec := testutil.DoRequestWithRole(t, f.router, "GET", path, nil, f.owner, f.tenantID, auth.RoleOwner)
	testutil.AssertStatus(t, rec, http.StatusOK)
	var resp struct {
		Data struct {
			Positions []int32 `json:"positions"`
			ViewTasks []int64 `json:"view_tasks"`
			Files     []struct {
				FirstRow int `json:"first_row"`
				RowCount int `json:"row_count"`
			} `json:"files"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &resp)
	out := map[string]string{}
	for i, file := range resp.Data.Files {
		for r := file.FirstRow; r < file.FirstRow+file.RowCount; r++ {
			if r < len(resp.Data.ViewTasks) && resp.Data.ViewTasks[r] != 0 {
				out[fmt.Sprintf("%c%d", 'A'+i, resp.Data.Positions[r])] = kindOf[resp.Data.ViewTasks[r]]
			}
		}
	}
	return out
}

// draftA0 saves a draft of A0 as ling1, whose Repetitions task holds it.
func (f viewFixture) draftA0(t *testing.T, text string) (int, string) {
	t.Helper()
	return f.as(t, f.ling1, auth.RoleLinguist, "PUT", fmt.Sprintf("/api/files/%d/translations/%d/draft", f.files[0], f.tr["A0"]), map[string]any{"human_text": text})
}

// draftOwn saves ling1's draft "Wiederholt" of A0 in their own task.
func (f viewFixture) draftOwn(t *testing.T) {
	t.Helper()
	if code, body := f.draftA0(t, "Wiederholt"); code != http.StatusOK {
		t.Fatalf("draft in own task = %d: %s", code, body)
	}
}

// completeAll completes every task of the view as the owner.
func (f viewFixture) completeAll(t *testing.T, v viewJSON) {
	t.Helper()
	for _, task := range v.Tasks {
		if code, body := f.as(t, f.owner, auth.RoleOwner, "POST", f.taskPath(v.ID, task.ID, "complete"), nil); code != http.StatusOK {
			t.Fatalf("complete %s = %d %s", task.Kind, code, body)
		}
	}
}
