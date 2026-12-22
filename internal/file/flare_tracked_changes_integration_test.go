package file_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"openloc/internal/testutil"
)

// A Flare file with tracked changes is read as if every change were
// accepted, and only when the uploader agrees: without tracked_changes=accept
// it is refused and nothing is stored. The upload dialog learns both the
// format and the tracked changes from the inspect step.
func TestIntegrationFlare_TrackedChanges(t *testing.T) {
	f := newSnapshotFixture(t, "FlareChanges")
	project := testutil.SeedProject(t, f.q, f.tenant.ID, "Pump help", "en", []string{"fr"})
	changed := flareFixture(t, "tracked-changes.htm")

	inspect := func(name, content string) (int, map[string]any) {
		rec := testutil.DoMultipartUpload(t, f.router, fmt.Sprintf("/api/projects/%d/files/inspect", project.ID), name, []byte(content),
			nil, f.owner.ID, f.tenant.ID, "")
		var body struct {
			Data map[string]any `json:"data"`
		}
		if rec.Code == http.StatusOK {
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
		}
		return rec.Code, body.Data
	}
	for _, tc := range []struct {
		name, content, format string
		changes               bool
	}{
		{"Install.htm", changed, "flare", true},
		{"Printer.htm", flareFixture(t, "topic.htm"), "flare", false},
		{"Warning.flsnp", flareFixture(t, "warning.flsnp"), "flare", false},
		{"Hours.htm", `<html><body><p MadCap:changes="1">Open</p></body></html>`, "html", false},
	} {
		code, got := inspect(tc.name, tc.content)
		if want := map[string]any{"format": tc.format, "tracked_changes": tc.changes}; code != http.StatusOK || !reflect.DeepEqual(got, want) {
			t.Errorf("inspect %s = %d %v, want %v", tc.name, code, got, want)
		}
	}
	if code, _ := inspect("notes.txt", "Hello\n"); code != http.StatusBadRequest {
		t.Errorf("inspect a text file = %d, want 400", code)
	}

	upload := func(fields map[string]string) (int, string) {
		rec := testutil.DoMultipartUpload(t, f.router, fmt.Sprintf("/api/projects/%d/files", project.ID), "Install.htm", []byte(changed),
			fields, f.owner.ID, f.tenant.ID, "")
		return rec.Code, rec.Body.String()
	}
	code, body := upload(nil)
	if code != http.StatusBadRequest || !strings.Contains(body, "tracked changes") || !strings.Contains(body, "tracked_changes=accept") {
		t.Errorf("a topic with tracked changes = %d %s, want 400 naming tracked_changes=accept", code, body)
	}
	if code, _ := upload(map[string]string{"tracked_changes": "reject"}); code != http.StatusBadRequest {
		t.Errorf("tracked_changes=reject = %d, want 400", code)
	}
	var stored int
	if err := f.pool.QueryRow(context.Background(), `SELECT count(*) FROM files WHERE project_id = $1`, project.ID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != 0 {
		t.Fatalf("refused uploads stored %d files", stored)
	}

	rec := testutil.DoMultipartUpload(t, f.router, fmt.Sprintf("/api/projects/%d/files", project.ID), "Install.htm", []byte(changed),
		map[string]string{"tracked_changes": "accept"}, f.owner.ID, f.tenant.ID, "")
	if rec.Code != http.StatusCreated {
		t.Fatalf("tracked_changes=accept = %d %s, want 201", rec.Code, rec.Body.String())
	}
	fileID := uploadID(t, rec)
	if got, want := f.sources(t, fileID), []string{"Installing the pump", "Turn off the main power.", "Wear gloves.", "Open the cover."}; !reflect.DeepEqual(got, want) {
		t.Errorf("segments = %q, want the accepted text %q", got, want)
	}
	out := f.exportRich(t, fileID)
	for _, gone := range []string{"MadCap:change", "Call the office", " first"} {
		if strings.Contains(out, gone) {
			t.Errorf("export still has %q\n%s", gone, out)
		}
	}
}
