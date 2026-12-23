package cms_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"openloc/internal/filterprofile"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

func jsonItem(path, version, text string) fakeItem {
	name := path[strings.LastIndex(path, "/")+1:]
	return fakeItem{path: path, version: version, filename: name, content: []byte(`{"title": "` + text + `"}`)}
}

func (f *fixture) projectCount(t *testing.T) int64 {
	t.Helper()
	return testutil.CountRows(t, f.pool, `SELECT count(*) FROM projects WHERE tenant_id = $1`, f.tenantID)
}

// A sync takes in every new and changed item once: the first one creates a
// project with the supported files and lists the rest as skipped, a sync
// with nothing changed creates nothing, and a changed item alone makes the
// next project.
func TestIntegrationCMSSyncCreatesProjectsForChanges(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	f := newFixture(t, pool, q, "sync")
	c := f.create(t, "Site")
	f.cms.set("a", jsonItem("en/app.json", "v1", "App"))
	f.cms.set("b", jsonItem("en/home.json", "v1", "Home"))
	f.cms.set("c", fakeItem{path: "en/app.yaml", version: "v1", filename: "app.yaml", content: []byte("title: App\n")})
	before := f.projectCount(t)

	run := f.syncNow(t, c.ID)
	if run.Status != "succeeded" || run.ItemsSeen != 3 || run.ItemsChanged != 3 || run.ProjectID == nil {
		t.Fatalf("first sync = %+v, want succeeded with 3 seen, 3 changed and a project", run)
	}
	if len(run.Skipped) != 1 || run.Skipped[0].Path != "en/app.yaml" {
		t.Errorf("skipped = %+v, want only en/app.yaml", run.Skipped)
	}
	first := *run.ProjectID
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM files WHERE project_id = $1`, first); n != 2 {
		t.Errorf("the project has %d files, want 2", n)
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM jobs j JOIN files fl ON fl.id = j.file_id WHERE fl.project_id = $1`, first); n != 4 {
		t.Errorf("the project has %d jobs, want 4 (2 files × fr, de)", n)
	}

	run = f.syncNow(t, c.ID)
	if run.Status != "no_changes" || run.ProjectID != nil {
		t.Errorf("a sync with nothing changed = %+v, want no_changes and no project", run)
	}
	if got := f.projectCount(t); got != before+1 {
		t.Errorf("projects = %d, want %d: the unchanged sync created one", got, before+1)
	}

	f.cms.set("b", jsonItem("en/home.json", "v2", "Home page"))
	run = f.syncNow(t, c.ID)
	if run.Status != "succeeded" || run.ItemsChanged != 1 || run.ProjectID == nil || *run.ProjectID == first {
		t.Fatalf("a sync after one change = %+v, want a new project with 1 changed item", run)
	}
	var name string
	if err := pool.QueryRow(context.Background(), `SELECT name FROM files WHERE project_id = $1`, *run.ProjectID).Scan(&name); err != nil {
		t.Fatal(err)
	}
	if name != "home.json" {
		t.Errorf("the second project's file = %q, want home.json", name)
	}

	rec := f.do(t, http.MethodGet, fmt.Sprintf("/api/integrations/connections/%d/items", c.ID), nil, f.pm, "project_manager")
	testutil.AssertStatus(t, rec, http.StatusOK)
	if items := testutil.DecodeData[[]struct{ Path string }](t, rec); len(items) != 3 {
		t.Errorf("items = %+v, want all 3, the skipped one included", items)
	}
}

