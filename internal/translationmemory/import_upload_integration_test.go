package translationmemory_test

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"openloc/internal/testutil"
	"openloc/internal/translationmemory"
)

// importBody is an import form with the file and then the given field.
func importBody(t *testing.T, content, field, value string) (body []byte, contentType string) {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	part, err := w.CreateFormFile("file", "memory.tmx")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(part, content); err != nil {
		t.Fatal(err)
	}
	if err := w.WriteField(field, value); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes(), w.FormDataContentType()
}

// importRequest is a POST of body to the server's import route; length -1 sends
// no Content-Length.
func (e xliffImportEnv) importRequest(ctx context.Context, t *testing.T, srv *httptest.Server, body io.Reader, contentType string, length int64) *http.Request {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf("%s/api/tms/%d/import", srv.URL, e.tm), body)
	if err != nil {
		t.Fatal(err)
	}
	req.ContentLength = length
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Authorization", testutil.AuthHeader(e.user, e.tenant))
	return req
}

// rawUpload opens a connection and sends the head of an import upload on it. The
// client reads no answer before the test calls readAnswer. Length -1 sends no
// Content-Length: the body is then in chunks.
func (e xliffImportEnv) rawUpload(t *testing.T, srv *httptest.Server, contentType string, length int) (body io.Writer, readAnswer func() *http.Response) {
	t.Helper()
	conn, err := net.Dial("tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	if err := conn.SetDeadline(time.Now().Add(20 * time.Second)); err != nil {
		t.Fatal(err)
	}
	size := fmt.Sprintf("Content-Length: %d", length)
	body = conn
	if length == -1 {
		size, body = "Transfer-Encoding: chunked", httputil.NewChunkedWriter(conn)
	}
	req := e.importRequest(t.Context(), t, srv, nil, contentType, 0)
	if _, err := fmt.Fprintf(conn, "POST %s HTTP/1.1\r\nHost: test\r\nContent-Type: %s\r\nAuthorization: %s\r\n%s\r\n\r\n",
		req.URL.Path, contentType, req.Header.Get("Authorization"), size); err != nil {
		t.Fatal(err)
	}
	return body, func() *http.Response {
		t.Helper()
		if length == -1 {
			if _, err := io.WriteString(conn, "0\r\n\r\n"); err != nil {
				t.Fatalf("ending the upload: %v", err)
			}
		}
		resp, err := http.ReadResponse(bufio.NewReader(conn), req)
		if err != nil {
			t.Fatalf("no answer to the upload: %v", err)
		}
		t.Cleanup(func() { resp.Body.Close() })
		return resp
	}
}

// sendRefused sends all but the last MB of an upload, and that one only after
// net/http would have closed a connection it stopped reading.
func sendRefused(t *testing.T, to io.Writer, body []byte) {
	t.Helper()
	last := len(body) - 1<<20
	if _, err := to.Write(body[:last]); err != nil {
		t.Fatalf("sending the refused upload: %v", err)
	}
	time.Sleep(time.Second)
	if _, err := to.Write(body[last:]); err != nil {
		t.Fatalf("sending the end of the refused upload: %v", err)
	}
}

func wantBadUpload(t *testing.T, resp *http.Response, says string) {
	t.Helper()
	answer, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(answer), says) {
		t.Errorf("answer = %d %s, want 400 with %q", resp.StatusCode, answer, says)
	}
}

func (e xliffImportEnv) sendUnsized(t *testing.T, srv *httptest.Server, content string) *http.Response {
	t.Helper()
	body, contentType := importBody(t, content, "on_conflict", "newest")
	resp, err := srv.Client().Do(e.importRequest(t.Context(), t, srv, bytes.NewReader(body), contentType, -1))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}

