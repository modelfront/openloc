package translationmemory_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"openloc/internal/testutil"
	"openloc/internal/translationmemory"
)

// xliffRequests are the requests that read an XLIFF file whole, with the
// answer each gives to a good one.
var xliffRequests = map[string]int{"/import/preview": http.StatusOK, "/import": http.StatusAccepted}

func (e xliffImportEnv) postXLIFF(t *testing.T, path, content string) *httptest.ResponseRecorder {
	t.Helper()
	return postImport(t, e, path, "done.xlf", content, nil, e.user, e.tenant)
}

// otherTenant is e as another organization with a TM of its own.
func (e xliffImportEnv) otherTenant(t *testing.T, name string) xliffImportEnv {
	t.Helper()
	tenant := testutil.SeedTenant(t, e.q, name)
	e.tenant = tenant.ID
	e.user = testutil.SeedUser(t, e.q, tenant.ID, strings.ToLower(name)+"@test.com", "pass").ID
	e.tm = testutil.SeedTM(t, e.q, tenant.ID, name+" TM").ID
	return e
}

func holdXLIFFCheck(t *testing.T, tenantID int64) (release func()) {
	t.Helper()
	release, err := translationmemory.HoldXLIFFCheck(tenantID)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(release)
	return release
}

func wantParserBusy(t *testing.T, what string, rec *httptest.ResponseRecorder) {
	t.Helper()
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), `"parser_busy"`) {
		t.Errorf("%s = %d %s, want 503 parser_busy", what, rec.Code, rec.Body.String())
	}
}

// Requests read one XLIFF file at a time for a tenant and two in all; one past
// that answers 503 and starts no import.
func TestIntegrationXLIFFCheck_LimitsTheFilesReadInRequests(t *testing.T) {
	for path, ok := range xliffRequests {
		t.Run(path, func(t *testing.T) {
			e := newXLIFFImportEnv(t)
			second, third := e.otherTenant(t, "SecondReader"), e.otherTenant(t, "ThirdReader")
			defer translationmemory.SetXLIFFCheckWait(50 * time.Millisecond)()

			release := holdXLIFFCheck(t, e.tenant)
			wantParserBusy(t, "the tenant's second file", e.postXLIFF(t, path, xliffForTM))
			if rec := second.postXLIFF(t, path, xliffForTM); rec.Code != ok {
				t.Errorf("another tenant's file = %d %s, want %d", rec.Code, rec.Body.String(), ok)
			}
			holdXLIFFCheck(t, second.tenant)
			wantParserBusy(t, "a third file in all", third.postXLIFF(t, path, xliffForTM))

			release()
			if rec := e.postXLIFF(t, path, xliffForTM); rec.Code != ok {
				t.Errorf("the tenant's file once there is room = %d %s, want %d", rec.Code, rec.Body.String(), ok)
			}
			if path == "/import" {
				endImports(t, second)
				if mine, theirs := endImports(t, e), endImports(t, third); mine != 1 || theirs != 0 {
					t.Errorf("imports = %d and %d, want 1 and 0: a refused file starts none", mine, theirs)
				}
			}
		})
	}
}

// endImports waits for the imports of the TM to end and returns how many it has.
func endImports(t *testing.T, e xliffImportEnv) int {
	t.Helper()
	imports, err := e.q.ListTMImports(t.Context(), e.tm)
	if err != nil {
		t.Fatal(err)
	}
	for _, imp := range imports {
		waitImportDone(t, e.q, imp.ID)
	}
	return len(imports)
}

// A tenant's second file waits for the first and is then read.
func TestIntegrationXLIFFCheck_TheSecondFileWaits(t *testing.T) {
	e := newXLIFFImportEnv(t)
	defer translationmemory.SetXLIFFCheckWait(longWait)()
	release := holdXLIFFCheck(t, e.tenant)
	answer := make(chan *httptest.ResponseRecorder, 1)
	go func() { answer <- e.postXLIFF(t, "/import/preview", xliffForTM) }()
	select {
	case rec := <-answer:
		t.Fatalf("the second file was answered %d while the first was read", rec.Code)
	case <-time.After(200 * time.Millisecond):
	}
	release()
	if rec := <-answer; rec.Code != http.StatusOK {
		t.Errorf("the second file = %d %s, want 200", rec.Code, rec.Body.String())
	}
}

// A refused file gives its place back.
func TestIntegrationXLIFFCheck_ARefusedFileGivesItsPlaceBack(t *testing.T) {
	e := newXLIFFImportEnv(t)
	defer translationmemory.SetXLIFFCheckWait(50 * time.Millisecond)()
	for path, ok := range xliffRequests {
		if rec := e.postXLIFF(t, path, `<xliff version="1.2"><broken`); rec.Code != http.StatusBadRequest {
			t.Fatalf("POST %s with a broken file = %d %s, want 400", path, rec.Code, rec.Body.String())
		}
		if rec := e.postXLIFF(t, path, xliffForTM); rec.Code != ok {
			t.Errorf("POST %s after a broken file = %d %s, want %d", path, rec.Code, rec.Body.String(), ok)
		}
	}
	endImports(t, e)
}

// A running import reads its file under its import slot only, so requests that
// read files do not hold it up.
func TestIntegrationXLIFFCheck_DoesNotHoldUpARunningImport(t *testing.T) {
	e := newXLIFFImportEnv(t)
	defer translationmemory.SetXLIFFCheckWait(50 * time.Millisecond)()
	releaseSlots := translationmemory.HoldImportSlots(longWait)
	defer releaseSlots()
	resp, imp := e.upload(t, "done.xlf", xliffForTM, nil)
	wantAccepted(t, resp)
	holdXLIFFCheck(t, e.tenant)
	releaseSlots()
	if done := waitImportDone(t, e.q, imp.ID); done.Status != "completed" {
		t.Errorf("import = %s, want completed", done.Status)
	}
}
