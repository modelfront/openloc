package translationmemory_test

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"openloc/internal/testutil"
	"openloc/internal/translationmemory"
)

func wantImportsBusy(t *testing.T, resp *http.Response) {
	t.Helper()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusServiceUnavailable || !strings.Contains(string(body), `"imports_busy"`) {
		t.Errorf("upload with no room = %d %s, want 503 imports_busy", resp.StatusCode, body)
	}
}

// Waiting uploads take room: a tenant past its share is refused and leaves
// nothing behind, while another tenant's upload goes in until the disk's own
// room is used.
func TestIntegrationTMImportSpool_RefusesUploadsPastTheRoom(t *testing.T) {
	e := newXLIFFImportEnv(t)
	other, third := e.otherTenant(t, "OtherSpool"), e.otherTenant(t, "ThirdSpool")

	// Long enough that the form around the file adds little to its length.
	content := tmxUnits(50) + `</body></tmx>`
	size := int64(len(content))
	defer translationmemory.SetImportSpoolRoom(2*size+size/2, size+size/2)()
	releaseSlots := translationmemory.HoldImportSlots(longWait)
	defer releaseSlots()

	mine := e.startTMX(t, content)
	resp, _ := uploadTMX(t, e.router, e.tm, content, e.user, e.tenant)
	wantImportsBusy(t, resp)
	resp, theirs := uploadTMX(t, e.router, other.tm, content, other.user, other.tenant)
	wantAccepted(t, resp)
	resp, _ = uploadTMX(t, e.router, third.tm, content, third.user, third.tenant)
	wantImportsBusy(t, resp)

	if n := len(spoolFiles(t)); n != 2 {
		t.Errorf("spool files = %d, want the 2 waiting imports'", n)
	}
	imports, err := e.q.ListTMImports(context.Background(), e.tm)
	if err != nil {
		t.Fatal(err)
	}
	if len(imports) != 1 {
		t.Errorf("the refused upload left an import row: %d rows, want 1", len(imports))
	}
	releaseSlots()
	for _, id := range []int64{mine.ID, theirs.ID} {
		if done := waitImportDone(t, e.q, id); done.Status != "completed" {
			t.Errorf("import %d = %s, want completed", id, done.Status)
		}
	}
}

// Every way an upload ends gives its room back. The room fits one file, so an
// upload that kept it would have the next one refused.
func TestIntegrationTMImportSpool_GivesTheRoomBackOnEveryPath(t *testing.T) {
	e := newXLIFFImportEnv(t)
	good := tmxUnits(3) + `</body></tmx>`
	size := int64(len(good))
	defer translationmemory.SetImportSpoolRoom(size, size)()
	check := func(after string) {
		t.Helper()
		if done := waitImportDone(t, e.q, e.startTMX(t, good).ID); done.Status != "completed" {
			t.Errorf("import after %s = %s, want completed", after, done.Status)
		}
	}
	check("nothing")
	check("a completed import")

	resp, _ := uploadTMX(t, e.router, e.tm, "not xml at all <", e.user, e.tenant)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("a file that is not TMX = %d, want 400", resp.StatusCode)
	}
	check("a refused file")

	resp, _ = uploadImport(t, e.router, e.tm, "memory.tmx", good, map[string]string{"on_conflict": "sometimes"}, e.user, e.tenant)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("an unknown option = %d, want 400", resp.StatusCode)
	}
	check("a refused option")

	broken := e.startTMX(t, tmxUnits(1)+`<tu><tuv xml:lang="en"><seg>cut <<`)
	if done := waitImportDone(t, e.q, broken.ID); done.Status != "failed" {
		t.Fatalf("a broken file = %s, want failed", done.Status)
	}
	check("a failed import")
}

// No copy of the form is left when a request with a large upload ends, behind
// the app's middleware on a real server.
func TestIntegrationTMImportSpool_LeavesNoCopyOfTheForm(t *testing.T) {
	e := newXLIFFImportEnv(t)
	srv := httptest.NewServer(e.router)
	defer srv.Close()
	// Past the 32 MB a form keeps in memory.
	pad := strings.Repeat(" ", 34<<20)
	for _, c := range []struct {
		path, name, content string
		want                int
	}{
		{"import", "memory.tmx", tmxUnits(1) + `</body></tmx>` + pad, http.StatusAccepted},
		{"import/preview", "memory.xlf", xliffForTM + pad, http.StatusOK},
		{"import/sheet/preview", "memory.csv", "English,German\ncar,Auto\n" + strings.Repeat("\n", len(pad)), http.StatusOK},
	} {
		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		part, err := w.CreateFormFile("file", c.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(part, c.content); err != nil {
			t.Fatal(err)
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequest(http.MethodPost, fmt.Sprintf("%s/api/tms/%d/%s", srv.URL, e.tm, c.path), &buf)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", w.FormDataContentType())
		req.Header.Set("Authorization", testutil.AuthHeader(e.user, e.tenant))
		resp, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		if err := resp.Body.Close(); err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != c.want {
			t.Fatalf("%s = %d, want %d", c.path, resp.StatusCode, c.want)
		}
		if c.path == "import" {
			eventually(t, "the import ends", func() bool { return len(spoolFiles(t)) == 0 })
		}
		left, err := filepath.Glob(filepath.Join(os.TempDir(), "multipart-*"))
		if err != nil {
			t.Fatal(err)
		}
		if len(left) != 0 {
			t.Errorf("%s left the form's files behind: %v", c.path, left)
		}
	}
}
