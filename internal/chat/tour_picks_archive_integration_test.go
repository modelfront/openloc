package chat_test

import (
	"context"
	"fmt"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
)

// A saved tour's editor step never opens a job of an archived project, even
// the organization's biggest one; it opens the biggest job of a project that
// is not archived.
func TestIntegrationChatTourPickSkipsArchivedProjects(t *testing.T) {
	f := newChatFixture(t, nil)
	ctx := context.Background()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := f.pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}

	exec(`UPDATE projects SET status = 'in_progress' WHERE id = $1`, f.project.ID)
	liveJob := testutil.SeedJob(t, f.q, testutil.SeedFile(t, f.q, f.project.ID, "guide.txt", db.FileFormatTxt).ID, "de")
	exec(`UPDATE jobs SET total_count = 10 WHERE id = $1`, liveJob.ID)

	archived := testutil.SeedProject(t, f.q, f.tenantA.ID, "Chat Archived", "en", []string{"de"})
	exec(`UPDATE projects SET status = 'in_progress' WHERE id = $1`, archived.ID)
	bigJob := testutil.SeedJob(t, f.q, testutil.SeedFile(t, f.q, archived.ID, "big.txt", db.FileFormatTxt).ID, "de")
	exec(`UPDATE jobs SET total_count = 500 WHERE id = $1`, bigJob.ID)

	editorPath := func() string {
		t.Helper()
		p, ok := stepPath(f.playbooksAs(t, f.tenantA.ID, f.ownerA.ID, "owner")["demo-overview"], "editor.segments")
		if !ok {
			t.Fatal("demo-overview has no editor.segments step")
		}
		return p
	}

	// The bigger job wins while its project is open, so the archive is what
	// moves the pick.
	if p, want := editorPath(), fmt.Sprintf("/projects/%d/jobs/%d/edit", archived.ID, bigJob.ID); p != want {
		t.Fatalf("editor.segments path before the archive = %q, want %q", p, want)
	}

	testutil.SetProjectArchived(t, f.pool, archived.ID, true)

	if p, want := editorPath(), fmt.Sprintf("/projects/%d/jobs/%d/edit", f.project.ID, liveJob.ID); p != want {
		t.Errorf("editor.segments path = %q, want the live project's job %q", p, want)
	}
}
