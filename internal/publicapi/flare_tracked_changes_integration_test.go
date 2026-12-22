package publicapi_test

import (
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
)

// The customer API refuses a MadCap Flare file with tracked changes, as the
// app route does, and takes it with tracked_changes=accept.
func TestIntegrationV1_FlareTrackedChanges(t *testing.T) {
	_, q, router, cleanup := newRouterWithPool(t)
	defer cleanup()
	f := newFixture(t, q, router, "FlareChangesV1")
	key := f.key(t, "owner")
	path := fmt.Sprintf("/api/v1/projects/%d/files", f.project.ID)
	topic, err := os.ReadFile("../parser/testdata/flare/tracked-changes.htm")
	if err != nil {
		t.Fatal(err)
	}

	rec := f.client.uploadWith(path, "Install.htm", topic, nil, key)
	wantStatus(t, rec, http.StatusBadRequest)
	if !strings.Contains(rec.Body.String(), "tracked_changes=accept") {
		t.Errorf("refusal = %s, want it to name tracked_changes=accept", rec.Body.String())
	}
	wantStatus(t, f.client.uploadWith(path, "Install.htm", topic, map[string]string{"tracked_changes": "accept"}, key), http.StatusCreated)
}
