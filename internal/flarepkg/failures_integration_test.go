package flarepkg_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"openloc/internal/attachbatch"
	"openloc/internal/file"
	"openloc/internal/flarepkg"
	"openloc/internal/testutil"
)

// storagePath reads where a package's zip is stored.
func (e *env) storagePath(t *testing.T, packageID int64) string {
	t.Helper()
	var p string
	if err := e.pool.QueryRow(context.Background(), `SELECT storage_path FROM flare_packages WHERE id = $1`, packageID).Scan(&p); err != nil {
		t.Fatal(err)
	}
	return p
}

// A file the import cannot add is listed with its reason; the others are
// added, and the download keeps the failed one as uploaded.
func TestIntegrationFlarePackage_ImportListsTheFilesItCannotAdd(t *testing.T) {
	e := newEnv(t, "FlarePkgBroken")
	p := testutil.SeedProject(t, e.q, e.tenant.ID, "Printer help", "en", []string{"de"})
	const broken = `<CatapultVariableSet><Variable Name="Product">Printer`
	pkg := e.mustUpload(t, p.ID, "Printer.zip", zipOf(t,
		entry{"Printer/Printer.flprj", project},
		entry{"Printer/Content/Install.htm", fixture(t, "topic.htm")},
		entry{"Printer/Project/VariableSets/Broken.flvar", broken},
	))
	if pkg.FileCount != 2 {
		t.Fatalf("file count = %d, want 2", pkg.FileCount)
	}

	code, pkg, body := e.do(t, "POST", fmt.Sprintf("/api/projects/%d/flare-packages/%d/import", p.ID, pkg.ID), map[string]any{})
	if code != http.StatusOK {
		t.Fatalf("import = %d %s", code, body)
	}
	if pkg.Import == nil || pkg.Import.Added != 1 || pkg.Import.Failed != 1 || pkg.Import.Total != 2 {
		t.Fatalf("import = %+v", pkg.Import)
	}
	if len(pkg.Import.Failures) != 1 || pkg.Import.Failures[0].Name != "Project/VariableSets/Broken.flvar" || pkg.Import.Failures[0].Error == "" {
		t.Fatalf("failures = %+v", pkg.Import.Failures)
	}
	if n := testutil.CountRows(t, e.pool, `SELECT count(*) FROM flare_package_files WHERE package_id = $1 AND file_id IS NULL`, pkg.ID); n != 1 {
		t.Errorf("package files with no project file = %d, want 1", n)
	}
	if got := e.list(t, p.ID); len(got) != 1 || got[0].Import == nil || len(got[0].Import.Failures) != 1 {
		t.Errorf("list = %+v, want the failure listed", got)
	}

	rec := testutil.DoRequest(t, e.router, "GET", fmt.Sprintf("/api/projects/%d/flare-packages/%d/download?lang=de", p.ID, pkg.ID), nil, e.owner.ID, e.tenant.ID)
	testutil.AssertStatus(t, rec, http.StatusOK)
	_, contents := readZip(t, rec.Body.Bytes())
	if got := contents["Printer/Project/VariableSets/Broken.flvar"]; got != broken {
		t.Errorf("failed file in the download = %q, want it as uploaded", got)
	}
}

// failingDelete refuses to remove one key.
type failingDelete struct {
	*file.MemoryStore
	key string
}

func (f failingDelete) DeleteKeys(ctx context.Context, keys []string) error {
	for _, k := range keys {
		if k == f.key {
			return errors.New("storage refused the delete")
		}
	}
	return f.MemoryStore.DeleteKeys(ctx, keys)
}

