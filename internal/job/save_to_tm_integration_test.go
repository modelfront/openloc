package job_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// Save to TM writes a job's or a file's segments to the project's write TMs on
// demand, as confirmed entries, without touching the workflow.

type saveToTMSummary struct {
	Written            int      `json:"written"`
	Unchanged          int      `json:"unchanged"`
	TMWrites           int      `json:"tm_writes"`
	NoWriteTMLanguages []string `json:"no_write_tm_languages"`
	Skipped            struct {
		Empty        int `json:"empty"`
		Unconfirmed  int `json:"unconfirmed"`
		AutoApproved int `json:"auto_approved"`
		NoWriteTM    int `json:"no_write_tm"`
	} `json:"skipped"`
}

// saveToTMFixture is one project with a read_write TM and one file whose de
// job holds one segment of every kind Save to TM sorts.
type saveToTMFixture struct {
	pool                  *pgxpool.Pool
	q                     db.Querier
	router                http.Handler
	tenantID              int64
	owner, manager, lingu db.User
	project               db.Project
	fileID, jobID, tmID   int64
}

func newSaveToTMFixture(t *testing.T, targetLangs ...string) saveToTMFixture {
	t.Helper()
	pool, q, cleanup := testutil.SetupTestDB(t)
	t.Cleanup(cleanup)
	if len(targetLangs) == 0 {
		targetLangs = []string{"de"}
	}
	f := saveToTMFixture{pool: pool, q: q, router: apptest.NewTestRouter(pool)}
	tenant := testutil.SeedTenant(t, q, "SaveToTMCo")
	f.tenantID = tenant.ID
	f.owner = testutil.SeedUserWithRole(t, q, tenant.ID, "owner@savetotm.test", "pass", "owner")
	f.manager = testutil.SeedUserWithRole(t, q, tenant.ID, "pm@savetotm.test", "pass", "project_manager")
	f.lingu = testutil.SeedUserWithRole(t, q, tenant.ID, "lingu@savetotm.test", "pass", "linguist")
	f.project = testutil.SeedProject(t, q, tenant.ID, "Save to TM Project", "en", targetLangs)
	tm := testutil.SeedTM(t, q, tenant.ID, "Save to TM TM")
	f.tmID = tm.ID
	if _, err := q.CreateSettingsTMAssignment(context.Background(), db.CreateSettingsTMAssignmentParams{
		SettingsProfileID: f.project.SettingsProfileID, TmID: tm.ID, Mode: "read_write", Priority: 1,
	}); err != nil {
		t.Fatalf("seed TM assignment: %v", err)
	}
	file := testutil.SeedFile(t, q, f.project.ID, "f.txt", db.FileFormatTxt)
	f.fileID = file.ID
	for i, lang := range targetLangs {
		job := testutil.SeedJob(t, q, file.ID, lang)
		if i == 0 {
			f.jobID = job.ID
		}
	}
	return f
}

// seedSegment adds a segment with a translation in every language given:
// status, confirmed_via and target text ("" = no text).
func (f saveToTMFixture) seedSegment(t *testing.T, pos int32, source string, status db.TranslationStatus, confirmedVia, target string, langs ...string) {
	t.Helper()
	seg := testutil.SeedSegment(t, f.q, f.fileID, source, pos)
	for _, lang := range langs {
		tr := testutil.SeedTranslation(t, f.q, seg.ID, lang, status)
		var text *string
		if target != "" {
			text = &target
		}
		if _, err := f.pool.Exec(context.Background(),
			`UPDATE translations SET active_text = $1, status = $2, confirmed_via = $3 WHERE id = $4`,
			text, status, confirmedVia, tr.ID); err != nil {
			t.Fatalf("set translation: %v", err)
		}
	}
}

// seedEveryKind seeds one segment of each kind in the given languages.
func (f saveToTMFixture) seedEveryKind(t *testing.T, langs ...string) {
	t.Helper()
	f.seedSegment(t, 0, "Approved by a person", db.TranslationStatusApproved, "user", "Von einer Person", langs...)
	f.seedSegment(t, 1, "Imported as confirmed", db.TranslationStatusApproved, "file_import", "Importiert", langs...)
	f.seedSegment(t, 2, "Approved by an AI step", db.TranslationStatusAutoApproved, "user", "Von KI", langs...)
	f.seedSegment(t, 3, "Confirmed by the assistant", db.TranslationStatusApproved, "assistant", "Vom Assistenten", langs...)
	f.seedSegment(t, 4, "Translated, not confirmed", db.TranslationStatusNeedsReview, "user", "Nicht bestaetigt", langs...)
	f.seedSegment(t, 5, "Not translated", db.TranslationStatusNeedsReview, "user", "", langs...)
}