// A scheduled sync runs when the connection is due and moves its next sync
// one interval ahead; a connection whose connector was removed is never due.
func TestIntegrationCMSScheduledSync(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	f := newFixture(t, pool, q, "schedule")
	f.cms.set("a", jsonItem("en/app.json", "v1", "App"))
	in := f.input("Site")
	in["sync_interval_minutes"] = 15
	rec := f.do(t, http.MethodPost, "/api/integrations/connections", in, f.owner, "owner")
	testutil.AssertStatus(t, rec, http.StatusCreated)
	c := testutil.DecodeData[connResp](t, rec)

	if err := f.svc.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	if runs := f.runs(t, c.ID); len(runs) != 0 {
		t.Fatalf("a connection not yet due synced: %+v", runs)
	}

	makeDue := func() {
		t.Helper()
		if _, err := pool.Exec(ctx, `UPDATE cms_connections SET next_sync_at = now() - interval '1 minute' WHERE id = $1`, c.ID); err != nil {
			t.Fatal(err)
		}
	}
	makeDue()
	if err := f.svc.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	runs := f.runs(t, c.ID)
	if len(runs) != 1 || runs[0].Status != "succeeded" {
		t.Fatalf("runs after the due sweep = %+v, want one succeeded sync", runs)
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM cms_connections WHERE id = $1 AND next_sync_at > now() + interval '14 minutes'`, c.ID); n != 1 {
		t.Error("the next sync was not moved one interval ahead")
	}

	testutil.AssertStatus(t, f.do(t, http.MethodDelete, "/api/ai/extensions/"+apptest.MockConnectorID, nil, f.owner, "owner"), http.StatusNoContent)
	makeDue()
	if err := f.svc.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	if runs := f.runs(t, c.ID); len(runs) != 1 {
		t.Errorf("a connection whose connector was removed synced: %d runs, want 1", len(runs))
	}
	rec = f.do(t, http.MethodGet, fmt.Sprintf("/api/integrations/connections/%d", c.ID), nil, f.owner, "owner")
	if got := testutil.DecodeData[connResp](t, rec); got.Available {
		t.Error("a connection whose connector was removed reads as available")
	}
	if run := f.syncNow(t, c.ID); run.Status != "failed" || !strings.Contains(run.Error, "integration is not added") {
		t.Errorf("Sync now without the connector = %+v, want failed: the integration is not added", run)
	}
}

// Syncs run as the admin who saved the connection last. Once they are no
// longer an owner or admin the sync fails with a reason and creates nothing;
// another admin saving it again makes it work.
func TestIntegrationCMSSyncNeedsAnAdminToActAs(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	f := newFixture(t, pool, q, "actas")
	f.cms.set("a", jsonItem("en/app.json", "v1", "App"))
	c := f.create(t, "Site")
	before := f.projectCount(t)

	if _, err := pool.Exec(ctx, `UPDATE memberships SET role = 'project_manager' WHERE user_id = $1 AND tenant_id = $2`, f.owner.ID, f.tenantID); err != nil {
		t.Fatal(err)
	}
	run := f.syncNow(t, c.ID)
	if run.Status != "failed" || !strings.Contains(run.Error, "no longer an owner or admin") {
		t.Fatalf("a sync as a demoted admin = %+v, want failed with the reason", run)
	}
	if got := f.projectCount(t); got != before {
		t.Errorf("the failed sync created %d projects", got-before)
	}

	admin := testutil.SeedUserWithRole(t, q, f.tenantID, "admin@actas.test", "pass", "admin")
	edit := f.input("Site")
	edit["token"] = ""
	testutil.AssertStatus(t, f.do(t, http.MethodPatch, fmt.Sprintf("/api/integrations/connections/%d", c.ID), edit, admin, "admin"), http.StatusOK)
	if run := f.syncNow(t, c.ID); run.Status != "succeeded" {
		t.Errorf("a sync after another admin saved = %+v, want succeeded", run)
	}
}

// A new version with the same content (a design moved, a timestamp bumped)
// creates no project and counts as unchanged; the next real change does,
// and Sync all files again takes the item in even when its content is the
// same. Once the item's project is deleted, the same content comes back in.
func TestIntegrationCMSSyncSkipsUnchangedContent(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	f := newFixture(t, pool, q, "same-content")
	c := f.create(t, "Designs")
	f.cms.set("a", jsonItem("en/app.json", "v1", "App"))
	run := f.syncNow(t, c.ID)
	if run.ProjectID == nil {
		t.Fatalf("first sync = %+v, want a project", run)
	}
	first := *run.ProjectID

	f.cms.set("a", jsonItem("en/app.json", "v2", "App"))
	run = f.syncNow(t, c.ID)
	if run.Status != "no_changes" || run.ProjectID != nil || run.ItemsChanged != 0 {
		t.Fatalf("a new version with the same content = %+v, want no_changes, no project, 0 changed", run)
	}
	run = f.syncNow(t, c.ID)
	if run.Status != "no_changes" || run.ItemsChanged != 0 {
		t.Fatalf("the sync after it = %+v, want no_changes: the new version is recorded", run)
	}
	// Each design move is a new version: a second one with the same content
	// is skipped too, because the item keeps its link to its last file.
	f.cms.set("a", jsonItem("en/app.json", "v2b", "App"))
	run = f.syncNow(t, c.ID)
	if run.Status != "no_changes" || run.ProjectID != nil || run.ItemsChanged != 0 {
		t.Fatalf("a second new version with the same content = %+v, want no_changes, no project, 0 changed", run)
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM cms_items ci JOIN files fl ON fl.id = ci.file_id
		WHERE ci.tenant_id = $1 AND fl.project_id = $2`, f.tenantID, first); n != 1 {
		t.Errorf("items linked to the first project's file = %d, want 1", n)
	}

	f.cms.set("a", jsonItem("en/app.json", "v3", "App home"))
	run = f.syncNow(t, c.ID)
	if run.ProjectID == nil || run.ItemsChanged != 1 {
		t.Fatalf("a real change = %+v, want a project with 1 changed item", run)
	}

	run = f.syncAll(t, c.ID)
	if run.ProjectID == nil || run.ItemsChanged != 1 {
		t.Fatalf("Sync all files again with the same content = %+v, want a project", run)
	}

	if _, err := pool.Exec(context.Background(), `UPDATE projects SET deleted_at = now() WHERE tenant_id = $1 AND id <> $2`, f.tenantID, first); err != nil {
		t.Fatal(err)
	}
	f.cms.set("a", jsonItem("en/app.json", "v4", "App home"))
	run = f.syncNow(t, c.ID)
	if run.ProjectID == nil {
		t.Fatalf("same content after its project was deleted = %+v, want a project", run)
	}
}

