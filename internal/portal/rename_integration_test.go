package portal_test

import (
	"context"
	"net/http"
	"testing"

	"openloc/internal/portal"
	"openloc/internal/testutil"
)

// A user renames their own request; the project's history records it.
// Nobody else reaches it.
func TestIntegrationPortalRename(t *testing.T) {
	f := newFixture(t)
	f.enable(nil)
	rec := f.upload("Mine.", []string{"fr"}, 0)
	testutil.AssertStatus(t, rec, http.StatusCreated)
	created := decodeRequest(t, rec)
	id := created.ID
	// Named after its file until the user names it.
	if created.Renamed {
		t.Fatalf("a new request %q says it was renamed", created.Name)
	}

	rec = f.asReq("PATCH", path("/api/portal/requests/%d", id), map[string]any{"name": "  Contract FR  "})
	testutil.AssertStatus(t, rec, http.StatusOK)
	got := decodeRequest(t, rec)
	if got.Name != "Contract FR" {
		t.Fatalf("renamed = %q, want %q", got.Name, "Contract FR")
	}
	if !got.Renamed {
		t.Fatal("a request the user named should say it was renamed")
	}
	if n := f.count(`SELECT count(*) FROM projects WHERE id = $1 AND name = 'Contract FR'`, id); n != 1 {
		t.Fatal("the project keeps its old name")
	}
	if n := f.count(`SELECT count(*) FROM project_events WHERE project_id = $1 AND event_type = 'project.metadata_updated'`, id); n != 1 {
		t.Fatalf("%d rename events in the project's history, want 1", n)
	}

	for _, body := range []map[string]any{{"name": "   "}, {}} {
		testutil.AssertStatus(t, f.asReq("PATCH", path("/api/portal/requests/%d", id), body), http.StatusBadRequest)
	}

	for _, tc := range []struct {
		name string
		user int64
		role string
	}{
		{"another requester", f.req2, "requester"},
		{"a project manager", f.pm, "project_manager"},
		{"the owner", f.owner, "owner"},
		{"a requester of another org", f.otherReq, "requester"},
	} {
		if rec := f.as(tc.user, tc.role, "PATCH", path("/api/portal/requests/%d", id), map[string]any{"name": "Theirs"}); rec.Code != http.StatusNotFound {
			t.Errorf("%s: PATCH = %d, want 404", tc.name, rec.Code)
		}
	}
	if n := f.count(`SELECT count(*) FROM projects WHERE id = $1 AND name = 'Contract FR'`, id); n != 1 {
		t.Fatal("someone else renamed the request")
	}

	testutil.AssertStatus(t, f.asReq("DELETE", path("/api/portal/requests/%d", id), nil), http.StatusNoContent)
	testutil.AssertStatus(t, f.asReq("PATCH", path("/api/portal/requests/%d", id), map[string]any{"name": "Back"}), http.StatusNotFound)
}

// Files added to a request grow its automatic name; a name the user gave it
// stays when more files join.
func TestIntegrationPortalRenameSurvivesAddedFiles(t *testing.T) {
	f := newFixture(t)
	f.enable(nil)
	rec := f.upload("Mine.", []string{"fr"}, 0)
	testutil.AssertStatus(t, rec, http.StatusCreated)
	first := decodeRequest(t, rec)

	rec = f.addFiles(f.req, "requester", first.ID, txt("more.txt", "More words."))
	testutil.AssertStatus(t, rec, http.StatusCreated)
	if got, want := decodeRequest(t, rec).Name, first.Name+", more.txt"; got != want {
		t.Fatalf("name after added files = %q, want %q", got, want)
	}

	testutil.AssertStatus(t, f.asReq("PATCH", path("/api/portal/requests/%d", first.ID), map[string]any{"name": "Contract"}), http.StatusOK)
	rec = f.addFiles(f.req, "requester", first.ID, txt("last.txt", "Last words."))
	testutil.AssertStatus(t, rec, http.StatusCreated)
	if got := decodeRequest(t, rec).Name; got != "Contract" {
		t.Fatalf("name after a rename and added files = %q, want %q", got, "Contract")
	}
}

// A file left out of a new request is left out of its name too, so the name
// stays automatic and grows with the files added later.
func TestIntegrationPortalNameSkipsLeftOutFiles(t *testing.T) {
	f := newFixture(t)
	f.enable(nil)
	svc := portal.NewService(f.q, f.pool, nil)
	ing := pickyIngester{refuse: map[string]bool{"b.txt": true}, rows: f.q}
	req, err := svc.Create(context.Background(), ing, f.tenant, f.req, portal.CreateInput{Source: "en", Targets: []string{"fr"}, Files: []portal.InFile{
		bytesFile("a.txt", []byte("One.")), bytesFile("b.txt", []byte("Broken.")), bytesFile("c.txt", []byte("Three.")),
	}})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if req.Name != "a.txt, c.txt" {
		t.Fatalf("name = %q, want %q (the stored files only)", req.Name, "a.txt, c.txt")
	}
	req, err = svc.AddFiles(context.Background(), ing, f.tenant, f.req, req.ID, []portal.InFile{bytesFile("d.txt", []byte("Four."))})
	if err != nil {
		t.Fatalf("AddFiles: %v", err)
	}
	if req.Name != "a.txt, c.txt, d.txt" {
		t.Fatalf("name after an added file = %q, want %q", req.Name, "a.txt, c.txt, d.txt")
	}
}

// A draft says whether it was renamed, as a sent request does.
func TestIntegrationPortalRenameDraft(t *testing.T) {
	f := newFixture(t)
	f.enable(nil)
	d := decodeRequest(t, f.draft(txt("a.txt", "First file."), txt("b.txt", "Second file.")))
	if d.Renamed {
		t.Fatalf("a new draft %q says it was renamed", d.Name)
	}
	rec := f.asReq("PATCH", path("/api/portal/requests/%d", d.ID), map[string]any{"name": "Contract"})
	testutil.AssertStatus(t, rec, http.StatusOK)
	if got := decodeRequest(t, rec); !got.Renamed {
		t.Fatalf("draft %q after a rename says renamed = false", got.Name)
	}
	if got := decodeRequest(t, f.asReq("GET", "/api/portal/draft", nil)); !got.Renamed {
		t.Fatal("the draft read back should say it was renamed")
	}
}
