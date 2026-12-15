package pipeline_test

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"openloc/internal/auth"
	"openloc/internal/pipeline"
	"openloc/internal/testutil"
)

// One tenant holding its share of the archive slots gets a 503, while another
// tenant's batch download still gets a slot.
func TestIntegration_ProjectDownload_TenantShareLeavesASlotForOthers(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	a := setupDownloadFixture(t, q, "sharea", "one.txt", "two.txt")
	b := setupDownloadFixture(t, q, "shareb", "one.txt", "two.txt")
	pipeline.SetDownloadSlotWaitForTest(t, 50*time.Millisecond)
	pipeline.HoldTenantDownloadSlotsForTest(t, a.TenantID, pipeline.DownloadSlotsForTest()-1)

	w := postDownload(t, q, pool, stubStorage{byPath: a.Contents}, a, a.TenantID, map[string]any{"format": "original", "file_ids": a.fileIDs()})
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("tenant at its share: got %d %s, want 503", w.Code, w.Body.String())
	}
	w = postDownload(t, q, pool, stubStorage{byPath: b.Contents}, b, b.TenantID, map[string]any{"format": "original", "file_ids": b.fileIDs()})
	if w.Code != http.StatusOK {
		t.Fatalf("another tenant: got %d %s, want 200", w.Code, w.Body.String())
	}
}

// The send deadline ends with the download: a later request on the same
// kept-alive connection, sent after the deadline has passed, still gets its
// answer.
func TestIntegration_ProjectDownload_SendDeadlineEndsWithTheResponse(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	fx := setupDownloadFixture(t, q, "keepalive", "one.txt", "two.txt")
	const deadline = 50 * time.Millisecond
	pipeline.SetSendDeadlineForTest(t, deadline)

	h := pipeline.NewHandler(q, pipeline.NewService(q, pipeline.NewPgxTxRunner(pool), stubStorage{byPath: fx.Contents}))
	r := chi.NewRouter()
	r.Post("/projects/{projectID}/download", func(w http.ResponseWriter, req *http.Request) {
		req = req.WithContext(auth.WithClaims(req.Context(), &auth.Claims{TenantID: fx.TenantID, UserID: fx.UserID, Role: "owner"}))
		h.HandleProjectDownload(w, req)
	})
	r.Get("/ping", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("pong")) })
	srv := httptest.NewServer(r)
	defer srv.Close()
	client := srv.Client()

	body, _ := json.Marshal(map[string]any{"format": "original", "file_ids": fx.fileIDs()})
	resp, err := client.Post(fmt.Sprintf("%s/projects/%d/download", srv.URL, fx.ProjectID), "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(io.Discard, resp.Body); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("download: status %d, want 200", resp.StatusCode)
	}

	// The connection sits idle past the download's send deadline.
	time.Sleep(2 * deadline)
	reused := false
	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/ping", nil)
	req = req.WithContext(httptrace.WithClientTrace(req.Context(), &httptrace.ClientTrace{
		GotConn: func(info httptrace.GotConnInfo) { reused = info.Reused },
	}))
	resp, err = client.Do(req)
	if err != nil {
		t.Fatalf("next request on the connection: %v", err)
	}
	defer resp.Body.Close()
	got, err := io.ReadAll(resp.Body)
	if err != nil || string(got) != "pong" {
		t.Fatalf("next response: %q, %v; want pong", got, err)
	}
	if !reused {
		t.Fatal("the next request did not reuse the download's connection")
	}
}

// A client that stops reading a finished archive loses the connection when
// the send deadline passes, and its slot frees up.
func TestIntegration_ProjectDownload_StalledReaderFreesItsSlot(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	fx := setupDownloadFixture(t, q, "stall", "one.bin", "two.bin", "three.bin")
	// Random bytes do not compress, so the archive outgrows the socket buffers
	// and the send blocks on a reader that does not read.
	for path := range fx.Contents {
		data := make([]byte, 16<<20)
		if _, err := rand.Read(data); err != nil {
			t.Fatal(err)
		}
		fx.Contents[path] = data
	}
	pipeline.SetSendDeadlineForTest(t, 300*time.Millisecond)

	h := pipeline.NewHandler(q, pipeline.NewService(q, pipeline.NewPgxTxRunner(pool), stubStorage{byPath: fx.Contents}))
	r := chi.NewRouter()
	r.Post("/projects/{projectID}/download", func(w http.ResponseWriter, req *http.Request) {
		req = req.WithContext(auth.WithClaims(req.Context(), &auth.Claims{TenantID: fx.TenantID, UserID: fx.UserID, Role: "owner"}))
		h.HandleProjectDownload(w, req)
	})
	srv := httptest.NewServer(r)
	defer srv.Close()

	body, _ := json.Marshal(map[string]any{"format": "original", "file_ids": fx.fileIDs()})
	resp, err := http.Post(fmt.Sprintf("%s/projects/%d/download", srv.URL, fx.ProjectID), "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d, want 200", resp.StatusCode)
	}
	// The body is not read: the send is stuck and holds its slot.
	if pipeline.DownloadSlotsFreeForTest(10 * time.Millisecond) {
		t.Fatal("every slot is free while an archive is being sent")
	}
	if !pipeline.DownloadSlotsFreeForTest(5 * time.Second) {
		t.Fatal("the stalled send still holds its slot after the send deadline")
	}
}
