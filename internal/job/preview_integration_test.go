package job_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/file"
	"openloc/internal/preview/previewtest"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

type previewDoc struct {
	Kind string `json:"kind"`
	HTML string `json:"html"`
}

// uploadForPreview uploads content and returns the fr job and its segments'
// ids by source text.
func uploadForPreview(t *testing.T, router http.Handler, pool *pgxpool.Pool, q db.Querier, project db.Project, userID int64, name string, content []byte) (db.Job, map[string]int64) {
	t.Helper()
	ctx := context.Background()
	rec := testutil.DoMultipartUpload(t, router, fmt.Sprintf("/api/projects/%d/files", project.ID), name, content, nil, userID, project.TenantID, "")
	testutil.AssertStatus(t, rec, http.StatusCreated)
	var up struct {
		Data struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &up)
	job, err := q.GetJobByFileAndLang(ctx, db.GetJobByFileAndLangParams{FileID: up.Data.ID, TargetLanguage: "fr"})
	if err != nil {
		t.Fatal(err)
	}
	rows, err := pool.Query(ctx, `SELECT id, source_text FROM segments WHERE file_id = $1`, up.Data.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	ids := map[string]int64{}
	for rows.Next() {
		var id int64
		var text string
		if err := rows.Scan(&id, &text); err != nil {
			t.Fatal(err)
		}
		ids[text] = id
	}
	return job, ids
}

func getPreview(t *testing.T, router http.Handler, path string, userID, tenantID int64, role string) (int, previewDoc, http.Header) {
	t.Helper()
	rec := testutil.DoRequestWithRole(t, router, "GET", path, nil, userID, tenantID, role)
	var resp struct {
		Data previewDoc `json:"data"`
	}
	if rec.Code == http.StatusOK {
		testutil.DecodeJSON(t, rec, &resp)
	}
	return rec.Code, resp.Data, rec.Header()
}

// The preview shows the job's current text in the file's own layout: a
// draft translation in its segment's place, the source where there is none,
// and only the source on the source side.
func TestIntegrationJobPreview_HTMLShowsDraftsInPlace(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	router := apptest.NewTestRouterWithStorage(pool, nil, file.NewMemoryStore())
	tenant := testutil.SeedTenant(t, q, "PreviewCorp")
	owner := testutil.SeedUser(t, q, tenant.ID, "preview-owner@test.com", "pass123")
	project := testutil.SeedProject(t, q, tenant.ID, "PreviewProject", "en", []string{"fr"})

	job, ids := uploadForPreview(t, router, pool, q, project, owner.ID,
		"page.html", []byte(`<html><body><h1>Welcome</h1><p>Read the guide.</p></body></html>`))
	if ids["Welcome"] == 0 || ids["Read the guide."] == 0 {
		t.Fatalf("segments = %v", ids)
	}
	if _, err := pool.Exec(ctx, `UPDATE translations SET active_text = 'Bienvenue', status = 'needs_review'
		WHERE segment_id = $1 AND target_language = 'fr'`, ids["Welcome"]); err != nil {
		t.Fatal(err)
	}

	path := fmt.Sprintf("/api/jobs/%d/preview", job.ID)
	code, doc, hdr := getPreview(t, router, path, owner.ID, tenant.ID, "owner")
	if code != http.StatusOK || doc.Kind != "html" {
		t.Fatalf("preview: %d %+v", code, doc)
	}
	texts := previewtest.Texts(doc.HTML)
	if texts[ids["Welcome"]] != "Bienvenue" || texts[ids["Read the guide."]] != "Read the guide." {
		t.Errorf("target ranges = %v", texts)
	}
	if !strings.Contains(previewtest.Strip(doc.HTML), "<h1>Bienvenue</h1>") {
		t.Errorf("draft not in its heading:\n%s", doc.HTML)
	}
	for k, want := range map[string]string{
		"X-Content-Type-Options":  "nosniff",
		"Content-Security-Policy": "default-src 'none'; sandbox",
		"Cache-Control":           "private, no-store",
	} {
		if got := hdr.Get(k); got != want {
			t.Errorf("header %s = %q, want %q", k, got, want)
		}
	}

	_, src, _ := getPreview(t, router, path+"?side=source", owner.ID, tenant.ID, "owner")
	if got := previewtest.Texts(src.HTML)[ids["Welcome"]]; got != "Welcome" {
		t.Errorf("source side shows %q", got)
	}

	if code, _, _ := getPreview(t, router, path+"?side=both", owner.ID, tenant.ID, "owner"); code != http.StatusBadRequest {
		t.Errorf("bad side: %d, want 400", code)
	}
}

// Another tenant cannot read a job's document through the preview, and a
// linguist reads it only once the job is assigned to them.
func TestIntegrationJobPreview_Access(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouterWithStorage(pool, nil, file.NewMemoryStore())
	tenant := testutil.SeedTenant(t, q, "PreviewAccessCorp")
	owner := testutil.SeedUser(t, q, tenant.ID, "preview-access@test.com", "pass123")
	project := testutil.SeedProject(t, q, tenant.ID, "PreviewAccess", "en", []string{"fr"})
	job, _ := uploadForPreview(t, router, pool, q, project, owner.ID, "notes.txt", []byte("Private note.\n"))
	path := fmt.Sprintf("/api/jobs/%d/preview", job.ID)

	other := testutil.SeedTenant(t, q, "PreviewOtherCorp")
	outsider := testutil.SeedUser(t, q, other.ID, "preview-outsider@test.com", "pass123")
	if code, _, _ := getPreview(t, router, path, outsider.ID, other.ID, "owner"); code != http.StatusNotFound {
		t.Errorf("other tenant: %d, want 404", code)
	}

	linguist := testutil.SeedUserWithRole(t, q, tenant.ID, "preview-ling@test.com", "pass123", "linguist")
	if code, _, _ := getPreview(t, router, path, linguist.ID, tenant.ID, "linguist"); code != http.StatusForbidden {
		t.Errorf("unassigned linguist: %d, want 403", code)
	}
	testutil.SeedJobStep(t, q, project.SettingsProfileID, job.ID, &linguist.ID)
	if code, doc, _ := getPreview(t, router, path, linguist.ID, tenant.ID, "linguist"); code != http.StatusOK || doc.Kind != "html" {
		t.Errorf("assigned linguist: %d %+v", code, doc)
	}
}

func TestIntegrationJobPreview_FormatWithoutLayout(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouterWithStorage(pool, nil, file.NewMemoryStore())
	tenant := testutil.SeedTenant(t, q, "PreviewJSONCorp")
	owner := testutil.SeedUser(t, q, tenant.ID, "preview-json@test.com", "pass123")
	project := testutil.SeedProject(t, q, tenant.ID, "PreviewJSON", "en", []string{"fr"})
	job, _ := uploadForPreview(t, router, pool, q, project, owner.ID, "app.json", []byte(`{"greeting":"Hello there"}`))
	code, doc, _ := getPreview(t, router, fmt.Sprintf("/api/jobs/%d/preview", job.ID), owner.ID, tenant.ID, "owner")
	if code != http.StatusOK || doc.Kind != "unavailable" || doc.HTML != "" {
		t.Fatalf("json preview: %d %+v", code, doc)
	}
}

// A file whose original is no longer in storage cannot be rendered: the
// preview says so instead of failing.
func TestIntegrationJobPreview_MissingOriginal(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouterWithStorage(pool, nil, file.NewMemoryStore())
	tenant := testutil.SeedTenant(t, q, "PreviewMissingCorp")
	owner := testutil.SeedUser(t, q, tenant.ID, "preview-missing@test.com", "pass123")
	project := testutil.SeedProject(t, q, tenant.ID, "PreviewMissing", "en", []string{"fr"})
	job, _ := uploadForPreview(t, router, pool, q, project, owner.ID, "notes.txt", []byte("A note.\n"))
	if _, err := pool.Exec(context.Background(), `UPDATE files SET storage_path = 'gone/notes.txt' WHERE id = $1`, job.FileID); err != nil {
		t.Fatal(err)
	}
	rec := testutil.DoRequest(t, router, "GET", fmt.Sprintf("/api/jobs/%d/preview", job.ID), nil, owner.ID, tenant.ID)
	testutil.AssertStatus(t, rec, http.StatusOK)
	var resp struct {
		Data struct {
			Kind   string `json:"kind"`
			Reason string `json:"reason"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &resp)
	if resp.Data.Kind != "unavailable" || resp.Data.Reason == "" {
		t.Fatalf("preview of a file with no stored original = %+v, want unavailable with a reason", resp.Data)
	}
}
