package portal_test

import (
	"archive/zip"
	"bytes"
	"context"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/file"
	"openloc/internal/httputil"
	"openloc/internal/parser"
	"openloc/internal/portal"
	"openloc/internal/testutil"
)

func txt(name, text string) testutil.UploadFile {
	return testutil.UploadFile{Name: name, Content: []byte(text)}
}

// Files sent together are one request: one project holding every file, each
// with its own languages, downloaded one by one or all in one zip.
func TestIntegrationPortalSeveralFilesAreOneRequest(t *testing.T) {
	f := newFixture(t)
	f.enable(nil)

	rec := f.uploadFiles([]testutil.UploadFile{txt("a.txt", "First file."), txt("b.txt", "Second file."), txt("c.txt", "Third file.")}, []string{"fr", "de"})
	testutil.AssertStatus(t, rec, http.StatusCreated)
	created := decodeRequest(t, rec)
	if created.Name != "a.txt, b.txt, c.txt" {
		t.Fatalf("name = %q, want %q", created.Name, "a.txt, b.txt, c.txt")
	}
	if n := f.count(`SELECT count(*) FROM projects WHERE created_via = 'portal' AND created_by = $1 AND deleted_at IS NULL`, f.req); n != 1 {
		t.Fatalf("%d portal projects, want 1 for files sent together", n)
	}
	if n := f.count(`SELECT count(*) FROM files WHERE project_id = $1`, created.ID); n != 3 {
		t.Fatalf("%d files in the request, want 3", n)
	}
	names := []string{}
	for _, file := range created.Files {
		names = append(names, file.Name)
		if len(file.Languages) != 2 {
			t.Fatalf("file %s has %d languages, want 2", file.Name, len(file.Languages))
		}
	}
	if !slices.Equal(names, []string{"a.txt", "b.txt", "c.txt"}) {
		t.Fatalf("files = %v, want a, b, c in the order sent", names)
	}

	f.run()
	rec = f.asReq("GET", path("/api/portal/requests/%d", created.ID), nil)
	testutil.AssertStatus(t, rec, http.StatusOK)
	got := decodeRequest(t, rec)
	if got.Status != "done" {
		t.Fatalf("after the run: status %q, want done", got.Status)
	}
	// Each file counts its own source words once, whatever its languages; the
	// request adds them up.
	for _, file := range got.Files {
		if file.WordCount != 2 {
			t.Fatalf("file %s counts %d words, want 2", file.Name, file.WordCount)
		}
	}
	if got.WordCount != 6 {
		t.Fatalf("request counts %d words, want 6 (3 files of 2)", got.WordCount)
	}

	// One file, one language.
	second := got.Files[1].ID
	rec = f.asReq("GET", path("/api/portal/requests/%d/download?file=%d&lang=de", created.ID, second), nil)
	testutil.AssertStatus(t, rec, http.StatusOK)
	if want := "[DE] Second file."; strings.TrimSpace(rec.Body.String()) != want {
		t.Fatalf("download b.txt de = %q, want %q", rec.Body.String(), want)
	}
	// The language, a space, then the file's own name.
	if cd := rec.Header().Get("Content-Disposition"); !strings.Contains(cd, `filename="de b.txt"`) {
		t.Fatalf("b.txt in de downloads as %q, want de b.txt", cd)
	}
	// Several files: the file must be named.
	rec = f.asReq("GET", path("/api/portal/requests/%d/download?lang=de", created.ID), nil)
	testutil.AssertStatus(t, rec, http.StatusBadRequest)

	// Download all of the one request: every file in every language.
	rec = f.asReq("GET", path("/api/portal/requests/archive?ids=%d", created.ID), nil)
	testutil.AssertStatus(t, rec, http.StatusOK)
	entries := zipEntries(t, rec.Body.Bytes())
	if n := len(entries); n != 6 {
		t.Fatalf("zip holds %d translations, want 6 (3 files × 2 languages)", n)
	}
	if !slices.Contains(entries, "de b.txt") {
		t.Fatalf("zip entries %q, want de b.txt among them", entries)
	}
	if cd := rec.Header().Get("Content-Disposition"); !strings.Contains(cd, `"translations.zip"`) {
		t.Fatalf("zip of several files named %q, want translations.zip", cd)
	}
}

