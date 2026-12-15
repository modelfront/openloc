package pipeline_test

import (
	"context"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/pipeline"
	"openloc/internal/testutil"
)

// Batch download limits: repeated ids, ids checked before any bytes are read,
// and the size cap. The one-entry-at-a-time build is pinned by
// TestWriteArchive_CompressesEachEntryBeforeTheNext.

// countingStorage is stubStorage that counts reads.
type countingStorage struct {
	stubStorage
	reads *atomic.Int32
}

func (s countingStorage) Download(ctx context.Context, path string) (io.ReadCloser, error) {
	s.reads.Add(1)
	return s.stubStorage.Download(ctx, path)
}

func TestIntegration_ProjectDownload_RepeatedIDsCollapse(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()

	fx := setupDownloadFixture(t, q, "repeat", "a.txt", "b.txt")
	storage := stubStorage{byPath: fx.Contents}
	f0, f1 := fx.Files[0].ID, fx.Files[1].ID

	w := postDownload(t, q, pool, storage, fx, fx.TenantID, map[string]any{
		"format": "original", "file_ids": []int64{f0, f0, f1, f0},
	})
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	if got, want := zipNames(t, w.Body.Bytes()), []string{"a.txt", "b.txt"}; !slices.Equal(got, want) {
		t.Errorf("repeated file ids must give one entry each, in first-seen order: got %v, want %v", got, want)
	}

	// The same job twice is one item, so it comes back as the file itself.
	j0 := fx.Jobs[0].ID
	w = postDownload(t, q, pool, storage, fx, fx.TenantID, map[string]any{
		"format": "source", "job_ids": []int64{j0, j0},
	})
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	if ct := w.Header().Get("Content-Type"); ct == "application/zip" {
		t.Errorf("one job named twice must not become a two-entry archive")
	}
}

// A foreign id anywhere in the list is refused before a single file is read.
func TestIntegration_ProjectDownload_ForeignIDRefusedBeforeAnyRead(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()

	fx := setupDownloadFixture(t, q, "early", "mine.txt", "also-mine.txt")
	otherProject := testutil.SeedProject(t, q, fx.TenantID, "Early Other", "en", []string{"es"})
	otherFile := testutil.SeedFile(t, q, otherProject.ID, "theirs.txt", db.FileFormatTxt)
	otherJob := testutil.SeedJob(t, q, otherFile.ID, "es")
	otherTenant := testutil.SeedTenant(t, q, "Early Intruder Corp")
	otherTenantProject := testutil.SeedProject(t, q, otherTenant.ID, "Intruder Project", "en", []string{"es"})
	otherTenantFile := testutil.SeedFile(t, q, otherTenantProject.ID, "intruder.txt", db.FileFormatTxt)

	cases := []struct {
		name string
		body map[string]any
	}{
		{"original, other project", map[string]any{"format": "original", "file_ids": append(fx.fileIDs(), otherFile.ID)}},
		{"original, other tenant", map[string]any{"format": "original", "file_ids": append(fx.fileIDs(), otherTenantFile.ID)}},
		{"source, other project", map[string]any{"format": "source", "job_ids": append(fx.jobIDs(), otherJob.ID)}},
		{"xliff, other project", map[string]any{"format": "xliff", "job_ids": append(fx.jobIDs(), otherJob.ID)}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reads := &atomic.Int32{}
			storage := countingStorage{stubStorage: stubStorage{byPath: fx.Contents}, reads: reads}
			w := postDownload(t, q, pool, storage, fx, fx.TenantID, tc.body)
			if w.Code != http.StatusNotFound {
				t.Fatalf("expected 404, got %d: %s", w.Code, w.Body.String())
			}
			if n := reads.Load(); n != 0 {
				t.Errorf("read %d stored file(s) before refusing the foreign id", n)
			}
		})
	}
}

// A batch over the size cap is a 413 with a JSON error, never a partial archive.
func TestIntegration_ProjectDownload_OverSizeCapIs413(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()

	fx := setupDownloadFixture(t, q, "cap", "one.txt", "two.txt")
	storage := stubStorage{byPath: fx.Contents}
	// Each stored original is 14 bytes: the first fits, the second does not.
	pipeline.SetMaxDownloadBytesForTest(t, 20)

	for _, body := range []map[string]any{
		{"format": "original", "file_ids": fx.fileIDs()},
		{"format": "source", "job_ids": fx.jobIDs()},
	} {
		w := postDownload(t, q, pool, storage, fx, fx.TenantID, body)
		if w.Code != http.StatusRequestEntityTooLarge {
			t.Fatalf("%v: expected 413, got %d: %s", body["format"], w.Code, w.Body.String())
		}
		if ct := w.Header().Get("Content-Type"); ct == "application/zip" {
			t.Errorf("%v: an over-cap batch must not start an archive", body["format"])
		}
	}
}

// With every archive-build slot taken, a batch download is a 503 with a
// message the Files tab shows; once a slot frees, the same request succeeds.
// A one-item download builds no archive and needs no slot.
func TestIntegration_ProjectDownload_BusyIs503(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()

	fx := setupDownloadFixture(t, q, "busy", "one.txt", "two.txt")
	storage := stubStorage{byPath: fx.Contents}
	release := pipeline.HoldDownloadSlotsForTest(t)

	batch := map[string]any{"format": "original", "file_ids": fx.fileIDs()}
	w := postDownload(t, q, pool, storage, fx, fx.TenantID, batch)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 with every slot taken, got %d: %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "Try again in a moment") {
		t.Errorf("503 body must tell the person to try again: %s", w.Body.String())
	}

	single := map[string]any{"format": "original", "file_ids": fx.fileIDs()[:1]}
	if w := postDownload(t, q, pool, storage, fx, fx.TenantID, single); w.Code != http.StatusOK {
		t.Fatalf("a one-item download needs no slot: got %d: %s", w.Code, w.Body.String())
	}

	release()
	// One more time than there are slots: a finished download gives its slot back.
	for i := range pipeline.DownloadSlotsForTest() + 1 {
		if w := postDownload(t, q, pool, storage, fx, fx.TenantID, batch); w.Code != http.StatusOK {
			t.Fatalf("run %d after the slots freed: expected 200, got %d: %s", i, w.Code, w.Body.String())
		}
	}
}
