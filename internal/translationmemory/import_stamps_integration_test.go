package translationmemory_test

import (
	"context"
	"testing"
	"time"

	"openloc/internal/auth"
)

type stampRow struct {
	createdBy, updatedBy string
	createdAt, updatedAt time.Time
}

// stampsOf is who created and last changed the TM's entry with source, and
// when; it fails unless there is exactly one.
func (e xliffImportEnv) stampsOf(t *testing.T, source string) stampRow {
	t.Helper()
	var r stampRow
	if err := e.pool.QueryRow(context.Background(), `SELECT created_by, updated_by, created_at, updated_at
		FROM translation_memory WHERE tm_id = $1 AND source_text = $2`, e.tm, source).
		Scan(&r.createdBy, &r.updatedBy, &r.createdAt, &r.updatedAt); err != nil {
		t.Fatalf("entry %q: %v", source, err)
	}
	return r
}

func (e xliffImportEnv) importerLabel(t *testing.T) string {
	t.Helper()
	u, err := e.q.GetUser(context.Background(), e.user)
	if err != nil {
		t.Fatal(err)
	}
	return auth.UserLabel(u.Name, u.Email)
}

// A TMX unit keeps the people and dates its file gives: one that names only
// its last editor has no creator, one that names only its creator has them as
// last editor, and one with only a change date was created then.
func TestIntegrationTMXImport_KeepsTheFilesStamps(t *testing.T) {
	e := newXLIFFImportEnv(t)
	changed := time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)
	created := time.Date(2025, 1, 1, 10, 0, 0, 0, time.UTC)
	e.importDone(t, "memory.tmx", tmxOf(
		datedTU("a", "Changer only", "Solo editor", `changeid="reviewer02" changedate="20250601T120000Z"`),
		datedTU("b", "Creator only", "Solo autor", `creationid="translator01" creationdate="20250101T100000Z"`),
	), "", nil)

	if got, want := e.stampsOf(t, "Changer only"), (stampRow{"", "reviewer02", changed, changed}); !sameStamps(got, want) {
		t.Errorf("unit naming only its last editor = %+v, want %+v", got, want)
	}
	if got, want := e.stampsOf(t, "Creator only"), (stampRow{"translator01", "translator01", created, created}); !sameStamps(got, want) {
		t.Errorf("unit naming only its creator = %+v, want %+v", got, want)
	}
}

// An XLIFF unit names nobody and gives no date: the entry is created by the
// user who imports, at the import.
func TestIntegrationXLIFFImport_StampsTheImporter(t *testing.T) {
	e := newXLIFFImportEnv(t)
	before := time.Now().Add(-time.Second)
	e.importDone(t, "done.xlf", xliffForTM, "", nil)
	after := time.Now().Add(time.Second)

	importer := e.importerLabel(t)
	r := e.stampsOf(t, "Hello")
	if r.createdBy != importer || r.updatedBy != importer {
		t.Errorf("users = created %q, updated %q; want the importer %q", r.createdBy, r.updatedBy, importer)
	}
	if r.createdAt.Before(before) || r.createdAt.After(after) || !r.updatedAt.Equal(r.createdAt) {
		t.Errorf("dates = created %v, updated %v; want the import time, between %v and %v", r.createdAt, r.updatedAt, before, after)
	}
}

// A unit that overwrites an entry under Keep newest changes it: the entry
// keeps its creator and creation date and takes the unit's last editor.
func TestIntegrationTMXImport_OverwriteKeepsTheCreator(t *testing.T) {
	e := newXLIFFImportEnv(t)
	seeded := time.Date(2025, 1, 1, 10, 0, 0, 0, time.UTC)
	e.seedAt(t, "Hello", "Hola", seeded)
	e.importDone(t, "memory.tmx", tmxOf(
		datedTU("a", "Hello", "Buenas", `creationid="translator01" changeid="reviewer02" changedate="20250601T120000Z"`),
	), "newest", nil)

	r := e.stampsOf(t, "Hello")
	if r.createdBy != "seed" || !r.createdAt.Equal(seeded) {
		t.Errorf("creation = %q at %v, want the entry's own: seed at %v", r.createdBy, r.createdAt, seeded)
	}
	if want := time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC); r.updatedBy != "reviewer02" || !r.updatedAt.Equal(want) {
		t.Errorf("last change = %q at %v, want reviewer02 at %v", r.updatedBy, r.updatedAt, want)
	}
}

// A unit that names only the editor's marker names nobody: under Keep
// newest the entry takes the importer as its last editor.
func TestIntegrationTMXImport_OverwriteByTheMarkerStampsTheImporter(t *testing.T) {
	e := newXLIFFImportEnv(t)
	seeded := time.Date(2025, 1, 1, 10, 0, 0, 0, time.UTC)
	e.seedAt(t, "Hello", "Hola", seeded)
	e.importDone(t, "memory.tmx", tmxOf(
		datedTU("a", "Hello", "Buenas", `creationid="human" changeid="human" changedate="20250601T120000Z"`),
	), "newest", nil)

	r := e.stampsOf(t, "Hello")
	if importer := e.importerLabel(t); r.createdBy != "seed" || r.updatedBy != importer {
		t.Errorf("users = created %q, updated %q; want seed, then the importer %q", r.createdBy, r.updatedBy, importer)
	}
}

func sameStamps(a, b stampRow) bool {
	return a.createdBy == b.createdBy && a.updatedBy == b.updatedBy && a.createdAt.Equal(b.createdAt) && a.updatedAt.Equal(b.updatedAt)
}