// A rate limit partway through the reads keeps what was read: the project
// gets those files, the items not read are listed as skipped, do not count
// as changed, and are read first by the next sync, before an item it took in.
func TestIntegrationCMSSyncKeepsReadItemsOnRateLimit(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	f := newFixture(t, pool, q, "rate-limit")
	c := f.create(t, "Designs")
	f.cms.set("a", jsonItem("en/a.json", "v1", "A"))
	f.cms.set("b", jsonItem("en/b.json", "v1", "B"))
	f.cms.set("c", jsonItem("en/c.json", "v1", "C"))
	f.cms.setFetchLimit(1)

	run := f.syncNow(t, c.ID)
	if run.Status != "succeeded" || run.ProjectID == nil || run.ItemsChanged != 1 {
		t.Fatalf("a sync stopped by the rate limit = %+v, want succeeded with a project and 1 changed", run)
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM files WHERE project_id = $1`, *run.ProjectID); n != 1 {
		t.Errorf("the project has %d files, want the 1 read before the limit", n)
	}
	if len(run.Skipped) != 2 || !strings.Contains(run.Skipped[0].Reason, "next sync") {
		t.Errorf("skipped = %+v, want the 2 items not read, waiting for the next sync", run.Skipped)
	}

	// en/a.json changes again, but en/b.json and en/c.json were never read:
	// with room for two reads, the next sync takes those two.
	f.cms.set("a", jsonItem("en/a.json", "v2", "A again"))
	f.cms.setFetchLimit(2)
	run = f.syncNow(t, c.ID)
	if run.ProjectID == nil || run.ItemsChanged != 2 {
		t.Fatalf("the next sync = %+v, want a project with the 2 items left", run)
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM files WHERE project_id = $1 AND name IN ('b.json', 'c.json')`, *run.ProjectID); n != 2 {
		t.Errorf("the next project has %d of b.json and c.json, want both: the unread items go first", n)
	}
}

// A rate limit after a read that took nothing in (the same content again)
// still keeps that read: the run has no changes instead of failing.
func TestIntegrationCMSSyncRateLimitAfterSameContent(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	f := newFixture(t, pool, q, "rate-limit-same")
	c := f.create(t, "Designs")
	f.cms.set("a", jsonItem("en/a.json", "v1", "A"))
	f.cms.set("b", jsonItem("en/b.json", "v1", "B"))
	if run := f.syncNow(t, c.ID); run.ProjectID == nil {
		t.Fatalf("first sync = %+v, want a project", run)
	}
	f.cms.set("a", jsonItem("en/a.json", "v2", "A"))
	f.cms.set("b", jsonItem("en/b.json", "v2", "B changed"))
	f.cms.setFetchLimit(1)

	run := f.syncNow(t, c.ID)
	if run.Status != "no_changes" || run.ProjectID != nil || run.ItemsChanged != 0 || len(run.Skipped) != 1 {
		t.Fatalf("a rate limit after a same-content read = %+v, want no_changes, 0 changed, the unread item skipped", run)
	}
}