// An upload holds its whole room while it still arrives, and is on disk once.
// A client that leaves half way gives the room and the file back.
func TestIntegrationTMImportUpload_CountsWhileItArrives(t *testing.T) {
	e := newXLIFFImportEnv(t)
	other := e.otherTenant(t, "OtherUploader")
	srv := httptest.NewServer(e.router)
	defer srv.Close()
	content := tmxUnits(50) + `</body></tmx>`
	// Past the 32 MB a parsed form keeps in memory.
	body, contentType := importBody(t, content+strings.Repeat(" ", 40<<20), "on_conflict", "newest")
	size := int64(len(body))
	defer translationmemory.SetImportSpoolRoom(size, size)()

	ctx, leave := context.WithCancel(t.Context())
	defer leave()
	reader, writer := io.Pipe()
	defer writer.Close()
	ended := make(chan struct{})
	req := e.importRequest(ctx, t, srv, reader, contentType, size)
	go func() {
		defer close(ended)
		if resp, err := srv.Client().Do(req); err == nil {
			resp.Body.Close()
		}
	}()
	sent := 36 << 20
	if _, err := writer.Write(body[:sent]); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the sent part is in the spool", func() bool {
		files := spoolFiles(t)
		if len(files) != 1 {
			return false
		}
		info, err := os.Stat(files[0])
		return err == nil && info.Size() > int64(sent)-1<<20
	})
	copies, err := filepath.Glob(filepath.Join(os.TempDir(), "multipart-*"))
	if err != nil {
		t.Fatal(err)
	}
	if len(copies) != 0 {
		t.Errorf("the arriving upload is on disk a second time: %v", copies)
	}
	resp, _ := uploadTMX(t, e.router, other.tm, content, other.user, other.tenant)
	wantImportsBusy(t, resp)

	leave()
	writer.CloseWithError(context.Canceled) // the client still waits for more of its body
	<-ended
	eventually(t, "the file of the client that left is removed", func() bool { return len(spoolFiles(t)) == 0 })
	resp, theirs := uploadTMX(t, e.router, other.tm, content, other.user, other.tenant)
	wantAccepted(t, resp)
	if done := waitImportDone(t, e.q, theirs.ID); done.Status != "completed" {
		t.Errorf("the next import = %s, want completed", done.Status)
	}
}

// A refused upload is read to its end and never stored, so a client that reads
// the answer only once it has sent everything gets it, and not a reset
// connection.
func TestIntegrationTMImportUpload_RefusalReachesTheClient(t *testing.T) {
	e := newXLIFFImportEnv(t)
	other := e.otherTenant(t, "OtherUploader")
	srv := httptest.NewServer(e.router)
	t.Cleanup(srv.Close) // after the connections, or it would wait for them
	content := tmxUnits(50) + `</body></tmx>`
	defer translationmemory.SetImportSpoolRoom(int64(len(content)), int64(len(content)))()
	releaseSlots := translationmemory.HoldImportSlots(longWait)
	defer releaseSlots()
	first := e.startTMX(t, content)

	body, contentType := importBody(t, content+strings.Repeat(" ", 24<<20), "on_conflict", "newest")
	refused, readAnswer := other.rawUpload(t, srv, contentType, len(body))
	sendRefused(t, refused, body)
	if n := len(spoolFiles(t)); n != 1 {
		t.Errorf("spool files = %d, want only the waiting import's", n)
	}
	wantImportsBusy(t, readAnswer())

	// A refused client that stops sending is not waited for.
	defer translationmemory.SetUploadPace(64<<10, 500*time.Millisecond)()
	stalled, readAnswer := other.rawUpload(t, srv, contentType, len(body))
	if _, err := stalled.Write(body[:1<<10]); err != nil {
		t.Fatal(err)
	}
	wantImportsBusy(t, readAnswer())
	releaseSlots()
	waitImportDone(t, e.q, first.ID)
}

// A file larger than all of the room is imported when nothing else holds any.
func TestIntegrationTMImportUpload_LargerThanTheRoomRunsAlone(t *testing.T) {
	e := newXLIFFImportEnv(t)
	defer translationmemory.SetImportSpoolRoom(1000, 500)()
	content := tmxUnits(50) + `</body></tmx>`
	if len(content) <= 1000 {
		t.Fatalf("the file has %d bytes, want more than the room", len(content))
	}
	if done := waitImportDone(t, e.q, e.startTMX(t, content).ID); done.Status != "completed" || done.Imported != 50 {
		t.Errorf("import = %s with %d imported, want completed with 50", done.Status, done.Imported)
	}
}