// A file of another request cannot be downloaded through this one.
func TestIntegrationPortalDownloadRefusesAForeignFile(t *testing.T) {
	f := newFixture(t)
	f.enable(nil)
	mine := decodeRequest(t, f.uploadFiles([]testutil.UploadFile{txt("a.txt", "Mine."), txt("b.txt", "Mine too.")}, []string{"fr"}))
	other := decodeRequest(t, f.uploadFiles([]testutil.UploadFile{txt("c.txt", "Other.")}, []string{"fr"}))
	f.run()
	rec := f.asReq("GET", path("/api/portal/requests/%d/download?file=%d&lang=fr", mine.ID, other.Files[0].ID), nil)
	testutil.AssertStatus(t, rec, http.StatusNotFound)

	// A request of one file zips under that file's name.
	rec = f.asReq("GET", path("/api/portal/requests/archive?ids=%d", other.ID), nil)
	testutil.AssertStatus(t, rec, http.StatusOK)
	if cd := rec.Header().Get("Content-Disposition"); !strings.Contains(cd, `"c.zip"`) {
		t.Fatalf("zip of c.txt named %q, want c.zip", cd)
	}
}

// Every file is checked before anything is made: one file the portal cannot
// take refuses the whole send and names it.
func TestIntegrationPortalBadFileRefusesTheSend(t *testing.T) {
	f := newFixture(t)
	f.enable(nil)
	rec := f.uploadFiles([]testutil.UploadFile{txt("a.txt", "Good."), {Name: "scan.pdf", Content: []byte("%PDF-1.4 not editable")}}, []string{"fr"})
	testutil.AssertStatus(t, rec, http.StatusBadRequest)
	if !strings.Contains(rec.Body.String(), "scan.pdf") {
		t.Fatalf("the refusal should name the bad file: %s", rec.Body.String())
	}
	if n := f.count(`SELECT count(*) FROM projects WHERE created_via = 'portal'`); n != 0 {
		t.Fatalf("%d portal projects made, want none", n)
	}
}

// The server holds the file count to what the config says.
func TestIntegrationPortalTooManyFiles(t *testing.T) {
	f := newFixture(t)
	f.enable(nil)
	files := make([]testutil.UploadFile, portal.MaxFiles+1)
	for i := range files {
		files[i] = txt(path("f%d.txt", i), "One line.")
	}
	rec := f.uploadFiles(files, []string{"fr"})
	testutil.AssertStatus(t, rec, http.StatusBadRequest)
	if n := f.count(`SELECT count(*) FROM projects WHERE created_via = 'portal'`); n != 0 {
		t.Fatalf("%d portal projects made, want none", n)
	}
}

// Two files with the same name keep both translations in Download all.
func TestIntegrationPortalArchiveKeepsSameNamedFiles(t *testing.T) {
	f := newFixture(t)
	f.enable(nil)
	req := decodeRequest(t, f.uploadFiles([]testutil.UploadFile{txt("note.txt", "One."), txt("note.txt", "Two.")}, []string{"fr"}))
	f.run()
	rec := f.asReq("GET", path("/api/portal/requests/archive?ids=%d", req.ID), nil)
	testutil.AssertStatus(t, rec, http.StatusOK)
	entries := zipEntries(t, rec.Body.Bytes())
	if len(entries) != 2 || entries[0] == entries[1] {
		t.Fatalf("zip entries = %v, want two distinct names", entries)
	}
}

// pickyIngester takes every file but the ones it names: those it refuses as
// a bad file would be, or as a busy parser does, or it cancels the request
// (the client went away) before failing them.
type pickyIngester struct {
	refuse, busy map[string]bool
	cancelAt     string
	cancel       context.CancelFunc
	// cancelStoredAt stores that file with notQueued languages, cancelling
	// the request as it does.
	cancelStoredAt string
	notQueued      []int64
	// rows, when set, records each file it takes as a file of the request.
	rows db.Querier
}

func (p pickyIngester) Ingest(ctx context.Context, proj db.Project, name string, _ []byte, _ file.IngestOptions) (file.IngestResult, error) {
	switch {
	case p.refuse[name]:
		return file.IngestResult{}, httputil.NewClientError("the file could not be read")
	case p.busy[name]:
		return file.IngestResult{}, parser.ErrBusy
	case name == p.cancelAt:
		p.cancel()
		return file.IngestResult{}, context.Canceled
	case name == p.cancelStoredAt:
		p.cancel()
		return file.IngestResult{NotQueued: p.notQueued}, nil
	}
	if p.rows != nil {
		if _, err := p.rows.CreateFile(ctx, db.CreateFileParams{ProjectID: proj.ID, Name: name, Format: db.FileFormatTxt, StoragePath: "test/" + name}); err != nil {
			return file.IngestResult{}, err
		}
	}
	return file.IngestResult{}, nil
}

