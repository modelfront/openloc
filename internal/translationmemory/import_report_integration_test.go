package translationmemory_test

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/translationmemory"
)

func (e xliffImportEnv) report(t *testing.T, tmID, importID, userID, tenantID int64, role string) *httptest.ResponseRecorder {
	t.Helper()
	return testutil.DoRequestWithRole(t, e.router, "GET", fmt.Sprintf("/api/tms/%d/imports/%d/report", tmID, importID), nil, userID, tenantID, role)
}

// The report of an import is a CSV of the units it left out, in file order,
// each with its reason in words; text a spreadsheet would run as a formula is
// escaped.
func TestIntegrationImportReport_ListsTheUnitsLeftOut(t *testing.T) {
	e := newXLIFFImportEnv(t)
	doc := strings.Replace(xliffWithLocked, `<source>Draft</source>`, `<source>=SUM(A1)</source>`, 1)
	_, imp := e.upload(t, "done.docx.xlf", doc, nil)
	waitImportDone(t, e.q, imp.ID)

	rec := e.report(t, e.tm, imp.ID, e.user, e.tenant, "project_manager")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if cd := rec.Header().Get("Content-Disposition"); !strings.Contains(cd, `filename="done.docx - units not imported.csv"`) {
		t.Errorf("Content-Disposition = %q, want the report named after the file", cd)
	}
	body := rec.Body.Bytes()
	if !bytes.HasPrefix(body, []byte{0xEF, 0xBB, 0xBF}) {
		t.Fatal("the CSV does not start with a UTF-8 BOM")
	}
	got, err := csv.NewReader(bytes.NewReader(body[3:])).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	want := [][]string{
		{"Position in file", "Unit ID", "Reason", "File status", "Source", "Target"},
		{"3", "3", "Not confirmed", "Approved automatically", "Auto", "Automatisch"},
		{"4", "6", "Not confirmed", "Confirmed by AI assistant", "Assistant", "Assistent"},
		{"5", "4", "Not confirmed", "needs-review-translation", "'=SUM(A1)", "Entwurf"},
		{"6", "7", "Locked", "", "Brand", "Marke"},
		{"7", "5", "No translation", "", "Empty", ""},
	}
	if !slices.EqualFunc(got, want, slices.Equal[[]string]) {
		t.Errorf("report =\n%v\nwant\n%v", got, want)
	}
}

