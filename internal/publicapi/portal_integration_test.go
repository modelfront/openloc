package publicapi_test

import (
	"fmt"
	"net/http"
	"testing"

	"openloc/internal/testutil"
)

// A customer's key walks the portal's API: config, setups, a text
// translated on the spot, the list, a request of two files, a download,
// Download all and a rename, each answer checked against the spec.
func TestIntegrationV1_Portal(t *testing.T) {
	q, router, cleanup := newRouter(t)
	defer cleanup()
	f := newFixture(t, q, router, "Portal")
	c := f.client
	key := func() string { return f.key(t, "customer") }

	wantStatus(t, c.do(http.MethodGet, "/api/v1/portal/config", nil, key()), http.StatusOK)
	wantStatus(t, c.do(http.MethodGet, "/api/v1/portal/setups", nil, key()), http.StatusOK)

	rec := c.do(http.MethodPost, "/api/v1/portal/translate",
		map[string]any{"text": "Hello.", "source": "en", "targets": []string{"de"}}, key())
	wantStatus(t, rec, http.StatusOK)

	// Files sent together are one request, with one entry per file.
	body, contentType := testutil.MultipartFilesBody(t, []testutil.UploadFile{
		{Name: "hello.txt", Content: []byte("Hello.")}, {Name: "bye.txt", Content: []byte("Bye.")},
	}, map[string]string{"source": "en", "targets": "de"})
	rec = c.send(http.MethodPost, "/api/v1/portal/requests", body.Bytes(), contentType, key())
	wantStatus(t, rec, http.StatusCreated)
	created := testutil.DecodeData[struct {
		ID    int64 `json:"id"`
		Files []struct {
			Name string `json:"name"`
		} `json:"files"`
	}](t, rec)
	if len(created.Files) != 2 || created.Files[0].Name != "hello.txt" || created.Files[1].Name != "bye.txt" {
		t.Fatalf("files = %+v, want hello.txt and bye.txt in one request", created.Files)
	}
	rec = c.do(http.MethodGet, "/api/v1/portal/requests", nil, key())
	wantStatus(t, rec, http.StatusOK)
	if got := testutil.DecodeData[[]struct {
		ID int64 `json:"id"`
	}](t, rec); len(got) != 1 || got[0].ID != created.ID {
		t.Fatalf("requests = %+v, want the new one", got)
	}

	// More files join the request; files sent with no targets wait as a
	// draft, which is read back and then sent.
	more, moreType := testutil.MultipartFilesBody(t, []testutil.UploadFile{{Name: "more.txt", Content: []byte("More.")}}, nil)
	wantStatus(t, c.send(http.MethodPost, fmt.Sprintf("/api/v1/portal/requests/%d/files", created.ID), more.Bytes(), moreType, key()), http.StatusCreated)
	waiting, waitingType := testutil.MultipartFilesBody(t, []testutil.UploadFile{{Name: "later.txt", Content: []byte("Later.")}},
		map[string]string{"source": "en", "draft": "true"})
	rec = c.send(http.MethodPost, "/api/v1/portal/requests", waiting.Bytes(), waitingType, key())
	wantStatus(t, rec, http.StatusCreated)
	draft := testutil.DecodeData[struct {
		ID     int64  `json:"id"`
		Status string `json:"status"`
	}](t, rec)
	rec = c.do(http.MethodGet, "/api/v1/portal/draft", nil, key())
	wantStatus(t, rec, http.StatusOK)
	if got := testutil.DecodeData[struct {
		ID int64 `json:"id"`
	}](t, rec); draft.Status != "draft" || got.ID != draft.ID {
		t.Fatalf("draft = %+v, read back as %d", draft, got.ID)
	}
	wantStatus(t, c.do(http.MethodPost, fmt.Sprintf("/api/v1/portal/requests/%d/send", draft.ID),
		map[string]any{"source": "en", "targets": []string{"de"}}, key()), http.StatusOK)

	// A finished file request of the customer.
	id := f.portalRequest(t, "customer")
	wantStatus(t, c.do(http.MethodGet, fmt.Sprintf("/api/v1/portal/requests/%d", id), nil, key()), http.StatusOK)
	wantStatus(t, c.do(http.MethodGet, fmt.Sprintf("/api/v1/portal/requests/%d/download", id), nil, key()), http.StatusOK)
	wantStatus(t, c.do(http.MethodGet, fmt.Sprintf("/api/v1/portal/requests/archive?ids=%d", id), nil, key()), http.StatusOK)

	rec = c.do(http.MethodPatch, fmt.Sprintf("/api/v1/portal/requests/%d", id), map[string]any{"name": "Renamed"}, key())
	wantStatus(t, rec, http.StatusOK)
	if got := testutil.DecodeData[struct {
		Name string `json:"name"`
	}](t, rec); got.Name != "Renamed" {
		t.Fatalf("name = %q, want Renamed", got.Name)
	}

	// Deleting it takes it out of the list and the request answers 404.
	wantStatus(t, c.do(http.MethodDelete, fmt.Sprintf("/api/v1/portal/requests/%d", id), nil, key()), http.StatusNoContent)
	wantStatus(t, c.do(http.MethodGet, fmt.Sprintf("/api/v1/portal/requests/%d", id), nil, key()), http.StatusNotFound)
}
