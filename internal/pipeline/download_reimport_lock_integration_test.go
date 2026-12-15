package pipeline_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/pipeline"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

const lockRoundTripSDLXLIFF = `<?xml version="1.0" encoding="utf-8"?>
<xliff xmlns:sdl="http://sdl.com/FileTypes/SdlXliff/1.0" version="1.2" xmlns="urn:oasis:names:tc:xliff:document:1.2">
  <file original="a.docx" source-language="en-US" target-language="es-ES" datatype="x-sdlfilterframework2"><body>
    <trans-unit id="tu1">
      <source>First sentence.</source>
      <seg-source><mrk mtype="seg" mid="1">First sentence.</mrk></seg-source>
      <target><mrk mtype="seg" mid="1">Primera frase.</mrk></target>
      <sdl:seg-defs><sdl:seg id="1" conf="Translated"/></sdl:seg-defs>
    </trans-unit>
    <trans-unit id="tu2">
      <source>Second sentence.</source>
      <seg-source><mrk mtype="seg" mid="2">Second sentence.</mrk></seg-source>
      <target><mrk mtype="seg" mid="2">Segunda frase.</mrk></target>
      <sdl:seg-defs><sdl:seg id="2" conf="Translated"/></sdl:seg-defs>
    </trans-unit>
  </body></file>
</xliff>`

// The translated SDLXLIFF writes the lock a manager set in OpenLoc back into
// its sdl:seg, so importing the downloaded file back keeps the lock: nothing
// changes and nothing waits for an unlock.
func TestIntegration_DownloadedFileReimport_KeepsLocks(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	router := apptest.NewTestRouter(pool)
	tenant := testutil.SeedTenant(t, q, "DownloadLockRoundTrip")
	user := testutil.SeedUser(t, q, tenant.ID, "owner@download-lock.test", "pass")
	project := testutil.SeedProject(t, q, tenant.ID, "Download lock", "en", []string{"es-es"})

	rec := testutil.DoFileUpload(t, router, fmt.Sprintf("/api/projects/%d/files", project.ID), "a.docx.sdlxliff",
		"application/octet-stream", lockRoundTripSDLXLIFF, user.ID, tenant.ID)
	testutil.AssertStatus(t, rec, http.StatusCreated)
	var up struct {
		Data db.File `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &up)
	if _, err := pool.Exec(ctx, `
		UPDATE translations t SET locked = true FROM segments s
		WHERE s.id = t.segment_id AND s.file_id = $1 AND s.segment_key = 'tu1' AND t.target_language = 'es-es'`, up.Data.ID); err != nil {
		t.Fatal(err)
	}

	svc := pipeline.NewService(q, pipeline.NewPgxTxRunner(pool), stubStorage{byPath: map[string][]byte{up.Data.StoragePath: []byte(lockRoundTripSDLXLIFF)}})
	data, _, err := svc.ExportFile(ctx, tenant.ID, up.Data.ID, "es-es")
	if err != nil {
		t.Fatalf("export: %v", err)
	}

	rec = testutil.DoFileUploadWithRole(t, router, fmt.Sprintf("/api/files/%d/reimport-xliff?lang=es-es", up.Data.ID),
		"a.docx.sdlxliff", string(data), user.ID, tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)
	var res struct {
		Data struct {
			Applied       bool `json:"applied"`
			ForceRequired bool `json:"force_required"`
			SkippedUnlock int  `json:"skipped_unlock"`
			Untouched     int  `json:"untouched_no_change"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if !res.Data.Applied || res.Data.ForceRequired || res.Data.SkippedUnlock != 0 || res.Data.Untouched != 2 {
		t.Errorf("re-import of the downloaded file: %+v, want both segments unchanged and nothing waiting", res.Data)
	}
	if r := testutil.TranslationsByKey(t, pool, up.Data.ID, "es-es")["tu1"]; !r.Locked {
		t.Errorf("tu1: %+v, want the manager's lock kept", r)
	}
}