// A report is for managers of the import's own organization: a linguist is
// refused, another organization finds nothing, and an import is found only
// under its own TM.
func TestIntegrationImportReport_Access(t *testing.T) {
	e := newXLIFFImportEnv(t)
	_, imp := e.upload(t, "done.xlf", xliffWithLocked, nil)
	waitImportDone(t, e.q, imp.ID)

	linguist := testutil.SeedUserWithRole(t, e.q, e.tenant, "xliff-import-linguist@test.com", "pass", "linguist")
	if rec := e.report(t, e.tm, imp.ID, linguist.ID, e.tenant, "linguist"); rec.Code != http.StatusForbidden {
		t.Errorf("linguist: status %d, want 403", rec.Code)
	}
	manager := testutil.SeedUserWithRole(t, e.q, e.tenant, "xliff-import-pm@test.com", "pass", "project_manager")
	if rec := e.report(t, e.tm, imp.ID, manager.ID, e.tenant, "project_manager"); rec.Code != http.StatusOK {
		t.Errorf("project manager: status %d, want 200", rec.Code)
	}

	other := testutil.SeedTenant(t, e.q, "XLIFFImportOther")
	outsider := testutil.SeedUser(t, e.q, other.ID, "xliff-import-other@test.com", "pass")
	if rec := e.report(t, e.tm, imp.ID, outsider.ID, other.ID, "owner"); rec.Code != http.StatusNotFound {
		t.Errorf("another organization, the import's TM: status %d, want 404", rec.Code)
	}
	otherTM := testutil.SeedTM(t, e.q, other.ID, "Other TM")
	rec := e.report(t, otherTM.ID, imp.ID, outsider.ID, other.ID, "owner")
	if rec.Code != http.StatusNotFound {
		t.Errorf("another organization, its own TM: status %d, want 404", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "Automatisch") {
		t.Error("another organization read the report's text")
	}

	sibling := testutil.SeedTM(t, e.q, e.tenant, "Sibling TM")
	if rec := e.report(t, sibling.ID, imp.ID, e.user, e.tenant, "owner"); rec.Code != http.StatusNotFound {
		t.Errorf("the import under another TM of the organization: status %d, want 404", rec.Code)
	}
}

// An import keeps at most the cap of units for its report and says so; its
// counts still cover every unit.
func TestIntegrationImportReport_CapIsFlagged(t *testing.T) {
	e := newXLIFFImportEnv(t)
	defer translationmemory.SetMaxReportUnits(2)()
	_, imp := e.upload(t, "done.xlf", xliffWithLocked, nil)
	done := waitImportDone(t, e.q, imp.ID)
	bd := breakdownOf(t, done)
	if !bd.ReportTruncated || done.Skipped != 5 {
		t.Errorf("skipped %d, truncated %v; want 5 skipped and the report flagged as partial", done.Skipped, bd.ReportTruncated)
	}
	if n := len(reportRows(t, e.pool, imp.ID)); n != 2 {
		t.Errorf("the report keeps %d units, want the cap of 2", n)
	}
}

// A TM keeps the reports of the ten imports its history lists: the eleventh
// import removes the first one's, and only this TM's.
func TestIntegrationImportReport_OldReportsAreRemoved(t *testing.T) {
	e := newXLIFFImportEnv(t)
	// Another organization's TM with one import of its own.
	other := testutil.SeedTenant(t, e.q, "XLIFFImportNeighbour")
	neighbour := testutil.SeedUser(t, e.q, other.ID, "xliff-import-neighbour@test.com", "pass")
	otherTM := testutil.SeedTM(t, e.q, other.ID, "Neighbour TM")
	_, otherImp := uploadImport(t, e.router, otherTM.ID, "done.xlf", xliffWithLocked, nil, neighbour.ID, other.ID)
	waitImportDone(t, e.q, otherImp.ID)
	otherRows := len(reportRows(t, e.pool, otherImp.ID))
	if otherRows == 0 {
		t.Fatal("the other organization's import has no report rows to begin with")
	}

	var ids []int64
	for range 11 {
		_, imp := e.upload(t, "done.xlf", xliffWithLocked, nil)
		waitImportDone(t, e.q, imp.ID)
		ids = append(ids, imp.ID)
	}
	if n := len(reportRows(t, e.pool, ids[0])); n != 0 {
		t.Errorf("the first import still has %d report rows, want none", n)
	}
	if n := len(reportRows(t, e.pool, ids[1])); n == 0 {
		t.Error("the second import lost its report")
	}
	if n := len(reportRows(t, e.pool, otherImp.ID)); n != otherRows {
		t.Errorf("the other organization's import keeps %d report rows, want its %d", n, otherRows)
	}
}

// A report longer than one read comes out whole: every unit once, in file
// order.
func TestIntegrationImportReport_PagesThroughEveryUnit(t *testing.T) {
	e := newXLIFFImportEnv(t)
	defer translationmemory.SetImportReportBatch(2)()
	_, imp := e.upload(t, "done.xlf", xliffWithLocked, nil)
	waitImportDone(t, e.q, imp.ID)

	rec := e.report(t, e.tm, imp.ID, e.user, e.tenant, "owner")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d, want 200", rec.Code)
	}
	got, err := csv.NewReader(bytes.NewReader(rec.Body.Bytes()[3:])).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	var positions []string
	for _, line := range got[1:] {
		positions = append(positions, line[0])
	}
	if want := []string{"3", "4", "5", "6", "7"}; !slices.Equal(positions, want) {
		t.Errorf("positions in the report = %v, want %v", positions, want)
	}
}

// failingReport is a querier whose report read fails.
type failingReport struct{ db.Querier }

func (failingReport) ListTMImportUnitsBatch(context.Context, db.ListTMImportUnitsBatchParams) ([]db.TmImportUnit, error) {
	return nil, errors.New("report read failed")
}

// A report that cannot be read is a server error, not an empty file that
// reads as "nothing was left out".
func TestIntegrationImportReport_FailedReadIsAnError(t *testing.T) {
	e := newXLIFFImportEnv(t)
	_, imp := e.upload(t, "done.xlf", xliffWithLocked, nil)
	waitImportDone(t, e.q, imp.ID)

	h := translationmemory.NewHandler(failingReport{e.q}, e.pool)
	r := chi.NewRouter()
	r.Get("/api/tms/{tmID}/imports/{importID}/report", h.HandleDownloadImportReport)
	req := httptest.NewRequest("GET", fmt.Sprintf("/api/tms/%d/imports/%d/report", e.tm, imp.ID), nil)
	req = req.WithContext(auth.WithClaims(req.Context(), &auth.Claims{TenantID: e.tenant, UserID: e.user, Role: "owner"}))
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusInternalServerError {
		t.Errorf("status %d, want 500", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); strings.Contains(ct, "csv") {
		t.Errorf("Content-Type %q: a failed report must not answer as a CSV download", ct)
	}
	if strings.Contains(rec.Body.String(), "report read failed") {
		t.Error("the response shows the internal error")
	}
}