// A file larger than one file's part of the room leaves the rest to other
// tenants, and starts beside what they hold there.
func TestIntegrationTMImportUpload_LargeAndSmallFilesGoTogether(t *testing.T) {
	large, small := tmxUnits(50)+`</body></tmx>`+strings.Repeat(" ", 40<<10), tmxUnits(3)+`</body></tmx>`
	for name, largeFirst := range map[string]bool{"a small file beside a large one": true, "a large file beside a small one": false} {
		t.Run(name, func(t *testing.T) {
			e := newXLIFFImportEnv(t)
			other := e.otherTenant(t, "OtherUploader")
			defer translationmemory.SetImportSpoolRoom(20<<10, 20<<10)()
			translationmemory.SetMaxFileRoom(12 << 10)
			releaseSlots := translationmemory.HoldImportSlots(longWait)
			defer releaseSlots()
			if largeFirst {
				e.startTMX(t, large)
				other.startTMX(t, small)
			} else {
				other.startTMX(t, small)
				e.startTMX(t, large)
			}
			releaseSlots()
			endImports(t, e)
			endImports(t, other)
		})
	}
}

// A client that stops sending loses its connection, and its room and place go
// to the next upload. One that keeps its pace may take longer than one step.
func TestIntegrationTMImportUpload_StalledClientGivesTheRoomBack(t *testing.T) {
	e := newXLIFFImportEnv(t)
	srv := httptest.NewServer(e.router)
	t.Cleanup(srv.Close) // after the connections, or it would wait for them
	content := tmxUnits(50) + `</body></tmx>`
	body, contentType := importBody(t, content+strings.Repeat(" ", 1<<20), "on_conflict", "newest")
	size := int64(len(body))
	defer translationmemory.SetImportSpoolRoom(size, size)()
	defer translationmemory.SetUploadPace(64<<10, 500*time.Millisecond)()

	stalled, readAnswer := e.rawUpload(t, srv, contentType, len(body))
	if _, err := stalled.Write(body[:size/2]); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the upload arrives", func() bool { return len(spoolFiles(t)) == 1 })
	eventually(t, "the stalled upload's file is removed", func() bool { return len(spoolFiles(t)) == 0 })
	wantBadUpload(t, readAnswer(), "too slow")

	steady, readAnswer := e.rawUpload(t, srv, contentType, len(body))
	const pieces = 10
	for i := range int64(pieces) {
		if _, err := steady.Write(body[size*i/pieces : size*(i+1)/pieces]); err != nil {
			t.Fatalf("a steady upload was cut off: %v", err)
		}
		time.Sleep(100 * time.Millisecond)
	}
	wantAccepted(t, readAnswer())
	endImports(t, e)
}

// The time to send an upload ends with its last byte, also when that byte
// completes a step: the work after it may take longer.
func TestIntegrationTMImportUpload_WorkAfterTheUploadIsNotCutOff(t *testing.T) {
	e := newXLIFFImportEnv(t)
	srv := httptest.NewServer(e.router)
	t.Cleanup(srv.Close) // after the connections, or it would wait for them
	defer translationmemory.SetXLIFFCheckWait(longWait)()
	defer translationmemory.SetUploadPace(100, 300*time.Millisecond)()
	release := holdXLIFFCheck(t, e.tenant)
	body := fmt.Sprintf("--x\r\nContent-Disposition: form-data; name=\"file\"; filename=\"done.xlf\"\r\n\r\n%s\r\n--x--\r\n", xliffForTM)
	upload, readAnswer := e.rawUpload(t, srv, "multipart/form-data; boundary=x", len(body))
	if _, err := io.WriteString(upload, body); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Second)
	release()
	wantAccepted(t, readAnswer())
	endImports(t, e)
}

