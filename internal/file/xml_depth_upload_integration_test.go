package file_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"openloc/internal/parser"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// An XML upload nested deeper than the parser allows is refused with a 400
// that says why, and the server keeps answering.
func TestIntegrationUploadXML_TooDeepIsRefused(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)

	tenant := testutil.SeedTenant(t, q, "DepthCorp")
	user := testutil.SeedUser(t, q, tenant.ID, "depth@test.com", "pass123")
	project := testutil.SeedProject(t, q, tenant.ID, "Depth", "en", []string{"fr"})
	path := fmt.Sprintf("/api/projects/%d/files", project.ID)

	const depth = 1001
	deep := "<r>" + strings.Repeat("<a>", depth-1) + "Hello world." + strings.Repeat("</a>", depth-1) + "</r>"
	rec := testutil.DoMultipartUpload(t, router, path, "deep.xml", []byte(deep), nil, user.ID, tenant.ID, "")
	testutil.AssertStatus(t, rec, http.StatusBadRequest)
	if !strings.Contains(rec.Body.String(), "nested too deeply") {
		t.Errorf("body %s, want the nesting message", rec.Body.String())
	}

	rec = testutil.DoMultipartUpload(t, router, path, "fine.xml", []byte("<r><p>Hello world.</p></r>"), nil, user.ID, tenant.ID, "")
	testutil.AssertStatus(t, rec, http.StatusCreated)
}

// While the server is busy reading other large files, an XML upload answers
// 503 with a message to try again; a format read as a stream is not held up.
func TestIntegrationUploadXML_BusyIs503(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)

	tenant := testutil.SeedTenant(t, q, "BusyCorp")
	user := testutil.SeedUser(t, q, tenant.ID, "busy@test.com", "pass123")
	project := testutil.SeedProject(t, q, tenant.ID, "Busy", "en", []string{"fr"})
	path := fmt.Sprintf("/api/projects/%d/files", project.ID)

	release := parser.HoldParseBudgetForTesting(50 * time.Millisecond)
	defer release()
	rec := testutil.DoMultipartUpload(t, router, path, "busy.xml", []byte("<r><p>Hello world.</p></r>"), nil, user.ID, tenant.ID, "")
	testutil.AssertStatus(t, rec, http.StatusServiceUnavailable)
	if !strings.Contains(rec.Body.String(), "Try again in a moment") {
		t.Errorf("body %s, want the busy message", rec.Body.String())
	}
	rec = testutil.DoMultipartUpload(t, router, path, "plain.txt", []byte("Hello world."), nil, user.ID, tenant.ID, "")
	testutil.AssertStatus(t, rec, http.StatusCreated)

	release()
	rec = testutil.DoMultipartUpload(t, router, path, "busy.xml", []byte("<r><p>Hello world.</p></r>"), nil, user.ID, tenant.ID, "")
	testutil.AssertStatus(t, rec, http.StatusCreated)
}
