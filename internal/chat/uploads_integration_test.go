package chat_test

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
)

func (f *chatFixture) upload(t *testing.T, user db.User, tenantID int64, name string, content []byte) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormFile("file", name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/api/chat/uploads", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req = req.WithContext(auth.WithClaims(req.Context(), &auth.Claims{TenantID: tenantID, UserID: user.ID, Role: "owner"}))
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)
	return rec
}

// An upload is usable only by its owner, in their tenant, until it expires.
func TestIntegrationChatUploadIsOwnerScoped(t *testing.T) {
	f := newChatFixture(t, nil)
	rec := f.upload(t, f.ownerA, f.tenantA.ID, "../../etc/terms.tbx", []byte("<martif/>"))
	if rec.Code != http.StatusCreated {
		t.Fatalf("upload: %d %s", rec.Code, rec.Body.String())
	}
	var env struct {
		Data struct {
			ID        string `json:"id"`
			Filename  string `json:"filename"`
			SizeBytes int64  `json:"size_bytes"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	if env.Data.Filename != "terms.tbx" || env.Data.SizeBytes != 9 {
		t.Errorf("upload view = %+v (path must be stripped)", env.Data)
	}
	id := pgtype.UUID{Bytes: uuid.MustParse(env.Data.ID), Valid: true}
	get := func(tenantID, userID int64) error {
		_, err := f.q.GetChatUpload(context.Background(), db.GetChatUploadParams{ID: id, TenantID: tenantID, UserID: userID})
		return err
	}

	if err := get(f.tenantA.ID, f.ownerA.ID); err != nil {
		t.Fatalf("owner cannot read their upload: %v", err)
	}
	colleague := testutil.SeedUserWithRole(t, f.q, f.tenantA.ID, "colleague@test.com", "pass", "owner")
	if err := get(f.tenantA.ID, colleague.ID); err == nil {
		t.Error("another user in the same tenant read the upload")
	}
	if err := get(f.tenantB.ID, f.ownerA.ID); err == nil {
		t.Error("the upload was readable under another tenant")
	}
	if _, err := f.pool.Exec(context.Background(), `UPDATE chat_uploads SET expires_at = now() - interval '1 minute'`); err != nil {
		t.Fatal(err)
	}
	if err := get(f.tenantA.ID, f.ownerA.ID); err == nil {
		t.Error("an expired upload was still readable")
	}

}

// A stored file whose row cannot be written is removed again: without a row
// the purge never learns its key, and the file would outlive its 24 hours.
func TestIntegrationChatUploadRemovesTheBlobWhenTheRowFails(t *testing.T) {
	f := newChatFixture(t, nil)
	ghost := db.User{ID: f.ownerA.ID + 1_000_000} // no such user: the insert breaks its foreign key
	rec := f.upload(t, ghost, f.tenantA.ID, "terms.tbx", []byte("<martif/>"))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("upload by a missing user: %d %s, want 500", rec.Code, rec.Body.String())
	}
	if n := f.store.Len(); n != 0 {
		t.Errorf("%d blob(s) left in storage after the row failed", n)
	}
}

// A vendor org has no import tools: its assistant uploads take a screenshot
// for an issue report, and nothing else.
func TestIntegrationChatVendorUploadsAreScreenshotsOnly(t *testing.T) {
	f := newChatFixture(t, nil)
	send := func(name string, content []byte) *httptest.ResponseRecorder {
		t.Helper()
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		fw, err := mw.CreateFormFile("file", name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fw.Write(content); err != nil {
			t.Fatal(err)
		}
		if err := mw.Close(); err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest("POST", "/api/chat/uploads", &buf)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		ctx := auth.WithVendorOrgForTest(req.Context(), auth.VendorOrg{VendorTenantID: f.tenantA.ID, ClientTenantID: f.tenantB.ID,
			AI: auth.VendorAIAccess{MCP: true, Assistant: true, Edits: true}})
		req = req.WithContext(auth.WithClaims(ctx, &auth.Claims{TenantID: f.tenantA.ID, UserID: f.ownerA.ID, Role: "admin"}))
		rec := httptest.NewRecorder()
		f.router.ServeHTTP(rec, req)
		return rec
	}
	if rec := send("terms.tbx", []byte("<martif/>")); rec.Code != http.StatusBadRequest {
		t.Errorf("a vendor uploading a term base = %d %s, want 400", rec.Code, rec.Body.String())
	}
	if rec := send("shot.png", testutil.PNG("shot")); rec.Code != http.StatusCreated {
		t.Errorf("a vendor uploading a screenshot = %d %s, want 201", rec.Code, rec.Body.String())
	}
	var n int
	if err := f.pool.QueryRow(context.Background(), `SELECT count(*) FROM chat_uploads WHERE tenant_id = $1`, f.tenantA.ID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Errorf("uploads stored = %d, want only the screenshot", n)
	}
}
