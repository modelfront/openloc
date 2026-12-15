package pipeline_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/parser"
	"openloc/internal/pipeline"
	"openloc/internal/testutil"
)

const busyText = "Try again in a moment"

// busyFixture is the download fixture's TXT file plus an XML file, whose
// export rebuilds a tree and so waits for room in the parse budget.
func busyFixture(t *testing.T, q db.Querier, prefix string) (downloadFixture, stubStorage) {
	t.Helper()
	fx := setupDownloadFixture(t, q, prefix, "plain.txt")
	xml := testutil.SeedFile(t, q, fx.ProjectID, "guide.xml", db.FileFormatXml)
	fx.Contents[xml.StoragePath] = []byte("<r><p>Hello world.</p></r>")
	fx.Files = append(fx.Files, xml)
	fx.Jobs = append(fx.Jobs, testutil.SeedJob(t, q, xml.ID, "es"))
	return fx, stubStorage{byPath: fx.Contents}
}

func getExport(t *testing.T, h *pipeline.Handler, fx downloadFixture, fileID int64) *httptest.ResponseRecorder {
	t.Helper()
	r := chi.NewRouter()
	r.Get("/files/{fileID}/export", h.HandleExportFile)
	req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/files/%d/export?lang=es", fileID), nil)
	req = req.WithContext(auth.WithClaims(req.Context(), &auth.Claims{TenantID: fx.TenantID, UserID: fx.UserID, Role: "owner"}))
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

// While the server is busy reading other large files, an XML export answers
// 503 with a message to try again; a TXT export is not held up.
func TestIntegration_ExportFile_BusyIs503(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	fx, storage := busyFixture(t, q, "busyexport")
	h := pipeline.NewHandler(q, pipeline.NewService(q, pipeline.NewPgxTxRunner(pool), storage))
	txt, xml := fx.Files[0].ID, fx.Files[1].ID

	release := parser.HoldParseBudgetForTesting(50 * time.Millisecond)
	defer release()
	w := getExport(t, h, fx, xml)
	if w.Code != http.StatusServiceUnavailable || !strings.Contains(w.Body.String(), busyText) {
		t.Errorf("XML export while busy = %d %s, want 503 with the busy message", w.Code, w.Body.String())
	}
	if w := getExport(t, h, fx, txt); w.Code != http.StatusOK {
		t.Errorf("TXT export while busy = %d %s, want 200", w.Code, w.Body.String())
	}

	release()
	if w := getExport(t, h, fx, xml); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Hello world.") {
		t.Errorf("XML export after = %d %s, want 200 with the file", w.Code, w.Body.String())
	}
}

// A batch download with an XML file in it answers 503 while the parse budget
// is full, and gives back its download slot: more busy requests than there are
// slots still get the busy answer, not "too many downloads".
func TestIntegration_ProjectDownload_BusyIs503AndFreesItsSlot(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	fx, storage := busyFixture(t, q, "busydownload")
	body := map[string]any{"format": "source", "job_ids": fx.jobIDs()}

	release := parser.HoldParseBudgetForTesting(50 * time.Millisecond)
	defer release()
	for i := range 4 {
		w := postDownload(t, q, pool, storage, fx, fx.TenantID, body)
		if w.Code != http.StatusServiceUnavailable || !strings.Contains(w.Body.String(), "large files") {
			t.Fatalf("download %d while busy = %d %s, want 503 with the parse busy message", i+1, w.Code, w.Body.String())
		}
	}

	release()
	w := postDownload(t, q, pool, storage, fx, fx.TenantID, body)
	if w.Code != http.StatusOK {
		t.Fatalf("download after = %d %s, want 200", w.Code, w.Body.String())
	}
	if got := zipNames(t, w.Body.Bytes()); len(got) != 2 {
		t.Errorf("zip entries = %v, want the TXT and the XML file", got)
	}
}