// A file that passes the checks but fails when it is stored is left out; the
// request goes on with the others and says which file was not sent. When no
// file is left, nothing is made.
func TestIntegrationPortalLateFileFailureKeepsTheOthers(t *testing.T) {
	f := newFixture(t)
	f.enable(nil)
	svc := portal.NewService(f.q, f.pool, nil)
	in := portal.CreateInput{Source: "en", Targets: []string{"fr"}, Files: []portal.InFile{
		bytesFile("a.txt", []byte("Good.")), bytesFile("b.txt", []byte("Broken.")),
	}}
	req, err := svc.Create(context.Background(), pickyIngester{refuse: map[string]bool{"b.txt": true}}, f.tenant, f.req, in)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if len(req.NotSent) != 1 || req.NotSent[0].Name != "b.txt" {
		t.Fatalf("not sent = %+v, want b.txt", req.NotSent)
	}
	if n := f.count(`SELECT count(*) FROM projects WHERE id = $1 AND deleted_at IS NULL`, req.ID); n != 1 {
		t.Fatal("the request with one good file should stay")
	}

	_, err = svc.Create(context.Background(), pickyIngester{refuse: map[string]bool{"a.txt": true, "b.txt": true}}, f.tenant, f.req, in)
	if _, ok := httputil.AsClientError(err); !ok {
		t.Fatalf("Create with no file stored = %v, want a client error", err)
	}
	if n := f.count(`SELECT count(*) FROM projects WHERE created_via = 'portal' AND deleted_at IS NULL`); n != 1 {
		t.Fatalf("%d live portal projects, want only the first request", n)
	}
}

// A busy parser leaves the file out with a message that says to send it
// again, not as a broken file.
func TestIntegrationPortalBusyParserNamesTheFile(t *testing.T) {
	f := newFixture(t)
	f.enable(nil)
	svc := portal.NewService(f.q, f.pool, nil)
	in := portal.CreateInput{Source: "en", Targets: []string{"fr"}, Files: []portal.InFile{
		bytesFile("a.txt", []byte("Good.")), bytesFile("b.txt", []byte("Later.")),
	}}
	req, err := svc.Create(context.Background(), pickyIngester{busy: map[string]bool{"b.txt": true}}, f.tenant, f.req, in)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if len(req.NotSent) != 1 || req.NotSent[0].Name != "b.txt" || !strings.Contains(req.NotSent[0].Error, "send this file again") {
		t.Fatalf("not sent = %+v, want b.txt to be sent again", req.NotSent)
	}
}

