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

// tu2 was cleared in Trados before the upload (Trados' edit record, no
// state); tu3 was emptied by hand (state kept, no text).
const clearedRoundTripSDLXLIFF = `<?xml version="1.0" encoding="utf-8"?>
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
      <target><mrk mtype="seg" mid="2"/></target>
      <sdl:seg-defs><sdl:seg id="2"><sdl:value key="last_modified_by">translator</sdl:value><sdl:value key="modified_on">12/04/2026 11:57:55</sdl:value></sdl:seg></sdl:seg-defs>
    </trans-unit>
    <trans-unit id="tu3">
      <source>Third sentence.</source>
      <seg-source><mrk mtype="seg" mid="3">Third sentence.</mrk></seg-source>
      <target><mrk mtype="seg" mid="3"/></target>
      <sdl:seg-defs><sdl:seg id="3" conf="Draft" origin="interactive"/></sdl:seg-defs>
    </trans-unit>
  </body></file>
</xliff>`

// A segment that was already empty in the uploaded file, and so in the
// download, is not a segment emptied in Trados: whatever Trados recorded on
// it before the upload, importing the download back keeps what OpenLoc
// translated since.
func TestIntegration_DownloadedFileReimport_KeepsTextOfSegmentsEmptyAtDownload(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	router := apptest.NewTestRouter(pool)
	tenant := testutil.SeedTenant(t, q, "DownloadClearedRoundTrip")
	user := testutil.SeedUser(t, q, tenant.ID, "owner@download-cleared.test", "pass")
	project := testutil.SeedProject(t, q, tenant.ID, "Download cleared", "en", []string{"es-es"})

	rec := testutil.DoFileUpload(t, router, fmt.Sprintf("/api/projects/%d/files", project.ID), "a.docx.sdlxliff",
		"application/octet-stream", clearedRoundTripSDLXLIFF, user.ID, tenant.ID)
	testutil.AssertStatus(t, rec, http.StatusCreated)
	var up struct {
		Data db.File `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &up)

	svc := pipeline.NewService(q, pipeline.NewPgxTxRunner(pool), stubStorage{byPath: map[string][]byte{up.Data.StoragePath: []byte(clearedRoundTripSDLXLIFF)}})
	data, _, err := svc.ExportFile(ctx, tenant.ID, up.Data.ID, "es-es")
	if err != nil {
		t.Fatalf("export: %v", err)
	}

	// Translated in OpenLoc after the download.
	for key, text := range map[string]string{"tu2": "Segunda frase.", "tu3": "Tercera frase."} {
		if _, err := pool.Exec(ctx, `
			UPDATE translations t SET active_text = $3 FROM segments s
			WHERE s.id = t.segment_id AND s.file_id = $1 AND s.segment_key = $2 AND t.target_language = 'es-es'`,
			up.Data.ID, key, text); err != nil {
			t.Fatal(err)
		}
	}

	rec = testutil.DoFileUploadWithRole(t, router, fmt.Sprintf("/api/files/%d/reimport-xliff?lang=es-es", up.Data.ID),
		"a.docx.sdlxliff", string(data), user.ID, tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)
	var res struct {
		Data struct {
			Applied   bool `json:"applied"`
			Updated   int  `json:"updated"`
			Untouched int  `json:"untouched_no_change"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if !res.Data.Applied || res.Data.Updated != 0 || res.Data.Untouched != 3 {
		t.Errorf("re-import of the downloaded file: %+v, want all three segments unchanged", res.Data)
	}
	got := testutil.TranslationsByKey(t, pool, up.Data.ID, "es-es")
	for key, want := range map[string]string{"tu2": "Segunda frase.", "tu3": "Tercera frase."} {
		if got[key].Text != want {
			t.Errorf("%s: text %q, want %q kept", key, got[key].Text, want)
		}
	}
}
