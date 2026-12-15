package workflow_test

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"testing"

	"openloc/internal/auth"
	"openloc/internal/reviewdoc"
	"openloc/internal/testutil"
)

// keyed gives every segment of the fixture a per-file trans-unit id, as the
// parsers do: "seg:0" is in every file, so only the file tells them apart.
func (f viewFixture) keyed(t *testing.T) {
	t.Helper()
	if _, err := f.pool.Exec(context.Background(),
		`UPDATE segments SET segment_key = 'seg:' || position WHERE file_id = ANY($1)`, f.files[:]); err != nil {
		t.Fatal(err)
	}
}

// taskXLIFF downloads a view task's XLIFF as the manager: the files of the
// ZIP by name.
func (f viewFixture) taskXLIFF(t *testing.T, viewID, taskID int64) map[string]string {
	t.Helper()
	return f.taskExport(t, viewID, taskID, "")
}

// taskExport downloads a view task in the format the query names (none: the
// bilingual XLIFF): the files of the ZIP by name.
func (f viewFixture) taskExport(t *testing.T, viewID, taskID int64, query string) map[string]string {
	t.Helper()
	code, body := f.as(t, f.owner, auth.RoleProjectManager, "GET", f.taskPath(viewID, taskID, "export")+query, nil)
	if code != http.StatusOK {
		t.Fatalf("export = %d %s", code, body)
	}
	zr, err := zip.NewReader(bytes.NewReader([]byte(body)), int64(len(body)))
	if err != nil {
		t.Fatalf("not a ZIP: %v", err)
	}
	out := map[string]string{}
	for _, zf := range zr.File {
		rc, err := zf.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		out[zf.Name] = string(data)
	}
	return out
}

// importTask uploads an XLIFF into a view task as the user and applies it.
func (f viewFixture) importTask(t *testing.T, userID int64, role string, viewID, taskID int64, name, content string) (int, string) {
	t.Helper()
	rec := testutil.DoMultipartUpload(t, f.router, f.taskPath(viewID, taskID, "reimport")+"?force=true",
		name, []byte(content), nil, userID, f.tenantID, role)
	return rec.Code, rec.Body.String()
}

// A view task downloads as one XLIFF per file it holds segments of, each
// with only its own segments, under the file's usual XLIFF name, so the
// file's own import takes it back too.
func TestIntegrationViewTaskExport(t *testing.T) {
	f := newViewFixture(t, "view-xliff-export")
	f.keyed(t)
	v := f.standard(t)
	tm := taskOf(t, v, "tm_match")
	files := f.taskXLIFF(t, v.ID, tm.ID)
	var names []string
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	want := []string{"view-xliff-export-A_de.xlf", "view-xliff-export-B_de.xlf", "view-xliff-export-C_de.xlf"}
	if fmt.Sprint(names) != fmt.Sprint(want) {
		t.Fatalf("ZIP files = %v, want %v", names, want)
	}
	// The TM 99–101 task holds A1, B1 and C1: one unit per file, the others
	// of the file stay out.
	for name, unit := range map[string]string{want[0]: "Alpha", want[1]: "Gamma", want[2]: "Zeta"} {
		doc := files[name]
		if n := strings.Count(doc, "<trans-unit"); n != 1 || !strings.Contains(doc, unit) {
			t.Errorf("%s has %d units, want one, %q:\n%s", name, n, unit, doc)
		}
	}

	if code, body := f.as(t, f.ling2, auth.RoleLinguist, "GET", f.taskPath(v.ID, tm.ID, "export"), nil); code != http.StatusForbidden {
		t.Errorf("export as the task's linguist = %d %s, want 403 (managers)", code, body)
	}
}

// A view task downloads in the task's other bilingual formats too, the
// SDLXLIFF and the Word and Excel review files, each with only its segments;
// a format a task's segments cannot make (the translated file) is refused.
func TestIntegrationViewTaskExportFormats(t *testing.T) {
	f := newViewFixture(t, "view-export-formats")
	f.keyed(t)
	v := f.standard(t)
	tm := taskOf(t, v, "tm_match")

	sdl := f.taskExport(t, v.ID, tm.ID, "?format=sdlxliff")
	if doc, ok := sdl["view-export-formats-A_de.sdlxliff"]; !ok || strings.Count(doc, "<trans-unit") != 1 || !strings.Contains(doc, "Alpha") {
		t.Errorf("SDLXLIFF ZIP = %v, want file A's with its one unit, Alpha", keys(sdl))
	}

	for _, format := range []reviewdoc.Format{reviewdoc.FormatDOCX, reviewdoc.FormatXLSX} {
		files := f.taskExport(t, v.ID, tm.ID, "?format="+string(format))
		name := "view-export-formats-B_de_review." + format.Ext()
		content, ok := files[name]
		if !ok {
			t.Fatalf("%s ZIP = %v, want %s", format, keys(files), name)
		}
		doc, err := format.Read(context.Background(), []byte(content))
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		if len(doc.Rows) != 1 || doc.Rows[0].Source != "Gamma" {
			t.Errorf("%s rows = %+v, want file B's one row of the task, Gamma", name, doc.Rows)
		}
	}

	if code, body := f.as(t, f.owner, auth.RoleProjectManager, "GET", f.taskPath(v.ID, tm.ID, "export")+"?format=source", nil); code != http.StatusBadRequest {
		t.Errorf("export as the translated file = %d %s, want 400", code, body)
	}
}

func keys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// The upload of a view task's XLIFF finds its file by name and changes only
// the task's segments of it: a unit of another task in the same file is
// left as it is.
func TestIntegrationViewTaskImport(t *testing.T) {
	f := newViewFixture(t, "view-xliff-import")
	f.keyed(t)
	v := f.standard(t)
	tm := taskOf(t, v, "tm_match")
	a := f.taskXLIFF(t, v.ID, tm.ID)["view-xliff-import-A_de.xlf"]
	edited := strings.Replace(a, "Entwurf A1", "Neu A1", 1)
	// A0 is file A's repetitions segment: not this task's.
	extra := strings.Replace(edited, "</body>",
		`<trans-unit id="seg:0"><source>Repeated line</source><target>Fremd A0</target></trans-unit></body>`, 1)
	beforeA0 := f.text(t, "A0")
	if code, body := f.importTask(t, f.owner, auth.RoleProjectManager, v.ID, tm.ID, "view-xliff-import-A_de.xlf", extra); code != http.StatusOK {
		t.Fatalf("import = %d %s", code, body)
	}
	if got := f.text(t, "A1"); got != "Neu A1" {
		t.Errorf("A1 = %q, want the upload's Neu A1", got)
	}
	if got := f.text(t, "A0"); got != beforeA0 {
		t.Errorf("A0 = %q, want %q: it is another task's segment", got, beforeA0)
	}

	// The repetitions task holds nothing of file C.
	c := f.taskXLIFF(t, v.ID, tm.ID)["view-xliff-import-C_de.xlf"]
	rep := taskOf(t, v, "repetitions")
	if code, body := f.importTask(t, f.owner, auth.RoleProjectManager, v.ID, rep.ID, "view-xliff-import-C_de.xlf", c); code != http.StatusBadRequest || !strings.Contains(body, "not one of this task's files") {
		t.Errorf("import of file C into the repetitions task = %d %s, want 400", code, body)
	}
	if code, body := f.importTask(t, f.ling2, auth.RoleLinguist, v.ID, tm.ID, "view-xliff-import-A_de.xlf", edited); code != http.StatusForbidden {
		t.Errorf("import as a linguist = %d %s, want 403 (managers)", code, body)
	}
}
