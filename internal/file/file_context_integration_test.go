package file_test

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"openloc/internal/parser"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

const androidWithComments = `<?xml version="1.0" encoding="utf-8"?>
<resources>
    <!-- Button label, all caps -->
    <string name="confirm">CONFIRM</string>
    <string name="cancel">Cancel</string>
</resources>`

// An upload stores what the file says about each string: its string id and
// the developer comment above it. A string with no comment stores no notes.
func TestIntegrationUpload_StoresStringIDAndNotes(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	ctx := testutil.Ctx()
	tenant := testutil.SeedTenant(t, q, "FileContext")
	user := testutil.SeedUser(t, q, tenant.ID, "u@file-context.test", "pass")
	project := testutil.SeedProject(t, q, tenant.ID, "App", "en", []string{"fr"})

	rec := uploadFile(t, router, fmt.Sprintf("/api/projects/%d/files", project.ID), "strings.xml", androidWithComments, user.ID, tenant.ID)
	testutil.AssertStatus(t, rec, http.StatusCreated)

	files, err := q.ListFilesByProject(ctx, project.ID)
	if err != nil || len(files) != 1 {
		t.Fatalf("files %v (%v), want the upload", files, err)
	}
	segs, err := q.ListSegmentsByFile(ctx, files[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(segs) != 2 {
		t.Fatalf("got %d segments, want 2", len(segs))
	}
	if segs[0].StringID != "confirm" || !slices.Equal(segs[0].Notes, []string{"Button label, all caps"}) {
		t.Errorf("first: string id %q notes %q", segs[0].StringID, segs[0].Notes)
	}
	if segs[1].StringID != "cancel" || segs[1].Notes == nil || len(segs[1].Notes) != 0 {
		t.Errorf("second: string id %q notes %#v, want cancel and an empty list", segs[1].StringID, segs[1].Notes)
	}
}

const xliffWithMaxWidth = `<?xml version="1.0" encoding="UTF-8"?>
<xliff version="1.2" xmlns="urn:oasis:names:tc:xliff:document:1.2">
  <file original="app" source-language="en" target-language="fr" datatype="plaintext">
    <body>
      <trans-unit id="button.save" maxwidth="12" size-unit="char"><source>Save</source></trans-unit>
      <trans-unit id="title"><source>Title</source></trans-unit>
    </body>
  </file>
</xliff>`

// An upload stores the character limit a file sets on a string; a string
// with none stores no limit.
func TestIntegrationUpload_StoresMaxLength(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	ctx := testutil.Ctx()
	tenant := testutil.SeedTenant(t, q, "MaxLength")
	user := testutil.SeedUser(t, q, tenant.ID, "u@max-length.test", "pass")
	project := testutil.SeedProject(t, q, tenant.ID, "App", "en", []string{"fr"})

	rec := uploadFile(t, router, fmt.Sprintf("/api/projects/%d/files", project.ID), "app.xliff", xliffWithMaxWidth, user.ID, tenant.ID)
	testutil.AssertStatus(t, rec, http.StatusCreated)

	files, err := q.ListFilesByProject(ctx, project.ID)
	if err != nil || len(files) != 1 {
		t.Fatalf("files %v (%v), want the upload", files, err)
	}
	segs, err := q.ListSegmentsByFile(ctx, files[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(segs) != 2 {
		t.Fatalf("got %d segments, want 2", len(segs))
	}
	if segs[0].MaxLength == nil || *segs[0].MaxLength != 12 {
		t.Errorf("Save: max length %v, want 12", segs[0].MaxLength)
	}
	if segs[1].MaxLength != nil {
		t.Errorf("Title: max length %v, want none", *segs[1].MaxLength)
	}
}

// An upload stores the notes an XLIFF file header gives about every string
// as file notes, apart from each string's own notes.
func TestIntegrationUpload_StoresFileNotesApart(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	ctx := testutil.Ctx()
	tenant := testutil.SeedTenant(t, q, "FileNotes")
	user := testutil.SeedUser(t, q, tenant.ID, "u@file-notes.test", "pass")
	project := testutil.SeedProject(t, q, tenant.ID, "App", "en", []string{"fr"})

	xliff := `<?xml version="1.0" encoding="UTF-8"?>
<xliff version="1.2" xmlns="urn:oasis:names:tc:xliff:document:1.2">
  <file original="app" source-language="en" target-language="fr" datatype="plaintext">
    <header><note>Checkout pages</note></header>
    <body>
      <trans-unit id="pay"><source>Pay</source><note>Button</note></trans-unit>
      <trans-unit id="total"><source>Total</source></trans-unit>
    </body>
  </file>
</xliff>`
	rec := uploadFile(t, router, fmt.Sprintf("/api/projects/%d/files", project.ID), "app.xliff", xliff, user.ID, tenant.ID)
	testutil.AssertStatus(t, rec, http.StatusCreated)

	files, err := q.ListFilesByProject(ctx, project.ID)
	if err != nil || len(files) != 1 {
		t.Fatalf("files %v (%v), want the upload", files, err)
	}
	segs, err := q.ListSegmentsByFile(ctx, files[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(segs) != 2 {
		t.Fatalf("got %d segments, want 2", len(segs))
	}
	for _, s := range segs {
		if len(s.FileNotes) != 1 || s.FileNotes[0] != "Checkout pages" {
			t.Errorf("%q: file notes %q, want the header's note", s.SourceText, s.FileNotes)
		}
	}
	if len(segs[0].Notes) != 1 || segs[0].Notes[0] != "Button" {
		t.Errorf("Pay: notes %q, want only its own", segs[0].Notes)
	}
	if len(segs[1].Notes) != 0 {
		t.Errorf("Total: notes %q, want none of its own", segs[1].Notes)
	}
}

// An upload stores a file's notes capped per segment: a unit's notes reach
// each of its segments, so one huge note must not be stored in full twice.
func TestIntegrationUpload_CapsNotes(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	ctx := testutil.Ctx()
	tenant := testutil.SeedTenant(t, q, "CapNotes")
	user := testutil.SeedUser(t, q, tenant.ID, "u@cap-notes.test", "pass")
	project := testutil.SeedProject(t, q, tenant.ID, "App", "en", []string{"fr"})

	huge := strings.Repeat("n", parser.MaxNotesRunes*3)
	xliff := `<?xml version="1.0" encoding="UTF-8"?>
<xliff version="1.2" xmlns="urn:oasis:names:tc:xliff:document:1.2">
  <file original="doc" source-language="en" target-language="fr" datatype="plaintext">
    <body>
      <trans-unit id="intro" resname="intro">
        <source>One. Two.</source>
        <seg-source><mrk mtype="seg" mid="1">One.</mrk> <mrk mtype="seg" mid="2">Two.</mrk></seg-source>
        <note>` + huge + `</note>
      </trans-unit>
    </body>
  </file>
</xliff>`
	rec := uploadFile(t, router, fmt.Sprintf("/api/projects/%d/files", project.ID), "doc.xliff", xliff, user.ID, tenant.ID)
	testutil.AssertStatus(t, rec, http.StatusCreated)

	files, err := q.ListFilesByProject(ctx, project.ID)
	if err != nil || len(files) != 1 {
		t.Fatalf("files %v (%v), want the upload", files, err)
	}
	segs, err := q.ListSegmentsByFile(ctx, files[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(segs) != 2 {
		t.Fatalf("got %d segments, want 2", len(segs))
	}
	for _, s := range segs {
		if len(s.Notes) != 1 || len(s.Notes[0]) != parser.MaxNotesRunes {
			t.Errorf("segment %q: %d notes of %d bytes, want one capped at %d", s.SourceText, len(s.Notes), len(strings.Join(s.Notes, "")), parser.MaxNotesRunes)
		}
	}
}
