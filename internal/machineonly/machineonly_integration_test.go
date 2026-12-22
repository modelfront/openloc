package machineonly_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/machineonly"
	"openloc/internal/testutil"
)

const day = 24 * time.Hour

// machineProject is a finished machine-only project: a Pre-translation step
// and an AI step, one file with one machine translation, one completed job,
// and the history a machine run writes.
type machineProject struct {
	id, profile, file, job, translation int64
}

func run(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

func seedMachineProject(t *testing.T, pool *pgxpool.Pool, q db.Querier, tenantID int64) machineProject {
	t.Helper()
	ctx := context.Background()
	p := testutil.SeedProject(t, q, tenantID, "raw mt", "en", []string{"de"})
	run(t, pool, `INSERT INTO workflow_steps (settings_profile_id, name, step_order, role_required, step_type)
		VALUES ($1, 'Pre-translation', 0, 'linguist', 'pretranslate'), ($1, 'AI review', 1, 'linguist', 'ai')`, p.SettingsProfileID)
	f := testutil.SeedFile(t, q, p.ID, "a.txt", db.FileFormatTxt)
	job := testutil.SeedJob(t, q, f.ID, "de")
	seg := testutil.SeedSegment(t, q, f.ID, "Hello", 0)
	var tr int64
	if err := pool.QueryRow(ctx, `INSERT INTO translations (segment_id, target_language, status, active_text)
		VALUES ($1, 'de', 'auto_approved', 'Hallo') RETURNING id`, seg.ID).Scan(&tr); err != nil {
		t.Fatal(err)
	}
	run(t, pool, `INSERT INTO translation_history (translation_id, tenant_id, kind) VALUES ($1, $2, 'mt'), ($1, $2, 'ape')`, tr, tenantID)
	run(t, pool, `UPDATE jobs SET status = 'completed', updated_at = clock_timestamp() WHERE id = $1`, job.ID)
	for _, e := range []string{"project.created", "file.uploaded", "job.pipeline_completed",
		"workflow.step_auto_completed", "job.completed", "project.auto_completed", "file.downloaded"} {
		run(t, pool, `INSERT INTO project_events (project_id, tenant_id, event_type) VALUES ($1, $2, $3)`, p.ID, tenantID, e)
	}
	return machineProject{id: p.ID, profile: p.SettingsProfileID, file: f.ID, job: job.ID, translation: tr}
}

func deleted(t *testing.T, pool *pgxpool.Pool, projectID int64) bool {
	t.Helper()
	return testutil.CountRows(t, pool, `SELECT count(*) FROM projects WHERE id = $1 AND deleted_at IS NOT NULL`, projectID) == 1
}

// A finished machine-only project goes once nothing changed in it for 30
// days, and not a day before.
func TestIntegrationSweep_DeletesIdleMachineOnlyProject(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	org := testutil.SeedTenant(t, q, "Acme")
	old := seedMachineProject(t, pool, q, org.ID)
	recent := seedMachineProject(t, pool, q, org.ID)
	testutil.AgeProject(t, pool, old.id, 31*day)
	testutil.AgeProject(t, pool, recent.id, 29*day)

	if err := machineonly.New(q).Sweep(context.Background(), time.Now()); err != nil {
		t.Fatal(err)
	}
	if !deleted(t, pool, old.id) {
		t.Error("idle 31 days: kept, want deleted")
	}
	if deleted(t, pool, recent.id) {
		t.Error("idle 29 days: deleted, want kept")
	}
}

// Each case is the deleted project of the test above with exactly one thing
// changed, at 400 days of age. Every one a person touched, or that waits for
// a person, is kept.
func TestIntegrationSweep_KeepsWhatAPersonTouched(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	org := testutil.SeedTenant(t, q, "Acme")
	person := testutil.SeedUserWithRole(t, q, org.ID, "pm@acme.test", "pw", "project_manager")
	engine := testutil.SeedAIEngine(t, q, org.ID, "Reviewer", "qe_ape")
	demo := testutil.SeedTenant(t, q, "Demo")
	run(t, pool, `UPDATE tenants SET kind = 'demo' WHERE id = $1`, demo.ID)
	now := time.Now()
	ago := func(d time.Duration) time.Time { return now.Add(-d) }
	history := func(kind string) func(machineProject) {
		return func(p machineProject) {
			run(t, pool, `INSERT INTO translation_history (translation_id, tenant_id, kind, created_by) VALUES ($1, $2, $3, $4)`,
				p.translation, org.ID, kind, person.ID)
		}
	}
	event := func(eventType string) func(machineProject) {
		return func(p machineProject) {
			run(t, pool, `INSERT INTO project_events (project_id, tenant_id, event_type, actor_id, created_at) VALUES ($1, $2, $3, $4, $5)`,
				p.id, org.ID, eventType, person.ID, ago(400*day))
		}
	}
	// eventBy writes an event of a type the allow-list takes only with the
	// machine's actor or details.
	eventBy := func(eventType string, actor *int64, details string) func(machineProject) {
		return func(p machineProject) {
			run(t, pool, `INSERT INTO project_events (project_id, tenant_id, event_type, actor_id, details, created_at) VALUES ($1, $2, $3, $4, $5::jsonb, $6)`,
				p.id, org.ID, eventType, actor, details, ago(400*day))
		}
	}
	jobStatus := func(status string) func(machineProject) {
		return func(p machineProject) { run(t, pool, `UPDATE jobs SET status = $2 WHERE id = $1`, p.job, status) }
	}
	var connection int64
	if err := pool.QueryRow(ctx, `INSERT INTO cms_connections (tenant_id, ext_id, name, token_encrypted, source_language, target_languages)
		VALUES ($1, 'cms', 'Site', 'x', 'en', '{de}') RETURNING id`, org.ID).Scan(&connection); err != nil {
		t.Fatal(err)
	}
	delivery := func(status string) func(machineProject) {
		return func(p machineProject) {
			run(t, pool, `INSERT INTO cms_deliveries (tenant_id, connection_id, project_id, job_id, target_language, status)
				VALUES ($1, $2, $3, $4, 'de', $5)`, org.ID, connection, p.id, p.job, status)
		}
	}
	step := func(stepType string) func(machineProject) {
		return func(p machineProject) {
			run(t, pool, `INSERT INTO workflow_steps (settings_profile_id, name, step_order, role_required, step_type)
				VALUES ($1, 'Review', 2, 'linguist', $2)`, p.profile, stepType)
		}
	}
	cases := []struct {
		name    string
		change  func(machineProject)
		deleted bool
	}{
		{"Pre-translation, then a human Review step nobody started yet", func(p machineProject) {
			run(t, pool, `UPDATE workflow_steps SET name = 'Review', step_type = 'human'
				WHERE settings_profile_id = $1 AND step_type = 'ai'`, p.profile)
		}, false},
		{"a hybrid step", step("hybrid"), false},
		{"no workflow steps", func(p machineProject) {
			run(t, pool, `DELETE FROM workflow_steps WHERE settings_profile_id = $1`, p.profile)
		}, false},
		{"no jobs", func(p machineProject) { run(t, pool, `DELETE FROM jobs WHERE id = $1`, p.job) }, false},
		{"a job in progress", jobStatus("in_progress"), false},
		{"a failed job", jobStatus("failed"), false},
		{"a stopped job", jobStatus("stopped"), false},
		{"a queued job", jobStatus("queued"), false},
		{"edited by a person", func(p machineProject) {
			run(t, pool, `UPDATE translations SET edited_by = $2 WHERE id = $1`, p.translation, person.ID)
		}, false},
		{"edited in a step", func(p machineProject) {
			run(t, pool, `UPDATE translations SET step_edited = true WHERE id = $1`, p.translation)
		}, false},
		{"history: human", history("human"), false},
		{"history: approved", history("approved"), false},
		{"history: unconfirmed", history("unconfirmed"), false},
		{"history: propagation", history("propagation"), false},
		{"history: split", history("split"), false},
		{"history: joined", history("joined"), false},
		{"history: cleared", history("cleared"), false},
		{"a person's comment", func(p machineProject) {
			run(t, pool, `INSERT INTO segment_comments (translation_id, user_id, content) VALUES ($1, $2, 'check this')`, p.translation, person.ID)
		}, false},
		{"a person's deleted comment", func(p machineProject) {
			run(t, pool, `INSERT INTO segment_comments (translation_id, user_id, content, deleted_at) VALUES ($1, $2, 'check this', now())`, p.translation, person.ID)
		}, false},
		{"an AI comment a person resolved", func(p machineProject) {
			run(t, pool, `INSERT INTO segment_comments (translation_id, content, resolved_at, resolved_by) VALUES ($1, 'AI: check', now(), $2)`, p.translation, person.ID)
		}, false},
		{"a content connector delivery that waits", delivery("pending"), false},
		{"a content connector delivery that failed", delivery("failed"), false},
		{"an ignored QA finding", func(p machineProject) {
			run(t, pool, `INSERT INTO qa_results (translation_id, check_type, severity, message, ignored, ignored_by)
				VALUES ($1, 'spelling', 'warning', 'typo', true, $2)`, p.translation, person.ID)
		}, false},
		{"event: step reopened", event("workflow.step_reopened"), false},
		{"event: file re-imported", event("file.reimported"), false},
		{"event: job cleared", event("job.translations_cleared"), false},
		{"event: details changed", event("project.metadata_updated"), false},
		{"event: a failed job re-run", event("job.rerun_started"), false},
		{"event: a person completed the job", eventBy("job.completed", &person.ID, `{"approved_count": 1}`), false},
		{"event: a since-deleted person completed the job", eventBy("job.completed", nil, `{"actor_name": "Pat"}`), false},
		{"event: XLIFF exported", eventBy("job.exported", &person.ID, `{"format": "xliff"}`), false},
		{"event: SDLXLIFF exported", eventBy("job.exported", &person.ID, `{"format": "sdlxliff"}`), false},
		{"event: Word review file exported", eventBy("job.exported", &person.ID, `{"format": "review_docx"}`), false},
		{"event: Excel review file exported", eventBy("job.exported", &person.ID, `{"format": "review_xlsx"}`), false},
		{"event: an export of no known format", eventBy("job.exported", &person.ID, `{}`), false},
		{"event: a person's analysis", eventBy("analysis.created", &person.ID, `{"name": "Quote", "job_count": 1}`), false},
		{"a person's lock, unlock or bulk confirm marked the job", func(p machineProject) {
			run(t, pool, `UPDATE jobs SET person_write_at = updated_at - interval '1 day' WHERE id = $1`, p.job)
		}, false},
		{"a translation written after its job closed", func(p machineProject) {
			run(t, pool, `UPDATE translations SET updated_at = (SELECT updated_at FROM jobs WHERE id = $2) + interval '1 hour' WHERE id = $1`, p.translation, p.job)
		}, false},
		{"archived", func(p machineProject) { testutil.SetProjectArchived(t, pool, p.id, true) }, false},
		{"a draft", func(p machineProject) { run(t, pool, `UPDATE projects SET status = 'draft' WHERE id = $1`, p.id) }, false},
		{"project changed 29 days ago", func(p machineProject) {
			run(t, pool, `UPDATE projects SET updated_at = $2 WHERE id = $1`, p.id, ago(29*day))
		}, false},
		{"an event 29 days ago", func(p machineProject) {
			run(t, pool, `INSERT INTO project_events (project_id, tenant_id, event_type, created_at) VALUES ($1, $2, 'file.downloaded', $3)`, p.id, org.ID, ago(29*day))
		}, false},
		{"file changed 29 days ago", func(p machineProject) {
			run(t, pool, `UPDATE files SET updated_at = $2 WHERE id = $1`, p.file, ago(29*day))
		}, false},
		{"job changed 29 days ago", func(p machineProject) {
			run(t, pool, `UPDATE jobs SET updated_at = $2 WHERE id = $1`, p.job, ago(29*day))
		}, false},
		{"translation written 29 days ago", func(p machineProject) {
			run(t, pool, `UPDATE translations SET updated_at = $2 WHERE id = $1`, p.translation, ago(29*day))
		}, false},
		{"event: the finished file exported", eventBy("job.exported", &person.ID, `{"format": "source"}`), true},
		{"event: the analysis an upload asked for", eventBy("analysis.created", &person.ID, `{"name": "Auto analysis", "trigger": "auto"}`), true},
		{"event: the original file downloaded", eventBy("file.downloaded", &person.ID, `{"file_name": "a.txt"}`), true},
		{"event: a translated MadCap Flare project downloaded", eventBy("file.flare_downloaded", &person.ID, `{"package_name": "Help.zip", "target_language": "de"}`), true},
		{"an AI comment", func(p machineProject) {
			run(t, pool, `INSERT INTO segment_comments (translation_id, content) VALUES ($1, 'AI: consider a shorter word')`, p.translation)
		}, true},
		{"a delivered content connector delivery", delivery("delivered"), true},
		{"history: unconfirmed by an AI engine", func(p machineProject) {
			run(t, pool, `INSERT INTO translation_history (translation_id, tenant_id, kind, created_by, ai_engine_id) VALUES ($1, $2, 'unconfirmed', $3, $4)`,
				p.translation, org.ID, person.ID, engine.ID)
		}, true},
		{"an exact TM match", func(p machineProject) {
			run(t, pool, `UPDATE translations SET status = 'approved', locked = true, tm_match_percent = 101 WHERE id = $1`, p.translation)
			run(t, pool, `INSERT INTO translation_history (translation_id, tenant_id, kind) VALUES ($1, $2, 'tm')`, p.translation, org.ID)
		}, true},
	}
	ids := make([]int64, len(cases))
	for i, c := range cases {
		p := seedMachineProject(t, pool, q, org.ID)
		testutil.AgeProject(t, pool, p.id, 400*day)
		c.change(p)
		ids[i] = p.id
	}
	inDemo := seedMachineProject(t, pool, q, demo.ID)
	testutil.AgeProject(t, pool, inDemo.id, 400*day)
	baseline := seedMachineProject(t, pool, q, org.ID)
	testutil.AgeProject(t, pool, baseline.id, 400*day)

	if err := machineonly.New(q).Sweep(ctx, now); err != nil {
		t.Fatal(err)
	}
	if !deleted(t, pool, baseline.id) {
		t.Fatal("the unchanged project was kept: every case below proves nothing")
	}
	if deleted(t, pool, inDemo.id) {
		t.Error("a project of the demo organization: deleted, want kept")
	}
	for i, c := range cases {
		if got := deleted(t, pool, ids[i]); got != c.deleted {
			t.Errorf("%s: deleted = %v, want %v", c.name, got, c.deleted)
		}
	}
}

// A test organization's machine-only project goes at 30 days by this rule,
// before the test organization's own 60 days.
func TestIntegrationSweep_TestOrganization(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	org := testutil.SeedTenant(t, q, "Acme")
	testID, err := auth.EnsureTestOrg(ctx, pool, org.ID)
	if err != nil {
		t.Fatal(err)
	}
	p := seedMachineProject(t, pool, q, testID)
	testutil.AgeProject(t, pool, p.id, 31*day)
	if err := machineonly.New(q).Sweep(ctx, time.Now()); err != nil {
		t.Fatal(err)
	}
	if !deleted(t, pool, p.id) {
		t.Error("a test organization's machine-only project idle 31 days: kept, want deleted")
	}
}

// One statement marks one project, so it reads one project's translations,
// and the sweep walks on: all five old projects go, and the new one between
// them stays.
func TestIntegrationSweep_OneProjectPerStatement(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	org := testutil.SeedTenant(t, q, "Acme")
	var old []int64
	for i := 0; i < 5; i++ {
		p := seedMachineProject(t, pool, q, org.ID)
		testutil.AgeProject(t, pool, p.id, 31*day)
		old = append(old, p.id)
		if i == 2 {
			seedMachineProject(t, pool, q, org.ID)
		}
	}
	before := pgtype.Timestamptz{Time: time.Now().Add(-machineonly.RetainFor), Valid: true}
	res, err := q.MarkMachineOnlyProjectsDeleted(ctx, machineonly.SweepParams(0, before))
	if err != nil {
		t.Fatal(err)
	}
	if res.LastID != old[0] || res.Deleted != 1 {
		t.Fatalf("one statement = %+v, want only project %d", res, old[0])
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM projects WHERE deleted_at IS NOT NULL`); n != 1 {
		t.Fatalf("one statement marked %d projects, want 1", n)
	}

	if err := machineonly.New(q).Sweep(ctx, time.Now()); err != nil {
		t.Fatal(err)
	}
	for _, id := range old {
		if !deleted(t, pool, id) {
			t.Errorf("project %d: kept, want deleted", id)
		}
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM projects WHERE deleted_at IS NULL`); n != 1 {
		t.Errorf("%d live projects, want the 1 new one", n)
	}
}