// A client that goes away after a file was stored keeps the request: its
// translation is already queued. With no file stored, nothing is kept.
func TestIntegrationPortalCancelAfterAStoredFileKeepsTheRequest(t *testing.T) {
	f := newFixture(t)
	f.enable(nil)
	svc := portal.NewService(f.q, f.pool, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	in := portal.CreateInput{Source: "en", Targets: []string{"fr"}, Files: []portal.InFile{
		bytesFile("a.txt", []byte("Stored.")), bytesFile("b.txt", []byte("Gone.")), bytesFile("c.txt", []byte("Never.")),
	}}
	req, err := svc.Create(ctx, pickyIngester{cancelAt: "b.txt", cancel: cancel}, f.tenant, f.req, in)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if n := f.count(`SELECT count(*) FROM projects WHERE id = $1 AND deleted_at IS NULL`, req.ID); n != 1 {
		t.Fatal("the request with a stored file was discarded")
	}
	if len(req.NotSent) != 2 {
		t.Fatalf("not sent = %+v, want b.txt and c.txt", req.NotSent)
	}
}

// A client gone while a file is stored keeps it, and its languages that were
// not queued are still marked failed.
func TestIntegrationPortalCancelWhileStoringMarksUnqueuedLanguages(t *testing.T) {
	f := newFixture(t)
	f.enable(nil)
	svc := portal.NewService(f.q, f.pool, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	in := portal.CreateInput{Source: "en", Targets: []string{"fr"}, Files: []portal.InFile{
		bytesFile("a.txt", []byte("Stored.")), bytesFile("b.txt", []byte("Never.")),
	}}
	// A job of another project stands for the stored file's unqueued job.
	other := decodeRequest(t, f.upload("Other.", []string{"fr"}, 0))
	jobID := other.languages()[0].JobID
	req, err := svc.Create(ctx, pickyIngester{cancelStoredAt: "a.txt", cancel: cancel, notQueued: []int64{jobID}}, f.tenant, f.req, in)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if n := f.count(`SELECT count(*) FROM projects WHERE id = $1 AND deleted_at IS NULL`, req.ID); n != 1 {
		t.Fatal("the request with a stored file was discarded")
	}
	if n := f.count(`SELECT count(*) FROM jobs WHERE id = $1 AND error_message IS NOT NULL`, jobID); n != 1 {
		t.Fatal("the unqueued language was not marked failed")
	}
}

// Files over the total size limit refuse the send.
func TestIntegrationPortalFilesOverTheTotalRefuseTheSend(t *testing.T) {
	f := newFixture(t)
	f.enable(nil)
	svc := portal.NewService(f.q, f.pool, nil)
	files := make([]portal.InFile, 5)
	for i := range files {
		// Each file within its own limit, five of them past the total.
		files[i] = portal.InFile{Name: path("f%d.txt", i), Size: file.MaxUploadSize, Read: func() ([]byte, error) { return []byte("x"), nil }}
	}
	_, err := svc.Create(context.Background(), pickyIngester{}, f.tenant, f.req, portal.CreateInput{Source: "en", Targets: []string{"fr"}, Files: files})
	msg, ok := httputil.AsClientError(err)
	if !ok || !strings.Contains(msg, "in all") {
		t.Fatalf("Create = %v, want a refusal of the total size", err)
	}
	if n := f.count(`SELECT count(*) FROM projects WHERE created_via = 'portal'`); n != 0 {
		t.Fatalf("%d portal projects made, want none", n)
	}
}

// Each file costs one token of the user's rate, sent alone or together, and
// a send the service refuses spends its tokens too.
func TestIntegrationPortalRateCountsFiles(t *testing.T) {
	f := newFixture(t)
	f.enable(nil)
	full := make([]testutil.UploadFile, portal.MaxFiles)
	for i := range full {
		full[i] = txt(path("f%d.txt", i), "One line.")
	}
	// Two full sends to a target that is no language spend the burst: the
	// limiter lets them through, and the service refuses them before any file
	// is read.
	for i := range 2 {
		if rec := f.uploadFiles(full, []string{"zz-not-a-language"}); rec.Code != http.StatusBadRequest {
			t.Fatalf("send %d: %d, want 400 (%s)", i+1, rec.Code, rec.Body.String())
		}
	}
	// A third full send needs MaxFiles tokens: minutes of refill, far more than
	// the two sends took, while counting sends would have let it through.
	rec := f.uploadFiles(full, []string{"fr"})
	testutil.AssertStatus(t, rec, http.StatusTooManyRequests)
	if n := f.count(`SELECT count(*) FROM projects WHERE created_via = 'portal'`); n != 0 {
		t.Fatalf("%d portal projects, want none", n)
	}
}

// A send's temporary upload files are gone once it is answered.
func TestIntegrationPortalRemovesTemporaryUploads(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	f := newFixture(t)
	f.enable(nil)
	// Past the form's memory share, so the part waits in a temporary file;
	// a PDF is refused before anything is parsed.
	big := testutil.UploadFile{Name: "scan.pdf", Content: append([]byte("%PDF-1.4\n"), make([]byte, 10<<20)...)}
	rec := f.uploadFiles([]testutil.UploadFile{big}, []string{"fr"})
	testutil.AssertStatus(t, rec, http.StatusBadRequest)
	left, err := os.ReadDir(tmp)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range left {
		if strings.HasPrefix(e.Name(), "multipart-") {
			t.Fatalf("temporary upload %s left behind", e.Name())
		}
	}
}

// A file over the size limit refuses the send and is named.
func TestIntegrationPortalTooLargeFileRefusesTheSend(t *testing.T) {
	f := newFixture(t)
	f.enable(nil)
	svc := portal.NewService(f.q, f.pool, nil)
	big := bytes.Repeat([]byte("a"), file.MaxUploadSize+1)
	_, err := svc.Create(context.Background(), pickyIngester{}, f.tenant, f.req, portal.CreateInput{
		Source: "en", Targets: []string{"fr"}, Files: []portal.InFile{bytesFile("a.txt", []byte("Fine.")), bytesFile("big.txt", big)},
	})
	msg, ok := httputil.AsClientError(err)
	if !ok || !strings.Contains(msg, "big.txt") {
		t.Fatalf("Create = %v, want a refusal naming big.txt", err)
	}
	if n := f.count(`SELECT count(*) FROM projects WHERE created_via = 'portal'`); n != 0 {
		t.Fatalf("%d portal projects made, want none", n)
	}
}

func zipEntries(t *testing.T, data []byte) []string {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("read zip: %v", err)
	}
	var out []string
	for _, e := range zr.File {
		out = append(out, e.Name)
	}
	return out
}