// A zip the sweep cannot remove does not stop it: the other packages and the
// batch sweep still run, the package is closed to Import at once, the sweep
// fails so the error is reported, and the next sweep removes the package.
func TestIntegrationFlarePackage_SweepSkipsAZipItCannotRemove(t *testing.T) {
	e := newEnv(t, "FlarePkgSweepFail")
	ctx := context.Background()
	first := testutil.SeedProject(t, e.q, e.tenant.ID, "First", "en", []string{"de"})
	second := testutil.SeedProject(t, e.q, e.tenant.ID, "Second", "en", []string{"de"})
	third := testutil.SeedProject(t, e.q, e.tenant.ID, "Third", "en", []string{"de"})
	stuck := e.mustUpload(t, first.ID, "Printer.zip", printerZip(t))
	other := e.mustUpload(t, second.ID, "Printer.zip", printerZip(t))
	if _, err := e.pool.Exec(ctx, `UPDATE flare_packages SET created_at = now() - interval '25 hours' WHERE id = ANY($1)`, []int64{stuck.ID, other.ID}); err != nil {
		t.Fatal(err)
	}
	// An import left open for a day: the batch sweep fails its files.
	abandoned := e.mustUpload(t, third.ID, "Printer.zip", printerZip(t))
	if code, _, body := e.do(t, "POST", fmt.Sprintf("/api/projects/%d/flare-packages/%d/import", third.ID, abandoned.ID), map[string]any{}); code != http.StatusOK {
		t.Fatalf("import = %d %s", code, body)
	}
	if _, err := e.pool.Exec(ctx, `UPDATE attach_batches SET status = 'running', created_at = now() - interval '25 hours' WHERE flare_package_id = $1`, abandoned.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(ctx, `UPDATE attach_batch_files SET status = 'queued' WHERE batch_id = (SELECT id FROM attach_batches WHERE flare_package_id = $1)`, abandoned.ID); err != nil {
		t.Fatal(err)
	}
	stuckPath, otherPath := e.storagePath(t, stuck.ID), e.storagePath(t, other.ID)
	files := file.NewHandler(e.q, e.pool, e.store, &testutil.RecordingEnqueuer{})

	store := failingDelete{MemoryStore: e.store, key: stuckPath}
	if err := attachbatch.New(e.pool, files, store, nil).HandleSweep(ctx, attachbatch.NewSweepTask()); err == nil {
		t.Error("sweep with a zip it cannot remove = nil, want the error reported")
	}
	if n := testutil.CountRows(t, e.pool, `SELECT count(*) FROM attach_batch_files WHERE status = 'queued' AND batch_id = (SELECT id FROM attach_batches WHERE flare_package_id = $1)`, abandoned.ID); n != 0 {
		t.Errorf("abandoned batch files still queued = %d, want 0: the batch sweep did not run", n)
	}
	if _, err := e.store.Download(ctx, otherPath); !errors.Is(err, file.ErrBlobNotFound) {
		t.Errorf("the other zip: %v, want removed", err)
	}
	if n := testutil.CountRows(t, e.pool, `SELECT count(*) FROM flare_packages WHERE id = $1`, other.ID); n != 0 {
		t.Errorf("the other package's rows = %d, want 0", n)
	}
	if _, err := e.store.Download(ctx, stuckPath); err != nil {
		t.Fatalf("the zip the store refused to remove: %v, want kept", err)
	}
	if code, _, body := e.do(t, "POST", fmt.Sprintf("/api/projects/%d/flare-packages/%d/import", first.ID, stuck.ID), map[string]any{}); code != http.StatusNotFound {
		t.Errorf("import of the swept package = %d %s, want 404", code, body)
	}

	if err := attachbatch.New(e.pool, files, e.store, nil).HandleSweep(ctx, attachbatch.NewSweepTask()); err != nil {
		t.Fatalf("second sweep: %v", err)
	}
	if _, err := e.store.Download(ctx, stuckPath); !errors.Is(err, file.ErrBlobNotFound) {
		t.Errorf("the zip after the second sweep: %v, want removed", err)
	}
	if n := testutil.CountRows(t, e.pool, `SELECT count(*) FROM flare_packages WHERE id = $1`, stuck.ID); n != 0 {
		t.Errorf("the package's rows after the second sweep = %d, want 0", n)
	}
}

// A download waits for a spool slot of the downloads, never for an import's:
// while its tenant holds one, or other tenants hold every one, it answers
// busy, and once one is free it goes through, with every import slot held.
func TestIntegrationFlarePackage_DownloadWaitsForASpoolSlot(t *testing.T) {
	e := newEnv(t, "FlarePkgSpoolBusy")
	ctx := context.Background()
	p := testutil.SeedProject(t, e.q, e.tenant.ID, "Printer help", "en", []string{"de"})
	pkg := e.mustUpload(t, p.ID, "Printer.zip", printerZip(t))
	defer attachbatch.HoldRunSpoolsForTesting(time.Millisecond)()
	defer flarepkg.DownloadSpools.SetWait(flarepkg.DownloadSpools.SetWait(10 * time.Millisecond))
	path := fmt.Sprintf("/api/projects/%d/flare-packages/%d/download?lang=de", p.ID, pkg.ID)

	// One tenant holds one slot, even while the pod has another free.
	own, err := flarepkg.DownloadSpools.Acquire(ctx, e.tenant.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if code, _, body := e.do(t, "GET", path, nil); code != http.StatusServiceUnavailable {
		t.Errorf("a second download of the same tenant = %d %s, want 503", code, body)
	}
	own()

	var releases []func()
	for i := range flarepkg.DownloadSpools.Size() {
		release, err := flarepkg.DownloadSpools.Acquire(ctx, -1-int64(i), 1)
		if err != nil {
			t.Fatal(err)
		}
		releases = append(releases, release)
	}

	code, _, body := e.do(t, "GET", path, nil)
	if code != http.StatusServiceUnavailable || !strings.Contains(body, "Try again in a moment") {
		t.Errorf("download while every slot is held = %d %s, want 503", code, body)
	}
	releases[0]()
	defer releases[1]()
	if code, _, body := e.do(t, "GET", path, nil); code != http.StatusOK {
		t.Errorf("download once a slot is free = %d %s, want 200", code, body)
	}
}

// Retry adds the files the import could not add, once the import is done,
// and only those: a file the user deleted stays deleted.
func TestIntegrationFlarePackage_RetryAddsTheFilesTheImportCouldNot(t *testing.T) {
	e := newEnv(t, "FlarePkgRetry")
	ctx := context.Background()
	p := testutil.SeedProject(t, e.q, e.tenant.ID, "Printer help", "en", []string{"de"})
	uploaded := printerZip(t)
	pkg := e.mustUpload(t, p.ID, "Printer.zip", uploaded)
	retry := fmt.Sprintf("/api/projects/%d/flare-packages/%d/retry", p.ID, pkg.ID)
	if code, _, body := e.do(t, "POST", retry, nil); code != http.StatusConflict {
		t.Errorf("retry before Import = %d %s, want 409", code, body)
	}

	// The zip is gone while the import runs: every file fails.
	key := e.storagePath(t, pkg.ID)
	if err := e.store.DeleteKeys(ctx, []string{key}); err != nil {
		t.Fatal(err)
	}
	code, got, body := e.do(t, "POST", fmt.Sprintf("/api/projects/%d/flare-packages/%d/import", p.ID, pkg.ID), map[string]any{})
	if code != http.StatusOK || got.Import == nil || got.Import.Added != 0 || got.Import.Failed != len(printerFiles) || len(got.Import.Failures) != len(printerFiles) {
		t.Fatalf("import = %d %s", code, body)
	}
	for _, f := range got.Import.Failures {
		if !strings.Contains(f.Error, "could not be read") {
			t.Errorf("%s failed with %q, want the zip named", f.Name, f.Error)
		}
	}
	if n := testutil.CountRows(t, e.pool, `SELECT count(*) FROM files WHERE project_id = $1`, p.ID); n != 0 {
		t.Errorf("project files after the failed import = %d, want 0", n)
	}
	if err := e.store.Put(ctx, key, bytes.NewReader(uploaded)); err != nil {
		t.Fatal(err)
	}

	// While a batch of the package runs, a retry waits for it.
	if _, err := e.pool.Exec(ctx, `UPDATE attach_batches SET status = 'running' WHERE flare_package_id = $1`, pkg.ID); err != nil {
		t.Fatal(err)
	}
	if code, _, body := e.do(t, "POST", retry, nil); code != http.StatusConflict {
		t.Errorf("retry while the import runs = %d %s, want 409", code, body)
	}
	if _, err := e.pool.Exec(ctx, `UPDATE attach_batches SET status = 'done' WHERE flare_package_id = $1`, pkg.ID); err != nil {
		t.Fatal(err)
	}

	linguist := testutil.SeedUserWithRole(t, e.q, e.tenant.ID, "linguist@flarepkgretry.test", "pass", "linguist")
	rec := testutil.DoRequestWithRole(t, e.router, "POST", retry, nil, linguist.ID, e.tenant.ID, "linguist")
	testutil.AssertStatus(t, rec, http.StatusForbidden)
	stranger := testutil.SeedTenant(t, e.q, "FlarePkgRetryStranger")
	strangerOwner := testutil.SeedUser(t, e.q, stranger.ID, "owner@flarepkgretrystranger.test", "pass")
	rec = testutil.DoRequest(t, e.router, "POST", retry, nil, strangerOwner.ID, stranger.ID)
	testutil.AssertStatus(t, rec, http.StatusNotFound)

	code, got, body = e.do(t, "POST", retry, nil)
	if code != http.StatusOK || got.Import == nil || got.Import.Added != len(printerFiles) || got.Import.Failed != 0 {
		t.Fatalf("retry = %d %s", code, body)
	}
	if n := testutil.CountRows(t, e.pool, `SELECT count(*) FROM files WHERE project_id = $1`, p.ID); n != int64(len(printerFiles)) {
		t.Fatalf("project files after the retry = %d, want %d", n, len(printerFiles))
	}
	if code, _, body := e.do(t, "POST", retry, nil); code != http.StatusConflict {
		t.Errorf("retry with nothing left = %d %s, want 409", code, body)
	}

	// A file the user deletes is not added back by a later retry.
	if _, err := e.pool.Exec(ctx, `DELETE FROM files WHERE project_id = $1 AND name = $2`, p.ID, printerFiles[0]); err != nil {
		t.Fatal(err)
	}
	if code, _, body := e.do(t, "POST", retry, nil); code != http.StatusConflict {
		t.Errorf("retry after a delete = %d %s, want 409", code, body)
	}
}

// failedImport uploads content, imports it while its zip is gone so every
// file fails, and puts the zip back: the package waits for Add again.
func (e *env) failedImport(t *testing.T, projectID int64, content []byte, body map[string]any) pkgResponse {
	t.Helper()
	ctx := context.Background()
	pkg := e.mustUpload(t, projectID, "Printer.zip", content)
	key := e.storagePath(t, pkg.ID)
	if err := e.store.DeleteKeys(ctx, []string{key}); err != nil {
		t.Fatal(err)
	}
	code, got, resp := e.do(t, "POST", fmt.Sprintf("/api/projects/%d/flare-packages/%d/import", projectID, pkg.ID), body)
	if code != http.StatusOK || got.Import == nil || got.Import.Failed != pkg.FileCount {
		t.Fatalf("import = %d %s", code, resp)
	}
	if err := e.store.Put(ctx, key, bytes.NewReader(content)); err != nil {
		t.Fatal(err)
	}
	return pkg
}

// A retry keeps the consent to tracked changes given at Import.
func TestIntegrationFlarePackage_RetryKeepsTheTrackedChangesConsent(t *testing.T) {
	e := newEnv(t, "FlarePkgRetryChanges")
	p := testutil.SeedProject(t, e.q, e.tenant.ID, "Printer help", "en", []string{"de"})
	pkg := e.failedImport(t, p.ID, zipOf(t,
		entry{"Printer.flprj", project},
		entry{"Content/Pump.htm", fixture(t, "tracked-changes.htm")},
	), map[string]any{"tracked_changes": "accept"})

	code, got, body := e.do(t, "POST", fmt.Sprintf("/api/projects/%d/flare-packages/%d/retry", p.ID, pkg.ID), nil)
	if code != http.StatusOK || got.Import == nil || got.Import.Added != 1 || got.Import.Failed != 0 {
		t.Fatalf("retry = %d %s", code, body)
	}
}

// Two retries at once: the package's lock puts them in order, the first adds
// the files and the second is refused, with no second batch and no deadlock.
func TestIntegrationFlarePackage_TwoRetriesAtOnceAddTheFilesOnce(t *testing.T) {
	e := newEnv(t, "FlarePkgRetryRace")
	ctx := context.Background()
	p := testutil.SeedProject(t, e.q, e.tenant.ID, "Printer help", "en", []string{"de"})
	pkg := e.failedImport(t, p.ID, printerZip(t), map[string]any{})

	// Hold the package's row lock, so both retries reach it before either
	// goes on.
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // no-op after Commit
	if _, err := tx.Exec(ctx, `SELECT id FROM flare_packages WHERE id = $1 FOR NO KEY UPDATE`, pkg.ID); err != nil {
		t.Fatal(err)
	}
	codes := make(chan int, 2)
	for range 2 {
		go func() {
			rec := testutil.DoRequest(t, e.router, "POST", fmt.Sprintf("/api/projects/%d/flare-packages/%d/retry", p.ID, pkg.ID), nil, e.owner.ID, e.tenant.ID)
			codes <- rec.Code
		}()
	}
	testutil.WaitFor(t, func() bool {
		return testutil.CountRows(t, e.pool, `SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND query LIKE '%FROM flare_packages WHERE id%FOR NO KEY UPDATE%'`) == 2
	}, "both retries waiting for the package's lock")
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	got := map[int]int{}
	for range 2 {
		got[<-codes]++
	}
	if got[http.StatusOK] != 1 || got[http.StatusConflict] != 1 {
		t.Errorf("retry answers = %v, want one 200 and one 409", got)
	}
	if n := testutil.CountRows(t, e.pool, `SELECT count(*) FROM attach_batches WHERE flare_package_id = $1`, pkg.ID); n != 2 {
		t.Errorf("batches = %d, want the import's and one retry's", n)
	}
	if n := testutil.CountRows(t, e.pool, `SELECT count(*) FROM files WHERE project_id = $1`, p.ID); n != int64(len(printerFiles)) {
		t.Errorf("project files = %d, want %d", n, len(printerFiles))
	}
}

// The upload names at most 200 files with tracked changes, and counts all.
func TestIntegrationFlarePackage_TrackedChangesNamesAreCapped(t *testing.T) {
	e := newEnv(t, "FlarePkgChangesCap")
	p := testutil.SeedProject(t, e.q, e.tenant.ID, "Printer help", "en", []string{"de"})
	tracked := fixture(t, "tracked-changes.htm")
	entries := []entry{{"Printer.flprj", project}}
	for i := range 201 {
		entries = append(entries, entry{fmt.Sprintf("Content/T%03d.htm", i), tracked})
	}
	pkg := e.mustUpload(t, p.ID, "Printer.zip", zipOf(t, entries...))
	if pkg.TrackedCount != 201 || len(pkg.TrackedChanges) != 200 || pkg.TrackedChanges[0] != "Content/T000.htm" {
		t.Errorf("tracked changes = %d names (first %q), count %d; want 200 names from T000, count 201", len(pkg.TrackedChanges), pkg.TrackedChanges, pkg.TrackedCount)
	}
}
