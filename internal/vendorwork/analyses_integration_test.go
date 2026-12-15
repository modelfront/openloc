package vendorwork_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"openloc/internal/analysis"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/pipeline"
	"openloc/internal/testutil"
)

// The vendor's Analyses tab: the finished analyses of the client and of the
// other vendors that cover its jobs, cut to them, and its own. The client
// sees, opens and deletes a vendor's analysis like its own; a vendor deletes
// only its own. Running one stays out of the project's History.
func TestIntegrationVendorAnalyses(t *testing.T) {
	f := newVendorFixture(t)
	ctx := context.Background()
	if _, err := f.pool.Exec(ctx, `UPDATE projects SET target_languages = '{de,fr}' WHERE id = $1`, f.project.ID); err != nil {
		t.Fatal(err)
	}
	seg := testutil.SeedSegment(t, f.q, f.job.FileID, "Hello world", 0)
	testutil.SeedTranslation(t, f.q, seg.ID, "de", db.TranslationStatusNeedsReview)
	// Two new words, which the client's default weights count in full.
	if _, err := f.pool.Exec(ctx, `UPDATE segments SET word_count = 2 WHERE id = $1`, seg.ID); err != nil {
		t.Fatal(err)
	}
	frFile := testutil.SeedFile(t, f.q, f.project.ID, "french.txt", db.FileFormatTxt)
	frJob := testutil.SeedJob(t, f.q, frFile.ID, "fr")
	frSeg := testutil.SeedSegment(t, f.q, frFile.ID, "Bonjour", 0)
	testutil.SeedTranslation(t, f.q, frSeg.ID, "fr", db.TranslationStatusNeedsReview)
	want(t, "assign", f.as(t, f.owner, f.client, "owner", "POST",
		fmt.Sprintf("/api/jobs/%d/workflow/steps/%d/assign", f.job.ID, f.review), map[string]any{"vendor_org_id": f.vendor.ID}), http.StatusOK)
	run := func(id int64) {
		t.Helper()
		if err := analysis.NewService(f.q, pipeline.NewPgxTxRunner(f.pool)).Run(ctx, id, f.client.ID); err != nil {
			t.Fatal(err)
		}
	}
	type row struct {
		ID     int64   `json:"id"`
		Own    bool    `json:"own"`
		JobIDs []int64 `json:"job_ids"`
	}
	decode := func(r *testRec, into any) {
		t.Helper()
		if err := json.Unmarshal([]byte(r.body), into); err != nil {
			t.Fatalf("%v: %s", err, r.body)
		}
	}

	// The client's analysis of both jobs.
	created := f.as(t, f.owner, f.client, "owner", "POST", fmt.Sprintf("/api/projects/%d/analyses", f.project.ID),
		map[string]any{"name": "Client run", "job_ids": []int64{f.job.ID, frJob.ID}})
	want(t, "the client's analysis", created, http.StatusCreated)
	var clientRun struct {
		Data struct{ ID int64 } `json:"data"`
	}
	decode(created, &clientRun)
	run(clientRun.Data.ID)

	// The vendor's own, over its jobs; a job of the client's is refused.
	vendorBase := fmt.Sprintf("/api/vendor-work/projects/%d/analyses", f.project.ID)
	want(t, "a client job", f.as(t, f.vAdmin, f.vendor, "admin", "POST", vendorBase, map[string]any{"job_ids": []int64{frJob.ID}}), http.StatusBadRequest)
	own := f.as(t, f.vPM, f.vendor, "project_manager", "POST", vendorBase, map[string]any{"name": "Vendor run"})
	want(t, "the vendor's analysis", own, http.StatusCreated)
	var vendorRun struct {
		Data struct{ ID int64 } `json:"data"`
	}
	decode(own, &vendorRun)
	run(vendorRun.Data.ID)

	list := f.as(t, f.vAdmin, f.vendor, "admin", "GET", vendorBase, nil)
	want(t, "the vendor's list", list, http.StatusOK)
	var rows struct{ Data []row }
	decode(list, &rows)
	if len(rows.Data) != 2 {
		t.Fatalf("the vendor's list: %s", list.body)
	}
	for _, r := range rows.Data {
		if len(r.JobIDs) != 1 || r.JobIDs[0] != f.job.ID || r.Own != (r.ID == vendorRun.Data.ID) {
			t.Errorf("the vendor's list row %+v: want the de job only, own only for its run", r)
		}
	}
	detail := f.as(t, f.vAdmin, f.vendor, "admin", "GET", fmt.Sprintf("/api/vendor-work/analyses/%d", clientRun.Data.ID), nil)
	want(t, "the client's analysis to the vendor", detail, http.StatusOK)
	if strings.Contains(detail.body, `"target_language":"fr"`) || !strings.Contains(detail.body, `"target_language":"de"`) {
		t.Errorf("the vendor's breakdown of the client's analysis: want de rows only: %s", detail.body)
	}
	// The client's weights stay the client's: its own view has weighted
	// words, the vendor's has none.
	weightedOf := func(body string) (weighted int, weights bool) {
		t.Helper()
		var d struct {
			Data struct {
				Analysis struct {
					Bands json.RawMessage `json:"analysis_bands"`
				} `json:"analysis"`
				Breakdowns []map[string]json.RawMessage `json:"breakdowns"`
			} `json:"data"`
		}
		if err := json.Unmarshal([]byte(body), &d); err != nil {
			t.Fatalf("%v: %s", err, body)
		}
		for _, r := range d.Data.Breakdowns {
			for k, v := range r {
				var n int
				if strings.Contains(k, "weighted_words") && json.Unmarshal(v, &n) == nil {
					weighted += n
				}
			}
			var bands []struct {
				WeightPct     int `json:"weight_pct"`
				WeightedWords int `json:"weighted_words"`
			}
			if err := json.Unmarshal(r["fuzzy_bands"], &bands); err != nil {
				t.Fatal(err)
			}
			for _, b := range bands {
				weighted += b.WeightedWords
				weights = weights || b.WeightPct != 0
			}
		}
		weights = weights || (len(d.Data.Analysis.Bands) > 0 && string(d.Data.Analysis.Bands) != "null")
		return weighted, weights
	}
	clientDetail := f.as(t, f.owner, f.client, "owner", "GET", fmt.Sprintf("/api/analyses/%d", clientRun.Data.ID), nil)
	want(t, "the client's own analysis", clientDetail, http.StatusOK)
	if n, w := weightedOf(clientDetail.body); n == 0 || !w {
		t.Fatalf("the client's analysis: want weights and weighted words, got %d, %v: %s", n, w, clientDetail.body)
	}
	if n, w := weightedOf(detail.body); n != 0 || w {
		t.Errorf("the vendor's view of the client's analysis: want no weights or weighted words, got %d, %v", n, w)
	}
	export := f.as(t, f.vAdmin, f.vendor, "admin", "GET", fmt.Sprintf("/api/vendor-work/analyses/%d/export?format=csv", clientRun.Data.ID), nil)
	want(t, "the vendor's export", export, http.StatusOK)
	if strings.Contains(export.body, "french.txt") || !strings.Contains(export.body, "handbook.txt") {
		t.Errorf("the vendor's export: want its job only: %s", export.body)
	}

	// The client lists, opens and exports the vendor's analysis, named for
	// the vendor and never for the member who ran it.
	clientList := f.as(t, f.owner, f.client, "owner", "GET", fmt.Sprintf("/api/projects/%d/analyses", f.project.ID), nil)
	want(t, "the client's list", clientList, http.StatusOK)
	var clientRows struct {
		Data []struct {
			ID         int64   `json:"id"`
			VendorName *string `json:"vendor_name"`
			CreatedBy  *int64  `json:"created_by"`
		} `json:"data"`
	}
	decode(clientList, &clientRows)
	var listed bool
	for _, r := range clientRows.Data {
		if r.ID == vendorRun.Data.ID {
			listed = true
			if r.VendorName == nil || *r.VendorName != "Vendor One" || r.CreatedBy != nil {
				t.Errorf("the client's row of the vendor's analysis: want the vendor's name and no person: %s", clientList.body)
			}
		} else if r.VendorName != nil {
			t.Errorf("the client's own analysis names a vendor: %s", clientList.body)
		}
	}
	if !listed {
		t.Errorf("the client does not list the vendor's analysis: %s", clientList.body)
	}
	vendorPath := fmt.Sprintf("/api/analyses/%d", vendorRun.Data.ID)
	opened := f.as(t, f.owner, f.client, "owner", "GET", vendorPath, nil)
	want(t, "the client opens the vendor's", opened, http.StatusOK)
	if strings.Contains(opened.body, fmt.Sprintf(`"created_by":%d`, f.vPM.ID)) {
		t.Errorf("the client's detail names the vendor member: %s", opened.body)
	}
	want(t, "the client exports the vendor's", f.as(t, f.owner, f.client, "owner", "GET", vendorPath+"/export?format=csv", nil), http.StatusOK)
	events := f.as(t, f.owner, f.client, "owner", "GET", fmt.Sprintf("/api/projects/%d/events", f.project.ID), nil)
	want(t, "History", events, http.StatusOK)
	if strings.Contains(events.body, "Vendor run") {
		t.Errorf("History records the vendor's analysis: %s", events.body)
	}

	// The vendor deletes its own, never the client's; another vendor reaches neither.
	want(t, "the vendor deletes the client's", f.as(t, f.vAdmin, f.vendor, "admin", "DELETE", fmt.Sprintf("/api/vendor-work/analyses/%d", clientRun.Data.ID), nil), http.StatusNotFound)
	want(t, "another vendor's list", f.as(t, f.otherAdmin, f.otherVendor, "admin", "GET", vendorBase, nil), http.StatusNotFound)
	want(t, "another vendor's read", f.as(t, f.otherAdmin, f.otherVendor, "admin", "GET", fmt.Sprintf("/api/vendor-work/analyses/%d", vendorRun.Data.ID), nil), http.StatusNotFound)
	want(t, "a vendor linguist", f.as(t, f.vLing, f.vendor, "linguist", "GET", vendorBase, nil), http.StatusForbidden)

	// A second vendor of the same client, with its own task on the project,
	// sees the client's analysis cut to its job and never the first vendor's.
	sibling, siblingAdmin := f.siblingVendor(t, frJob.ID)
	siblingList := f.as(t, siblingAdmin, sibling, "admin", "GET", vendorBase, nil)
	want(t, "the sibling's list", siblingList, http.StatusOK)
	var siblingRows struct{ Data []row }
	decode(siblingList, &siblingRows)
	if len(siblingRows.Data) != 1 || siblingRows.Data[0].ID != clientRun.Data.ID || len(siblingRows.Data[0].JobIDs) != 1 || siblingRows.Data[0].JobIDs[0] != frJob.ID {
		t.Errorf("the sibling's list: want the client's analysis cut to the fr job only: %s", siblingList.body)
	}
	siblingPath := fmt.Sprintf("/api/vendor-work/analyses/%d", vendorRun.Data.ID)
	want(t, "the sibling reads the vendor's", f.as(t, siblingAdmin, sibling, "admin", "GET", siblingPath, nil), http.StatusNotFound)
	want(t, "the sibling exports the vendor's", f.as(t, siblingAdmin, sibling, "admin", "GET", siblingPath+"/export?format=csv", nil), http.StatusNotFound)
	want(t, "the sibling deletes the vendor's", f.as(t, siblingAdmin, sibling, "admin", "DELETE", siblingPath, nil), http.StatusNotFound)
	want(t, "the vendor's after the sibling's delete", f.as(t, f.vAdmin, f.vendor, "admin", "GET", siblingPath, nil), http.StatusOK)

	// A vendor that shares the German job sees the vendor's analysis, cut to
	// its jobs, and may not delete it.
	if _, err := f.pool.Exec(ctx, `UPDATE job_step_assignments SET vendor_tenant_id = $1, assigned_to = NULL WHERE id = $2`, sibling.ID, f.translation); err != nil {
		t.Fatal(err)
	}
	shared := f.as(t, siblingAdmin, sibling, "admin", "GET", vendorBase, nil)
	want(t, "the sharing sibling's list", shared, http.StatusOK)
	var sharedRows struct{ Data []row }
	decode(shared, &sharedRows)
	var sees bool
	for _, r := range sharedRows.Data {
		if r.ID == vendorRun.Data.ID {
			sees = true
			if r.Own || len(r.JobIDs) != 1 || r.JobIDs[0] != f.job.ID {
				t.Errorf("the sharing sibling's row of the vendor's analysis %+v: want not its own, the de job only", r)
			}
		}
	}
	if !sees || !strings.Contains(shared.body, `"vendor_name":"Vendor One"`) {
		t.Errorf("the sharing sibling's list: want the vendor's analysis, named for the vendor: %s", shared.body)
	}
	want(t, "the sharing sibling reads the vendor's", f.as(t, siblingAdmin, sibling, "admin", "GET", siblingPath, nil), http.StatusOK)
	want(t, "the sharing sibling deletes the vendor's", f.as(t, siblingAdmin, sibling, "admin", "DELETE", siblingPath, nil), http.StatusNotFound)

	// The client deletes a vendor's analysis like its own; the vendor deletes
	// only its own.
	second := f.as(t, f.vPM, f.vendor, "project_manager", "POST", vendorBase, map[string]any{"name": "Vendor run 2"})
	want(t, "a second vendor analysis", second, http.StatusCreated)
	var secondRun struct {
		Data struct{ ID int64 } `json:"data"`
	}
	decode(second, &secondRun)
	// Failed, with rows for the shared job: another vendor sees a vendor's
	// analysis only when it completed.
	run(secondRun.Data.ID)
	if _, err := f.pool.Exec(ctx, `UPDATE analyses SET status = 'failed', error_message = 'stopped' WHERE id = $1`, secondRun.Data.ID); err != nil {
		t.Fatal(err)
	}
	failed := f.as(t, siblingAdmin, sibling, "admin", "GET", vendorBase, nil)
	want(t, "the sharing sibling's list with a failed run", failed, http.StatusOK)
	if strings.Contains(failed.body, "Vendor run 2") {
		t.Errorf("the sharing sibling sees the vendor's failed analysis: %s", failed.body)
	}
	want(t, "the sharing sibling reads the failed run", f.as(t, siblingAdmin, sibling, "admin", "GET",
		fmt.Sprintf("/api/vendor-work/analyses/%d", secondRun.Data.ID), nil), http.StatusNotFound)
	want(t, "the client deletes the vendor's", f.as(t, f.owner, f.client, "owner", "DELETE", fmt.Sprintf("/api/analyses/%d", secondRun.Data.ID), nil), http.StatusNoContent)
	deleted := f.as(t, f.owner, f.client, "owner", "GET", fmt.Sprintf("/api/projects/%d/events", f.project.ID), nil)
	want(t, "History after the client's delete", deleted, http.StatusOK)
	if !strings.Contains(deleted.body, `"analysis.deleted"`) || !strings.Contains(deleted.body, "Vendor run 2") {
		t.Errorf("History does not record the client's delete of the vendor's analysis: %s", deleted.body)
	}
	want(t, "the vendor's after the client's delete", f.as(t, f.vAdmin, f.vendor, "admin", "GET",
		fmt.Sprintf("/api/vendor-work/analyses/%d", secondRun.Data.ID), nil), http.StatusNotFound)
	want(t, "the vendor deletes its own", f.as(t, f.vAdmin, f.vendor, "admin", "DELETE", fmt.Sprintf("/api/vendor-work/analyses/%d", vendorRun.Data.ID), nil), http.StatusNoContent)
}