// An upload with no Content-Length takes more room as it grows: it is refused
// when others hold the room, and past its own cap whatever is free.
func TestIntegrationTMImportUpload_UnknownLengthTakesRoomAsItGrows(t *testing.T) {
	e := newXLIFFImportEnv(t)
	other := e.otherTenant(t, "OtherUploader")
	srv := httptest.NewServer(e.router)
	t.Cleanup(srv.Close) // after the connections, or it would wait for them
	const step = 4 << 10
	small, big := tmxUnits(3)+`</body></tmx>`, tmxUnits(3)+`</body></tmx>`+strings.Repeat(" ", 100<<10)
	defer translationmemory.SetUnsizedUploadRoom(step, 200<<10)()

	t.Run("beside another tenant's file", func(t *testing.T) {
		// Room for the big upload alone, not next to the other tenant's file.
		defer translationmemory.SetImportSpoolRoom(120<<10, 120<<10)()
		releaseSlots := translationmemory.HoldImportSlots(longWait)
		defer releaseSlots()
		first := other.startTMX(t, small+strings.Repeat(" ", 40<<10))
		wantImportsBusy(t, e.sendUnsized(t, srv, big))
		wantAccepted(t, e.sendUnsized(t, srv, small))
		if n := len(spoolFiles(t)); n != 2 {
			t.Errorf("spool files = %d, want the 2 accepted ones", n)
		}
		releaseSlots()
		waitImportDone(t, e.q, first.ID)
		eventually(t, "the room is free", func() bool { return len(spoolFiles(t)) == 0 })
		wantAccepted(t, e.sendUnsized(t, srv, big))
		endImports(t, e)
	})
	t.Run("past its cap", func(t *testing.T) {
		defer translationmemory.SetImportSpoolRoom(1<<30, 1<<30)()
		defer translationmemory.SetUnsizedUploadRoom(step, 50<<10)()
		body, contentType := importBody(t, big+strings.Repeat(" ", 24<<20), "on_conflict", "newest")
		upload, readAnswer := e.rawUpload(t, srv, contentType, -1)
		sendRefused(t, upload, body)
		wantBadUpload(t, readAnswer(), "Content-Length")
		if n := len(spoolFiles(t)); n != 0 {
			t.Errorf("spool files = %d, want none", n)
		}
	})
}

// The form's fields count wherever they stand, and its errors keep their
// answers and leave no file.
func TestIntegrationTMImportUpload_ReadsTheFormInAnyOrder(t *testing.T) {
	e := newXLIFFImportEnv(t)
	content := tmxUnits(3) + `</body></tmx>`
	good, contentType := importBody(t, content, "on_conflict", "both")
	bad, badType := importBody(t, content, "on_conflict", "sometimes")
	noFile := "--x\r\nContent-Disposition: form-data; name=\"units\"\r\n\r\nall\r\n--x--\r\n"
	for _, tc := range []struct {
		name, body, contentType string
		want                    int
		answer                  string
	}{
		{"a field after the file", string(good), contentType, http.StatusAccepted, `"on_conflict":"both"`},
		{"a bad field after the file", string(bad), badType, http.StatusBadRequest, "on_conflict"},
		{"no file", noFile, "multipart/form-data; boundary=x", http.StatusBadRequest, "missing file field"},
		{"cut off in the file", string(good[:len(good)/2]), contentType, http.StatusBadRequest, "file too large or invalid multipart form"},
		{"cut off after the file", string(good[:len(good)-20]), contentType, http.StatusBadRequest, "file too large or invalid multipart form"},
		{"not a form", "{}", "application/json", http.StatusBadRequest, "file too large or invalid multipart form"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := testutil.DoRequestRaw(t, e.router, "POST", fmt.Sprintf("/api/tms/%d/import", e.tm), strings.NewReader(tc.body), tc.contentType, e.user, e.tenant)
			if rec.Code != tc.want || !strings.Contains(rec.Body.String(), tc.answer) {
				t.Errorf("answer = %d %s, want %d with %s", rec.Code, rec.Body.String(), tc.want, tc.answer)
			}
			endImports(t, e)
			if n := len(spoolFiles(t)); n != 0 {
				t.Errorf("spool files = %d, want none", n)
			}
		})
	}
}

// A tenant has at most maxUnfinishedImports waiting and running imports; other
// tenants are not held up, and one that ends gives its place back.
func TestIntegrationTMImportUpload_CapsATenantsUnfinishedImports(t *testing.T) {
	e := newXLIFFImportEnv(t)
	other := e.otherTenant(t, "OtherUploader")
	releaseSlots := translationmemory.HoldImportSlots(longWait)
	defer releaseSlots()
	content := tmxUnits(1) + `</body></tmx>`
	var last int64
	for range translationmemory.MaxUnfinishedImports {
		last = e.startTMX(t, content).ID
	}
	resp, _ := uploadTMX(t, e.router, e.tm, content, e.user, e.tenant)
	wantImportsBusy(t, resp)
	theirs := other.startTMX(t, content)

	releaseSlots()
	waitImportDone(t, e.q, theirs.ID)
	waitImportDone(t, e.q, last)
	eventually(t, "every import ends", func() bool { return len(spoolFiles(t)) == 0 })
	if done := waitImportDone(t, e.q, e.startTMX(t, content).ID); done.Status != "completed" {
		t.Errorf("an import once the others ended = %s, want completed", done.Status)
	}
}
