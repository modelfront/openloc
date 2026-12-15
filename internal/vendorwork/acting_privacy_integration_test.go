package vendorwork_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/pipeline"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// named gives the fixture's people names that differ from their emails, so a
// response that shows an email can be told from one that shows a name.
func (f actingFixture) named(t *testing.T) {
	t.Helper()
	for id, name := range map[int64]string{f.vLing.ID: "Vera Vendor", f.inLinguist.ID: "Clara Client", f.owner.ID: "Olga Owner"} {
		if _, err := f.pool.Exec(context.Background(), `UPDATE users SET name = $1 WHERE id = $2`, name, id); err != nil {
			t.Fatal(err)
		}
	}
}

// The client never sees a vendor's member: comments, segment history, holds,
// a save conflict, an ignored QA finding and a quick-added term all name the
// vendor org. The member sees their own work by name, and the client's people
// by name, never by email.
func TestIntegrationVendorWorkShowsTheVendorToTheClient(t *testing.T) {
	f := newActingFixture(t)
	f.named(t)
	ctx := context.Background()
	// The client's linguist has the Review step in-house.
	if _, err := f.pool.Exec(ctx, `UPDATE job_step_assignments SET assigned_to = $1 WHERE id = $2`, f.inLinguist.ID, f.review); err != nil {
		t.Fatal(err)
	}
	base := testutil.SeedTermBase(t, f.q, f.client.ID, "Main", "en", "de")
	if _, err := f.q.CreateSettingsTermAssignment(ctx, db.CreateSettingsTermAssignmentParams{
		SettingsProfileID: f.project.SettingsProfileID, TermBaseID: base.ID,
		SourceLanguage: "en", TargetLanguage: "de", Mode: "read_write", Priority: 1,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(ctx, `INSERT INTO qa_results (translation_id, check_type, severity, message) VALUES ($1, 'number_consistency', 'warning', 'a number')`, f.translationID); err != nil {
		t.Fatal(err)
	}

	steps := f.as(t, f.vLing, f.vendor, "linguist", "GET", fmt.Sprintf("/api/jobs/%d/workflow/steps", f.job.ID), nil)
	want(t, "the job's steps", steps, http.StatusOK)
	if !strings.Contains(steps.body, "Clara Client") || strings.Contains(steps.body, "ling@client.test") {
		t.Errorf("the vendor member's step list: want the client's linguist by name only: %s", steps.body)
	}

	save := fmt.Sprintf("/api/files/%d/translations/%d", f.fileID, f.translationID)
	want(t, "a save", f.as(t, f.vLing, f.vendor, "linguist", "PUT", save, map[string]any{"human_text": "Hallo"}), http.StatusOK)
	// The client saves over it from a stale copy, before the member holds the
	// segment: the conflict names who saved last.
	client := map[string]*testRec{"save conflict": f.as(t, f.owner, f.client, "owner", "PUT", save,
		map[string]any{"human_text": "Hallo!", "expected_updated_at": "2000-01-01T00:00:00Z"})}
	if !strings.Contains(client["save conflict"].body, `"edited_by_name"`) {
		t.Fatalf("the stale save did not get the conflict payload: %s", client["save conflict"].body)
	}
	f.setLinguistComments(t, true)
	want(t, "a comment", f.as(t, f.vLing, f.vendor, "linguist", "POST",
		fmt.Sprintf("/api/translations/%d/comments", f.translationID), map[string]any{"content": "Checked", "share": true}), http.StatusCreated)
	want(t, "a hold", f.as(t, f.vLing, f.vendor, "linguist", "PUT",
		fmt.Sprintf("/api/jobs/%d/holds/%d", f.job.ID, f.translationID), map[string]any{"tab_id": "t1"}), http.StatusOK)
	want(t, "an ignore", f.as(t, f.vLing, f.vendor, "linguist", "POST",
		fmt.Sprintf("/api/translations/%d/qa/number_consistency/ignore", f.translationID), nil), http.StatusOK)
	want(t, "a quick-added term", f.as(t, f.vLing, f.vendor, "linguist", "POST", fmt.Sprintf("/api/jobs/%d/terms", f.job.ID),
		map[string]any{"term_base_id": base.ID, "source_term": "hello", "target_term": "hallo"}), http.StatusCreated)

	for label, path := range map[string]string{
		"comments": fmt.Sprintf("/api/translations/%d/comments", f.translationID),
		"history":  fmt.Sprintf("/api/translations/%d/history", f.translationID),
		"holds":    fmt.Sprintf("/api/jobs/%d/holds", f.job.ID),
		"QA":       fmt.Sprintf("/api/translations/%d/qa", f.translationID),
		"terms":    fmt.Sprintf("/api/terminology/%d/concepts", base.ID),
		"edits":    fmt.Sprintf("/api/jobs/%d/editor/edits", f.job.ID),
	} {
		client[label] = f.as(t, f.owner, f.client, "owner", "GET", path, nil)
	}
	for label, r := range client {
		if label == "save conflict" {
			want(t, label, r, http.StatusConflict)
		} else {
			want(t, label, r, http.StatusOK)
		}
		if !strings.Contains(r.body, "Vendor One") || strings.Contains(r.body, "Vera Vendor") || strings.Contains(r.body, "secret-person") {
			t.Errorf("the client's %s: want the vendor org, never its member: %s", label, r.body)
		}
	}

	// The member sees their own work by name, and the client's people by
	// name only.
	want(t, "the owner's comment", f.as(t, f.owner, f.client, "owner", "POST",
		fmt.Sprintf("/api/translations/%d/comments", f.translationID), map[string]any{"content": "Thanks"}), http.StatusCreated)
	r := f.as(t, f.vLing, f.vendor, "linguist", "GET", fmt.Sprintf("/api/translations/%d/comments", f.translationID), nil)
	want(t, "the member's comments", r, http.StatusOK)
	if !strings.Contains(r.body, "Vera Vendor") || !strings.Contains(r.body, "Olga Owner") || strings.Contains(r.body, "owner@client.test") {
		t.Errorf("the vendor member's comments: want both authors by name, no email: %s", r.body)
	}
	r = f.as(t, f.vLing, f.vendor, "linguist", "GET", fmt.Sprintf("/api/jobs/%d/editor/edits", f.job.ID), nil)
	want(t, "the member's edits", r, http.StatusOK)
	if !strings.Contains(r.body, "Vera Vendor") || strings.Contains(r.body, "Vendor One") {
		t.Errorf("the vendor member's Edited by: want their own name, not the vendor: %s", r.body)
	}
}

// The editor's Edited by filter keys a vendor's edits, saved or still a
// draft, by the vendor org's id negated and names the vendor; a person who is
// also a member of the client is named, by their own id.
func TestIntegrationVendorEditsKeyTheVendor(t *testing.T) {
	f := newActingFixture(t)
	draftSeg := testutil.SeedSegment(t, f.q, f.fileID, "World", 1)
	draft := testutil.SeedTranslation(t, f.q, draftSeg.ID, "de", db.TranslationStatusNeedsReview)
	bothSeg := testutil.SeedSegment(t, f.q, f.fileID, "Again", 2)
	both := testutil.SeedTranslation(t, f.q, bothSeg.ID, "de", db.TranslationStatusNeedsReview)
	testutil.SeedMembership(t, f.q, f.vAdmin.ID, f.client.ID, "linguist")

	path := func(id int64) string { return fmt.Sprintf("/api/files/%d/translations/%d", f.fileID, id) }
	want(t, "a save", f.as(t, f.vLing, f.vendor, "linguist", "PUT", path(f.translationID), map[string]any{"human_text": "Hallo"}), http.StatusOK)
	want(t, "a draft", f.as(t, f.vLing, f.vendor, "linguist", "PUT", path(draft.ID)+"/draft", map[string]any{"human_text": "Welt"}), http.StatusOK)
	want(t, "a client member's draft", f.as(t, f.vAdmin, f.vendor, "admin", "PUT", path(both.ID)+"/draft", map[string]any{"human_text": "Nochmal"}), http.StatusOK)

	r := f.as(t, f.owner, f.client, "owner", "GET", fmt.Sprintf("/api/jobs/%d/editor/edits", f.job.ID), nil)
	want(t, "the client's edits", r, http.StatusOK)
	var got struct {
		Data struct {
			SegmentIDs []int64 `json:"segment_ids"`
			UserIDs    []int64 `json:"user_ids"`
			Editors    []struct {
				ID   int64  `json:"id"`
				Name string `json:"name"`
			} `json:"editors"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(r.body), &got); err != nil {
		t.Fatalf("%v: %s", err, r.body)
	}
	vendorKey := -f.vendor.ID
	var savedSeg int64
	if err := f.pool.QueryRow(context.Background(), `SELECT segment_id FROM translations WHERE id = $1`, f.translationID).Scan(&savedSeg); err != nil {
		t.Fatal(err)
	}
	wantBy := map[int64]int64{savedSeg: vendorKey, draftSeg.ID: vendorKey, bothSeg.ID: f.vAdmin.ID}
	gotBy := map[int64]int64{}
	for i, seg := range got.Data.SegmentIDs {
		gotBy[seg] = got.Data.UserIDs[i]
	}
	if fmt.Sprint(gotBy) != fmt.Sprint(wantBy) {
		t.Errorf("the client's edits by segment: got %v, want %v", gotBy, wantBy)
	}
	names := map[int64]string{}
	for _, e := range got.Data.Editors {
		names[e.ID] = e.Name
	}
	if len(names) != 2 || names[vendorKey] != "Vendor One" || names[f.vAdmin.ID] != f.vAdmin.Name {
		t.Errorf("the client's editors: got %v, want the vendor as %d and the client member by name", names, vendorKey)
	}
}

// A segment a vendor's member holds is refused to the client with the vendor
// org's name, never the member's name or email.
func TestIntegrationVendorHoldRefusalNamesTheVendor(t *testing.T) {
	f := newActingFixture(t)
	if _, err := f.pool.Exec(context.Background(), `UPDATE users SET name = '' WHERE id = $1`, f.vLing.ID); err != nil {
		t.Fatal(err)
	}
	hold := fmt.Sprintf("/api/jobs/%d/holds/%d", f.job.ID, f.translationID)
	want(t, "the member's hold", f.as(t, f.vLing, f.vendor, "linguist", "PUT", hold, map[string]any{"tab_id": "t1"}), http.StatusOK)
	r := f.as(t, f.owner, f.client, "owner", "PUT", hold, map[string]any{"tab_id": "t2"})
	want(t, "the owner's hold", r, http.StatusConflict)
	if strings.Contains(r.body, "secret-person@vendor.test") || !strings.Contains(r.body, "Vendor One") {
		t.Errorf("the refusal names the vendor member, not the vendor: %s", r.body)
	}
}

// The other way round: a client person without a name who holds a segment is
// "Someone" to the vendor member, never their email.
func TestIntegrationVendorHoldRefusalHidesClientEmail(t *testing.T) {
	f := newActingFixture(t)
	if _, err := f.pool.Exec(context.Background(), `UPDATE users SET name = '' WHERE id = $1`, f.owner.ID); err != nil {
		t.Fatal(err)
	}
	hold := fmt.Sprintf("/api/jobs/%d/holds/%d", f.job.ID, f.translationID)
	want(t, "the owner's hold", f.as(t, f.owner, f.client, "owner", "PUT", hold, map[string]any{"tab_id": "t1"}), http.StatusOK)
	r := f.as(t, f.vLing, f.vendor, "linguist", "PUT", hold, map[string]any{"tab_id": "t2"})
	want(t, "the member's hold", r, http.StatusConflict)
	if strings.Contains(r.body, "owner@client.test") || !strings.Contains(r.body, "Someone") {
		t.Errorf("the refusal names the client's owner by email: %s", r.body)
	}
}

// The multi-file editor opens only when the member holds every job it names.
func TestIntegrationVendorWorkMultiFileNeedsEveryJob(t *testing.T) {
	f := newActingFixture(t)
	other := testutil.SeedFile(t, f.q, f.project.ID, "other.docx", "docx")
	unheld := testutil.SeedJob(t, f.q, other.ID, "de")
	testutil.AssignStep(t, f.q, unheld.ID, f.translationStep, testutil.WorkflowStepSpec{Assignee: &f.inLinguist.ID, Status: "in_progress"})
	base := fmt.Sprintf("/api/projects/%d/editor/index?jobs=", f.project.ID)
	want(t, "the held job alone", f.as(t, f.vLing, f.vendor, "linguist", "GET", fmt.Sprintf("%s%d", base, f.job.ID), nil), http.StatusOK)
	wantRefused(t, "a held and an unheld job", f.as(t, f.vLing, f.vendor, "linguist", "GET", fmt.Sprintf("%s%d,%d", base, f.job.ID, unheld.ID), nil), "vendor_task_required")
}

// The vendor's delivery is the vendor's in History: no actor, the vendor's
// name.
func TestIntegrationVendorWorkHistoryActor(t *testing.T) {
	f := newActingFixture(t)
	f.handInAndDeliver(t)
	r := f.as(t, f.owner, f.client, "owner", "GET", fmt.Sprintf("/api/projects/%d/events?type=workflow.step_advanced", f.project.ID), nil)
	want(t, "History", r, http.StatusOK)
	var events struct {
		Data []struct {
			Actor *struct {
				ID   *int64 `json:"id"`
				Name string `json:"name"`
			} `json:"actor"`
			Details map[string]any `json:"details"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(r.body), &events); err != nil || len(events.Data) != 1 {
		t.Fatalf("step_advanced events: %v %s", err, r.body)
	}
	e := events.Data[0]
	if e.Actor != nil && e.Actor.ID != nil {
		t.Errorf("the advance names a person: %+v", e.Actor)
	}
	if e.Details["actor_name"] != "Vendor One" {
		t.Errorf("the advance's actor = %v, want Vendor One", e.Details["actor_name"])
	}
}

// An XLIFF the member re-imports is the vendor's in History.
func TestIntegrationVendorReimportHistoryActor(t *testing.T) {
	f := newActingFixture(t)
	f.reimport(t, "Hallo")

	r := f.as(t, f.owner, f.client, "owner", "GET", fmt.Sprintf("/api/projects/%d/events?type=file.reimported", f.project.ID), nil)
	want(t, "History", r, http.StatusOK)
	var events struct {
		Data []struct {
			Actor *struct {
				ID *int64 `json:"id"`
			} `json:"actor"`
			Details map[string]any `json:"details"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(r.body), &events); err != nil || len(events.Data) != 1 {
		t.Fatalf("file.reimported events: %v %s", err, r.body)
	}
	e := events.Data[0]
	if (e.Actor != nil && e.Actor.ID != nil) || e.Details["actor_name"] != "Vendor One" || strings.Contains(r.body, "secret-person") {
		t.Errorf("the re-import's actor: %s, want Vendor One and no person", r.body)
	}
}

// The member's confirm writes the client's memory as the vendor: the entry
// is labelled with the vendor's name and names no person.
func TestIntegrationVendorWorkTMEntryNamesTheVendor(t *testing.T) {
	f := newActingFixture(t)
	ctx := context.Background()
	tm := testutil.SeedTM(t, f.q, f.client.ID, "Client TM")
	testutil.SeedTMAssignment(t, f.q, f.project.SettingsProfileID, tm.ID, "read_write", 1)
	want(t, "the confirm", f.as(t, f.vLing, f.vendor, "linguist", "PUT",
		fmt.Sprintf("/api/files/%d/translations/%d", f.fileID, f.translationID), map[string]any{"human_text": "Hallo"}), http.StatusOK)

	var createdBy, updatedBy string
	if err := f.pool.QueryRow(ctx, `SELECT created_by, updated_by FROM translation_memory WHERE tm_id = $1 AND target_text = 'Hallo'`, tm.ID).
		Scan(&createdBy, &updatedBy); err != nil {
		t.Fatalf("the memory entry: %v", err)
	}
	if updatedBy != "Vendor One" || strings.Contains(createdBy+updatedBy, "secret-person") {
		t.Fatalf("the entry is by %q / %q, want Vendor One", createdBy, updatedBy)
	}
}

// A member who leaves the vendor lets go of the client's segments they held.
func TestIntegrationVendorMemberRemovalReleasesHolds(t *testing.T) {
	f := newActingFixture(t)
	want(t, "the hold", f.as(t, f.vLing, f.vendor, "linguist", "PUT",
		fmt.Sprintf("/api/jobs/%d/holds/%d", f.job.ID, f.translationID), map[string]any{"tab_id": "t1"}), http.StatusOK)
	held := func() int64 {
		return testutil.CountRows(t, f.pool, `SELECT count(*) FROM translation_holds WHERE user_id = $1 AND tenant_id = $2`, f.vLing.ID, f.client.ID)
	}
	if held() != 1 {
		t.Fatal("the hold was not taken in the client's org")
	}
	want(t, "the removal", f.as(t, f.vAdmin, f.vendor, "admin", "DELETE", fmt.Sprintf("/api/members/%d", f.vLing.ID), nil), http.StatusNoContent)
	if n := held(); n != 0 {
		t.Fatalf("%d holds left after the member left", n)
	}
}

// A person in both the client and the vendor, working the vendor's task, writes
// the vendor's history also where a row has no step (a re-import's text and
// status, a propagation, a clear), so the client's reports count it under the
// vendor, not under them.
func TestIntegrationVendorWorkMarksStepLessHistory(t *testing.T) {
	f := newActingFixture(t)
	ctx := context.Background()
	testutil.SeedMembership(t, f.q, f.vLing.ID, f.client.ID, "linguist")

	f.reimport(t, "Hallo")
	// The same text, now confirmed, through the route older clients call: the
	// import writes an approved status row.
	f.reimportXLIFFAt(t, "reimport-xliff", "", func(xliff string) string {
		return withTarget(t, xliff, `<target state="translated">Hallo</target>`)
	})
	twin := testutil.SeedSegment(t, f.q, f.fileID, "Hello", 1)
	testutil.SeedTranslation(t, f.q, twin.ID, "de", db.TranslationStatusNeedsReview)
	want(t, "the propagation", f.as(t, f.vLing, f.vendor, "linguist", "POST", fmt.Sprintf("/api/files/%d/propagate", f.fileID),
		map[string]any{"source_text": "Hello", "target_language": "de", "human_text": "Hallo", "exclude_id": f.translationID}), http.StatusOK)
	want(t, "the clear", f.as(t, f.vLing, f.vendor, "linguist", "POST", fmt.Sprintf("/api/jobs/%d/translations/clear", f.job.ID),
		map[string]any{"translation_ids": []int64{f.translationID}}), http.StatusOK)

	for _, kind := range []string{"file_import", "approved", "propagation", "cleared"} {
		var rows, marked int64
		if err := f.pool.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE vendor_tenant_id = $1)
			FROM translation_history WHERE kind = $2 AND created_by = $3`, f.vendor.ID, kind, f.vLing.ID).Scan(&rows, &marked); err != nil {
			t.Fatal(err)
		}
		if rows == 0 || marked != rows {
			t.Errorf("%s: %d of %d rows carry the vendor, want all", kind, marked, rows)
		}
	}
}

// reimport has the vendor's member export the job's XLIFF, fill its one
// target with text and re-import it.
func (f actingFixture) reimport(t *testing.T, text string) {
	t.Helper()
	f.reimportTarget(t, "<target>"+text+"</target>")
}

// reimportTarget is reimport with the whole <target> element given.
func (f actingFixture) reimportTarget(t *testing.T, targetXML string) {
	t.Helper()
	f.reimportXLIFF(t, "", func(xliff string) string { return withTarget(t, xliff, targetXML) })
}

// withTarget replaces the one <target> element of an exported XLIFF.
func withTarget(t *testing.T, xliff, targetXML string) string {
	t.Helper()
	target := regexp.MustCompile(`<target[^>]*/>|<target[^>]*>[^<]*</target>`)
	if n := len(target.FindAllString(xliff, -1)); n != 1 {
		t.Fatalf("the export has %d targets, want 1: %s", n, xliff)
	}
	return target.ReplaceAllString(xliff, targetXML)
}

// reimportXLIFF has the vendor's member export the job's XLIFF, change it
// with edit and re-import it through Update from file's route; query adds
// parameters to the import's URL ("&force=true").
func (f actingFixture) reimportXLIFF(t *testing.T, query string, edit func(xliff string) string) {
	t.Helper()
	f.reimportXLIFFAt(t, "reimport", query, edit)
}

// reimportXLIFFAt is reimportXLIFF through the route named by path
// ("reimport", or "reimport-xliff" that older clients call).
func (f actingFixture) reimportXLIFFAt(t *testing.T, path, query string, edit func(xliff string) string) {
	t.Helper()
	export := f.as(t, f.vLing, f.vendor, "linguist", "GET", fmt.Sprintf("/api/jobs/%d/export?format=xliff", f.job.ID), nil)
	want(t, "the XLIFF", export, http.StatusOK)
	xliff := edit(export.body)

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, err := mw.CreateFormFile("file", "handbook.xlf")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(part, xliff); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", fmt.Sprintf("/api/files/%d/%s?lang=de%s", f.fileID, path, query), &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", testutil.AuthHeaderWithRole(f.vLing.ID, f.vendor.ID, "linguist"))
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("re-import: %d %s", rec.Code, rec.Body.String())
	}
}

// aiRecorder records who each AI step is started for.
type aiRecorder struct{ triggeredBy []*int64 }

func (r *aiRecorder) EnqueuePipeline(int64, string, string, int64, int64, pipeline.TranslatePhases, *int64) error {
	return nil
}
func (r *aiRecorder) EnqueueAnalysis(int64, int64) error { return nil }
func (r *aiRecorder) EnqueueAIStep(_, _ int64, triggeredBy *int64) error {
	r.triggeredBy = append(r.triggeredBy, triggeredBy)
	return nil
}

// An AI step the member's advance starts runs for nobody, so its history,
// pipeline events and notices never name the member; the client's own
// advance still runs for the client's person.
func TestIntegrationVendorAdvanceStartsTheAIStepForNobody(t *testing.T) {
	for _, tc := range []struct {
		name   string
		vendor bool
	}{{"the vendor's member", true}, {"the client's owner", false}} {
		t.Run(tc.name, func(t *testing.T) {
			f := newActingFixture(t)
			rec := &aiRecorder{}
			f.router = apptest.NewTestRouterWithEnqueuer(f.pool, rec)
			router := testutil.SeedAIRouter(t, f.q, f.client.ID, "Review AI", nil)
			if _, err := f.pool.Exec(context.Background(), `UPDATE workflow_steps SET step_type = 'hybrid', ai_router_id = $1 WHERE id = $2`, router.ID, f.reviewStep); err != nil {
				t.Fatal(err)
			}
			advance := fmt.Sprintf("/api/jobs/%d/workflow/advance", f.job.ID)
			if tc.vendor {
				f.handInAndDeliver(t)
			} else {
				want(t, "advance", f.as(t, f.owner, f.client, "owner", "POST", advance, map[string]any{}), http.StatusOK)
			}
			if len(rec.triggeredBy) != 1 {
				t.Fatalf("AI steps started: %d, want 1", len(rec.triggeredBy))
			}
			got := rec.triggeredBy[0]
			if tc.vendor && got != nil {
				t.Errorf("the AI step runs for user %d, the vendor's member", *got)
			}
			if !tc.vendor && (got == nil || *got != f.owner.ID) {
				t.Errorf("the AI step runs for %v, want the owner %d", got, f.owner.ID)
			}
		})
	}
}