// A rate limit on the first read fails the sync: nothing was read, so
// nothing is recorded and the next sync reads every item.
func TestIntegrationCMSSyncFailsOnRateLimitBeforeAnyRead(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	f := newFixture(t, pool, q, "rate-limit-first")
	c := f.create(t, "Designs")
	f.cms.set("a", jsonItem("en/a.json", "v1", "A"))
	f.cms.setFetchLimit(0)

	run := f.syncNow(t, c.ID)
	if run.Status != "failed" || run.ProjectID != nil || run.Error == "" {
		t.Fatalf("a sync refused at its first read = %+v, want failed with an error and no project", run)
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM cms_items WHERE tenant_id = $1`, f.tenantID); n != 0 {
		t.Errorf("items recorded = %d, want 0", n)
	}
}

// A listing over the limit fails the sync with a hint that fits every
// connector: not all of them have source paths to narrow.
func TestIntegrationCMSSyncRefusesTooManyItems(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	f := newFixture(t, pool, q, "too-many")
	c := f.create(t, "Articles")
	for i := range 20001 {
		f.cms.set(fmt.Sprint(i), jsonItem("a.json", "v1", "A"))
	}

	run := f.syncNow(t, c.ID)
	want := "More than 20000 items match. Change the settings to take in fewer."
	if run.Status != "failed" || run.ProjectID != nil || run.Error != want {
		t.Fatalf("status %q, project %v, error %q; want failed, no project, %q", run.Status, run.ProjectID, run.Error, want)
	}
}

// An item with no text to translate is listed as skipped and makes no
// project of its own; beside items with text it stays out of their project.
// It is recorded, so the next sync reads it again only when it changes.
func TestIntegrationCMSSyncSkipsItemsWithoutText(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	f := newFixture(t, pool, q, "no-text")
	c := f.create(t, "Designs")
	empty := fakeItem{path: "en/empty.json", version: "v1", filename: "empty.json", content: []byte(`{}`)}
	f.cms.set("a", empty)
	live := func() int64 {
		return testutil.CountRows(t, pool, `SELECT count(*) FROM projects WHERE tenant_id = $1 AND deleted_at IS NULL`, f.tenantID)
	}
	before := live()

	run := f.syncNow(t, c.ID)
	if run.ProjectID != nil {
		t.Fatalf("a sync of an item without text = %+v, want no project", run)
	}
	if len(run.Skipped) != 1 || run.Skipped[0].Path != "en/empty.json" || run.Skipped[0].Reason != "This file has no text to translate." {
		t.Errorf("skipped = %+v, want en/empty.json with its reason", run.Skipped)
	}
	if got := live(); got != before {
		t.Errorf("projects = %d, want %d: an empty project was left behind", got, before)
	}
	run = f.syncNow(t, c.ID)
	if run.Status != "no_changes" || run.ItemsChanged != 0 {
		t.Errorf("the sync after it = %+v, want no_changes: the item is recorded", run)
	}

	f.cms.set("a", fakeItem{path: "en/empty.json", version: "v2", filename: "empty.json", content: []byte(`{}`)})
	f.cms.set("b", jsonItem("en/app.json", "v1", "App"))
	run = f.syncNow(t, c.ID)
	if run.ProjectID == nil {
		t.Fatalf("a sync with one item with text = %+v, want a project", run)
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM files WHERE project_id = $1`, *run.ProjectID); n != 1 {
		t.Errorf("the project has %d files, want 1: the item without text stays out", n)
	}
	if len(run.Skipped) != 1 || run.Skipped[0].Path != "en/empty.json" {
		t.Errorf("skipped = %+v, want en/empty.json", run.Skipped)
	}
}

// A sync reads an item by its organization's extra file endings: an .arb
// with no configuration that names its ending is skipped as unsupported, and
// once a JSON configuration names it, the item is taken in as JSON at its
// next change. Another organization's configuration never counts.
func TestIntegrationCMSSyncReadsExtraFileEndings(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	f := newFixture(t, pool, q, "endings")
	c := f.create(t, "App")
	other := testutil.SeedTenant(t, q, "endings-other")
	svc := filterprofile.NewService(q, pool)
	arb := &[]string{".arb"}
	if _, err := svc.Create(ctx, other.ID, 0, filterprofile.Input{Name: "Their ARB", Format: "json_i18n", Options: &filterprofile.Options{}, Extensions: arb}); err != nil {
		t.Fatal(err)
	}
	item := func(version string) fakeItem {
		return fakeItem{path: "l10n/app_en.arb", version: version, filename: "app_en.arb", content: []byte(`{"title": "Welcome"}`)}
	}

	f.cms.set("a", item("v1"))
	run := f.syncNow(t, c.ID)
	if run.ProjectID != nil || len(run.Skipped) != 1 || run.Skipped[0].Reason != "This file format is not supported" {
		t.Fatalf("a sync without the ending = %+v, want the item skipped as unsupported", run)
	}

	if _, err := svc.Create(ctx, f.tenantID, 0, filterprofile.Input{Name: "ARB", Format: "json_i18n", Options: &filterprofile.Options{}, Extensions: arb}); err != nil {
		t.Fatal(err)
	}
	f.cms.set("a", item("v2"))
	run = f.syncNow(t, c.ID)
	if run.Status != "succeeded" || run.ProjectID == nil || len(run.Skipped) != 0 {
		t.Fatalf("a sync with the ending = %+v, want a project and nothing skipped", run)
	}
	var format string
	if err := pool.QueryRow(ctx, `SELECT format::text FROM files WHERE project_id = $1`, *run.ProjectID).Scan(&format); err != nil {
		t.Fatal(err)
	}
	if format != "json_i18n" {
		t.Errorf("the .arb item is %s, want json_i18n", format)
	}
}