func (f saveToTMFixture) post(t *testing.T, path string, body any, user db.User, role string) (int, saveToTMSummary) {
	t.Helper()
	rec := testutil.DoRequestWithRole(t, f.router, "POST", path, body, user.ID, f.tenantID, role)
	var out struct {
		Data saveToTMSummary `json:"data"`
	}
	if rec.Code == http.StatusOK {
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode: %v (raw: %s)", err, rec.Body.String())
		}
	}
	return rec.Code, out.Data
}

func (f saveToTMFixture) jobPath() string  { return fmt.Sprintf("/api/jobs/%d/save-to-tm", f.jobID) }
func (f saveToTMFixture) filePath() string { return fmt.Sprintf("/api/files/%d/save-to-tm", f.fileID) }

// tmSources lists the TM's sources with their entry status.
func (f saveToTMFixture) tmSources(t *testing.T) map[string]string {
	t.Helper()
	rows, err := f.pool.Query(context.Background(),
		`SELECT source_text, status::text FROM translation_memory WHERE tm_id = $1`, f.tmID)
	if err != nil {
		t.Fatalf("list TM entries: %v", err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var src, status string
		if err := rows.Scan(&src, &status); err != nil {
			t.Fatalf("scan: %v", err)
		}
		out[src] = status
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows: %v", err)
	}
	return out
}

func assertSources(t *testing.T, got map[string]string, want ...string) {
	t.Helper()
	if len(got) != len(want) {
		t.Errorf("TM holds %d sources %v, want %v", len(got), got, want)
	}
	for _, src := range want {
		status, ok := got[src]
		if !ok {
			t.Errorf("TM is missing %q (got %v)", src, got)
			continue
		}
		if status != "confirmed" {
			t.Errorf("TM entry %q is %s, want confirmed", src, status)
		}
	}
}

// By default it writes what a person approved, here or in an imported file,
// and leaves out machine approvals, unconfirmed and empty segments. The job
// stays where it is.
func TestIntegrationSaveToTM_Job_DefaultWritesPersonApproved(t *testing.T) {
	f := newSaveToTMFixture(t)
	f.seedEveryKind(t, "de")

	code, sum := f.post(t, f.jobPath(), map[string]any{}, f.manager, "project_manager")
	if code != http.StatusOK {
		t.Fatalf("status = %d, want 200", code)
	}
	assertSources(t, f.tmSources(t), "Approved by a person", "Imported as confirmed")
	if sum.Written != 2 || sum.TMWrites != 2 {
		t.Errorf("written = %d, tm_writes = %d, want 2 and 2", sum.Written, sum.TMWrites)
	}
	if sum.Skipped.AutoApproved != 2 || sum.Skipped.Unconfirmed != 1 || sum.Skipped.Empty != 1 || sum.Skipped.NoWriteTM != 0 {
		t.Errorf("skipped = %+v, want auto_approved 2, unconfirmed 1, empty 1", sum.Skipped)
	}
	var status string
	if err := f.pool.QueryRow(context.Background(), `SELECT status FROM jobs WHERE id = $1`, f.jobID).Scan(&status); err != nil {
		t.Fatalf("read job: %v", err)
	}
	if status == "completed" {
		t.Error("Save to TM must not complete the job")
	}
}

// With the project setting on (PATCH /settings, read back by GET), machine
// approvals (AI step, assistant) are written too.
func TestIntegrationSaveToTM_Job_SettingIncludesAutoApproved(t *testing.T) {
	f := newSaveToTMFixture(t)
	f.seedEveryKind(t, "de")
	settingsPath := fmt.Sprintf("/api/projects/%d/settings", f.project.ID)
	rec := testutil.DoRequestWithRole(t, f.router, "PATCH", settingsPath,
		map[string]any{"tm_save_auto_approved": true}, f.owner.ID, f.tenantID, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)
	rec = testutil.DoRequestWithRole(t, f.router, "GET", settingsPath, nil, f.owner.ID, f.tenantID, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)
	var got struct {
		Data struct {
			Project struct {
				TMSaveAutoApproved bool `json:"tm_save_auto_approved"`
			} `json:"project"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode settings: %v", err)
	}
	if !got.Data.Project.TMSaveAutoApproved {
		t.Fatalf("GET settings: tm_save_auto_approved = false after PATCH true (raw: %s)", rec.Body.String())
	}

	code, sum := f.post(t, f.jobPath(), map[string]any{}, f.manager, "project_manager")
	if code != http.StatusOK {
		t.Fatalf("status = %d, want 200", code)
	}
	assertSources(t, f.tmSources(t), "Approved by a person", "Imported as confirmed", "Approved by an AI step", "Confirmed by the assistant")
	if sum.Written != 4 || sum.Skipped.AutoApproved != 0 || sum.Skipped.Unconfirmed != 1 {
		t.Errorf("summary = %+v, want written 4, auto_approved 0, unconfirmed 1", sum)
	}
}

// include_unconfirmed writes translated segments nobody confirmed; machine
// approvals still follow the setting.
func TestIntegrationSaveToTM_Job_IncludeUnconfirmed(t *testing.T) {
	f := newSaveToTMFixture(t)
	f.seedEveryKind(t, "de")

	code, sum := f.post(t, f.jobPath(), map[string]any{"include_unconfirmed": true}, f.owner, "owner")
	if code != http.StatusOK {
		t.Fatalf("status = %d, want 200", code)
	}
	assertSources(t, f.tmSources(t), "Approved by a person", "Imported as confirmed", "Translated, not confirmed")
	if sum.Written != 3 || sum.Skipped.Unconfirmed != 0 || sum.Skipped.AutoApproved != 2 || sum.Skipped.Empty != 1 {
		t.Errorf("summary = %+v, want written 3, unconfirmed 0, auto_approved 2, empty 1", sum)
	}
}

// A pending entry a confirm wrote earlier in this project becomes confirmed.
func TestIntegrationSaveToTM_Job_PromotesPendingEntry(t *testing.T) {
	f := newSaveToTMFixture(t)
	f.seedSegment(t, 0, "Pending source", db.TranslationStatusApproved, "user", "Ausstehend", "de")
	if _, err := f.pool.Exec(context.Background(), `
		INSERT INTO translation_memory (tm_id, source_language, target_language, source_text, target_text, status, project_id)
		VALUES ($1, 'en', 'de', 'Pending source', 'Ausstehend', 'pending', $2)`, f.tmID, f.project.ID); err != nil {
		t.Fatalf("seed pending entry: %v", err)
	}

	code, sum := f.post(t, f.jobPath(), map[string]any{}, f.manager, "project_manager")
	if code != http.StatusOK {
		t.Fatalf("status = %d, want 200", code)
	}
	assertSources(t, f.tmSources(t), "Pending source")
	// Promoting a pending entry is a write, not "already up to date".
	if sum.Written != 1 || sum.Unchanged != 0 {
		t.Errorf("summary = %+v, want written 1, unchanged 0", sum)
	}
}

// No write TM for the language pair: nothing is written and the summary says
// why.
func TestIntegrationSaveToTM_Job_NoWriteTM(t *testing.T) {
	f := newSaveToTMFixture(t)
	f.seedEveryKind(t, "de")
	if _, err := f.pool.Exec(context.Background(),
		`UPDATE settings_tm_assignments SET mode = 'read' WHERE settings_profile_id = $1`, f.project.SettingsProfileID); err != nil {
		t.Fatalf("make TM read-only: %v", err)
	}

	code, sum := f.post(t, f.jobPath(), map[string]any{}, f.manager, "project_manager")
	if code != http.StatusOK {
		t.Fatalf("status = %d, want 200", code)
	}
	assertSources(t, f.tmSources(t))
	if sum.Written != 0 || sum.Skipped.NoWriteTM != 2 {
		t.Errorf("summary = %+v, want written 0, no_write_tm 2", sum)
	}
	if len(sum.NoWriteTMLanguages) != 1 || sum.NoWriteTMLanguages[0] != "de" {
		t.Errorf("no_write_tm_languages = %v, want [de]", sum.NoWriteTMLanguages)
	}
}

// A second run counts what the TM already holds as unchanged, not as written;
// a changed target counts as written again.
func TestIntegrationSaveToTM_Job_SecondRunCountsUnchanged(t *testing.T) {
	f := newSaveToTMFixture(t)
	f.seedEveryKind(t, "de")
	if code, sum := f.post(t, f.jobPath(), map[string]any{}, f.manager, "project_manager"); code != http.StatusOK || sum.Written != 2 || sum.Unchanged != 0 {
		t.Fatalf("first run: status %d, summary %+v, want written 2, unchanged 0", code, sum)
	}
	code, sum := f.post(t, f.jobPath(), map[string]any{}, f.manager, "project_manager")
	if code != http.StatusOK || sum.Written != 0 || sum.Unchanged != 2 {
		t.Errorf("second run: status %d, summary %+v, want written 0, unchanged 2", code, sum)
	}
	if _, err := f.pool.Exec(context.Background(), `
		UPDATE translations t SET active_text = 'Von einer Person, neu'
		FROM segments s WHERE s.id = t.segment_id AND s.source_text = 'Approved by a person'`); err != nil {
		t.Fatalf("edit target: %v", err)
	}
	code, sum = f.post(t, f.jobPath(), map[string]any{}, f.manager, "project_manager")
	if code != http.StatusOK || sum.Written != 1 || sum.Unchanged != 1 {
		t.Errorf("after an edit: status %d, summary %+v, want written 1, unchanged 1", code, sum)
	}
}

// The file action covers every language of the file.
func TestIntegrationSaveToTM_File_AllLanguages(t *testing.T) {
	f := newSaveToTMFixture(t, "de", "fr")
	f.seedEveryKind(t, "de", "fr")

	code, sum := f.post(t, f.filePath(), map[string]any{}, f.manager, "project_manager")
	if code != http.StatusOK {
		t.Fatalf("status = %d, want 200", code)
	}
	if sum.Written != 4 || sum.TMWrites != 4 || sum.Skipped.AutoApproved != 4 || sum.Skipped.Unconfirmed != 2 || sum.Skipped.Empty != 2 {
		t.Errorf("summary = %+v, want written 4, auto_approved 4, unconfirmed 2, empty 2", sum)
	}
	if n := testutil.CountRows(t, f.pool,
		`SELECT count(*) FROM translation_memory WHERE tm_id = $1 AND target_language = 'fr'`, f.tmID); n != 2 {
		t.Errorf("fr entries = %d, want 2", n)
	}
}

// A linguist, even one assigned to the job, may not run it.
func TestIntegrationSaveToTM_LinguistForbidden(t *testing.T) {
	f := newSaveToTMFixture(t)
	f.seedEveryKind(t, "de")
	seedPlainWorkflow(t, f.q, f.project.SettingsProfileID, f.jobID, f.lingu.ID, "translation")

	if code, _ := f.post(t, f.jobPath(), map[string]any{}, f.lingu, "linguist"); code != http.StatusForbidden {
		t.Errorf("job: status = %d, want 403", code)
	}
	if code, _ := f.post(t, f.filePath(), map[string]any{}, f.lingu, "linguist"); code != http.StatusForbidden {
		t.Errorf("file: status = %d, want 403", code)
	}
	assertSources(t, f.tmSources(t))
}

// Another organization's job or file is not found.
func TestIntegrationSaveToTM_CrossTenantNotFound(t *testing.T) {
	f := newSaveToTMFixture(t)
	f.seedEveryKind(t, "de")
	other := testutil.SeedTenant(t, f.q, "OtherSaveToTMCo")
	intruder := testutil.SeedUserWithRole(t, f.q, other.ID, "owner@othersavetotm.test", "pass", "owner")

	for _, path := range []string{f.jobPath(), f.filePath()} {
		rec := testutil.DoRequestWithRole(t, f.router, "POST", path, map[string]any{}, intruder.ID, other.ID, "owner")
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s: status = %d, want 404", path, rec.Code)
		}
	}
	assertSources(t, f.tmSources(t))
}

// Job completion keeps machine approvals out of the TM even when the Save to
// TM setting lets that action write them.
func TestIntegrationSaveToTM_SettingDoesNotChangeCompletion(t *testing.T) {
	f := newSaveToTMFixture(t)
	f.seedEveryKind(t, "de")
	if _, err := f.pool.Exec(context.Background(),
		`UPDATE settings_profiles SET tm_save_auto_approved = true WHERE id = $1`, f.project.SettingsProfileID); err != nil {
		t.Fatalf("turn setting on: %v", err)
	}

	rec := testutil.DoRequestWithRole(t, f.router, "POST",
		fmt.Sprintf("/api/jobs/%d/complete", f.jobID), nil, f.owner.ID, f.tenantID, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)
	// Completion writes what a person confirmed in the app, and nothing else:
	// not the machine approvals, not the file's confirmations.
	assertSources(t, f.tmSources(t), "Approved by a person")
}

// A split makes language rows for one language and leaves the shared row to
// the others: each job saves its own rows, and the other language's rows are
// not counted as empty.
func TestIntegrationSaveToTM_SplitRowsBelongToTheirLanguage(t *testing.T) {
	f := newSaveToTMFixture(t, "de", "fr")
	f.seedSegment(t, 0, "Shared sentence.", db.TranslationStatusApproved, "user", "Gemeinsam", "de", "fr")
	// fr split the second segment: its shared row keeps only the de translation,
	// and fr owns a language row in its place.
	f.seedSegment(t, 1, "First half. Second half.", db.TranslationStatusApproved, "user", "Beide Haelften", "de")
	split := testutil.SeedLanguageSegment(t, f.q, f.fileID, "fr", "First half.", 1, 1, "k1")
	tr := testutil.SeedTranslation(t, f.q, split.ID, "fr", db.TranslationStatusApproved)
	if _, err := f.pool.Exec(context.Background(),
		`UPDATE translations SET active_text = 'Premiere moitie', confirmed_via = 'user' WHERE id = $1`, tr.ID); err != nil {
		t.Fatalf("set split translation: %v", err)
	}

	code, sum := f.post(t, f.filePath(), map[string]any{}, f.manager, "project_manager")
	if code != http.StatusOK {
		t.Fatalf("status = %d, want 200", code)
	}
	if sum.Written != 4 || sum.Skipped.Empty != 0 {
		t.Errorf("summary = %+v, want written 4 (2 per language), empty 0", sum)
	}
}

// A segment counts as unchanged only when every write TM already holds it: one
// TM holding it is not enough, and the run fills the other.
func TestIntegrationSaveToTM_Job_UnchangedNeedsEveryWriteTM(t *testing.T) {
	f := newSaveToTMFixture(t)
	f.seedSegment(t, 0, "Held by one TM", db.TranslationStatusApproved, "user", "In einem TM", "de")
	if code, _ := f.post(t, f.jobPath(), map[string]any{}, f.manager, "project_manager"); code != http.StatusOK {
		t.Fatalf("first run: status = %d, want 200", code)
	}
	second := testutil.SeedTM(t, f.q, f.tenantID, "Second write TM")
	if _, err := f.q.CreateSettingsTMAssignment(context.Background(), db.CreateSettingsTMAssignmentParams{
		SettingsProfileID: f.project.SettingsProfileID, TmID: second.ID, Mode: "read_write", Priority: 2,
	}); err != nil {
		t.Fatalf("assign second TM: %v", err)
	}

	code, sum := f.post(t, f.jobPath(), map[string]any{}, f.manager, "project_manager")
	if code != http.StatusOK || sum.Written != 1 || sum.Unchanged != 0 {
		t.Errorf("status %d, summary %+v, want written 1, unchanged 0", code, sum)
	}
	if n := testutil.CountRows(t, f.pool,
		`SELECT count(*) FROM translation_memory WHERE tm_id = $1 AND source_text = 'Held by one TM' AND status = 'confirmed'`, second.ID); n != 1 {
		t.Errorf("second TM entries = %d, want 1", n)
	}
}

// A change in the target's tags alone is a change, and a source repeated in the
// file is up to date once the TM holds its last target.
func TestIntegrationSaveToTM_Job_UnchangedLooksAtTagsAndLastRepeat(t *testing.T) {
	f := newSaveToTMFixture(t)
	f.seedSegment(t, 0, "Tagged source", db.TranslationStatusApproved, "user", "Mit Tag", "de")
	f.seedSegment(t, 1, "Repeated source", db.TranslationStatusApproved, "user", "Erste Fassung", "de")
	f.seedSegment(t, 2, "Repeated source", db.TranslationStatusApproved, "user", "Zweite Fassung", "de")
	setRich := func(rich string) {
		t.Helper()
		if _, err := f.pool.Exec(context.Background(), `
			UPDATE translations t SET active_rich_text = $1
			FROM segments s WHERE s.id = t.segment_id AND s.source_text = 'Tagged source'`, rich); err != nil {
			t.Fatalf("set tags: %v", err)
		}
	}
	setRich(`Mit <x id="1"/>Tag`)
	if code, sum := f.post(t, f.jobPath(), map[string]any{}, f.manager, "project_manager"); code != http.StatusOK || sum.Written != 3 {
		t.Fatalf("first run: status %d, summary %+v, want written 3", code, sum)
	}
	code, sum := f.post(t, f.jobPath(), map[string]any{}, f.manager, "project_manager")
	if code != http.StatusOK || sum.Written != 0 || sum.Unchanged != 3 {
		t.Errorf("second run: status %d, summary %+v, want written 0, unchanged 3", code, sum)
	}
	setRich(`Mit <x id="2"/>Tag`)
	code, sum = f.post(t, f.jobPath(), map[string]any{}, f.manager, "project_manager")
	if code != http.StatusOK || sum.Written != 1 || sum.Unchanged != 2 {
		t.Errorf("after a tag change: status %d, summary %+v, want written 1, unchanged 2", code, sum)
	}
}

func TestIntegrationSaveToTM_ProfileControlsManualSave(t *testing.T) {
	f := newSaveToTMFixture(t)
	f.seedEveryKind(t, "de")
	project := fmt.Sprintf("/api/projects/%d", f.project.ID)
	request := func(method, path string, body any, status int) []byte {
		t.Helper()
		rec := testutil.DoRequestWithRole(t, f.router, method, path, body, f.owner.ID, f.tenantID, "owner")
		testutil.AssertStatus(t, rec, status)
		return rec.Body.Bytes()
	}

	var created struct {
		Data struct {
			ID      int64 `json:"id"`
			Enabled bool  `json:"tm_save_auto_approved"`
		} `json:"data"`
	}
	body := request("POST", "/api/tm-profiles", map[string]any{
		"name": "Manual saves",
		"tms":  []map[string]any{{"tm_id": f.tmID, "mode": "read_write"}},
	}, http.StatusCreated)
	if err := json.Unmarshal(body, &created); err != nil || created.Data.Enabled {
		t.Fatalf("expected AI saves off by default: %s", body)
	}
	profile := fmt.Sprintf("/api/tm-profiles/%d", created.Data.ID)
	request("PATCH", project+"/settings", map[string]any{"tm_profile_id": created.Data.ID}, http.StatusOK)
	enable := map[string]any{"tm_save_auto_approved": true}
	request("PATCH", project+"/settings", enable, http.StatusConflict)
	request("PATCH", profile, enable, http.StatusOK)
	check := func(enabled bool) {
		t.Helper()
		var got struct {
			Data struct {
				Project struct {
					Enabled *bool `json:"tm_save_auto_approved"`
				} `json:"project"`
			} `json:"data"`
		}
		body := request("GET", project+"/settings", nil, http.StatusOK)
		if err := json.Unmarshal(body, &got); err != nil || got.Data.Project.Enabled == nil || *got.Data.Project.Enabled != enabled {
			t.Fatalf("expected effective AI saves = %v: %s", enabled, body)
		}
	}
	check(true)
	code, sum := f.post(t, f.jobPath(), map[string]any{}, f.manager, "project_manager")
	if code != http.StatusOK || sum.Written != 4 || sum.Skipped.AutoApproved != 0 {
		t.Fatalf("linked save: status %d, summary %+v", code, sum)
	}
	request("PATCH", profile, map[string]any{"tm_save_auto_approved": false}, http.StatusOK)
	check(false)
	request("PATCH", profile, enable, http.StatusOK)
	request("POST", project+"/tms/detach", nil, http.StatusOK)
	request("PATCH", profile, map[string]any{"tm_save_auto_approved": false}, http.StatusOK)
	check(true)
}
