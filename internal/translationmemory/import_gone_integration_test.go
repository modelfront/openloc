package translationmemory_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/translationmemory"
)

func (e xliffImportEnv) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := e.pool.Exec(context.Background(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

// Deleting a TM ends its waiting import: the row fails at once, the upload
// goes at the next refresh with the slots still taken, nothing is written, and
// the import's turn goes to the next one.
func TestIntegrationTMImportGone_DeletedTMEndsItsWaitingImport(t *testing.T) {
	e := newXLIFFImportEnv(t)
	defer translationmemory.SetImportRefreshEvery(20 * time.Millisecond)()
	kept := testutil.SeedTM(t, e.q, e.tenant, "Kept TM")
	content := tmxUnits(3) + `</body></tmx>`
	// The room fits one file, so the next upload needs the first one's back.
	defer translationmemory.SetImportSpoolRoom(int64(len(content)), int64(len(content)))()
	releaseSlots := translationmemory.HoldImportSlots(longWait)
	defer releaseSlots()

	imp := e.startTMX(t, content)
	rec := testutil.DoRequest(t, e.router, "DELETE", fmt.Sprintf("/api/tms/%d", e.tm), nil, e.user, e.tenant)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete TM = %d %s", rec.Code, rec.Body.String())
	}
	got := getImport(t, e.q, imp.ID)
	if got.Status != "failed" || got.ErrorMessage == nil || !strings.Contains(*got.ErrorMessage, "deleted") {
		t.Errorf("import after the delete = %s, want failed with a message that names the delete", got.Status)
	}
	eventually(t, "the spool file is removed", func() bool { return len(spoolFiles(t)) == 0 })

	resp, next := uploadTMX(t, e.router, kept.ID, content, e.user, e.tenant)
	wantAccepted(t, resp)
	releaseSlots()
	if done := waitImportDone(t, e.q, next.ID); done.Status != "completed" {
		t.Errorf("the next import = %s, want completed", done.Status)
	}
	if n := len(tmRows(t, e.pool, e.tm)); n != 0 {
		t.Errorf("the deleted TM got %d entries, want none", n)
	}
}

// An import whose row still says pending when its TM is gone (the TM was
// deleted while the file was uploaded) neither starts nor stays pending.
func TestIntegrationTMImportGone_DeletedTMNeverStartsAnImport(t *testing.T) {
	e := newXLIFFImportEnv(t)
	releaseSlots := translationmemory.HoldImportSlots(longWait)
	defer releaseSlots()
	imp := e.startTMX(t, tmxUnits(3)+`</body></tmx>`)
	e.exec(t, `UPDATE tm_collections SET deleted_at = now() WHERE id = $1`, e.tm)
	releaseSlots()
	done := waitImportDone(t, e.q, imp.ID)
	if done.Status != "failed" || !strings.Contains(*done.ErrorMessage, "deleted") {
		t.Errorf("import = %s, want failed with a message that names the delete", done.Status)
	}
	if n := len(tmRows(t, e.pool, e.tm)); n != 0 {
		t.Errorf("the deleted TM got %d entries, want none", n)
	}
}

// A waiting import that must not start any more gives its file up at the next
// refresh, while every slot is still taken, and no row stays pending.
func TestIntegrationTMImportGone_EndsTheWaitAtTheNextRefresh(t *testing.T) {
	for name, sql := range map[string]string{
		"its organization was purged": `DELETE FROM tm_imports WHERE id = $1`,
		"its row was marked failed":   `UPDATE tm_imports SET status = 'failed' WHERE id = $1`,
		"its TM was deleted":          `UPDATE tm_collections SET deleted_at = now() WHERE id = (SELECT tm_id FROM tm_imports WHERE id = $1)`,
	} {
		t.Run(name, func(t *testing.T) {
			e := newXLIFFImportEnv(t)
			defer translationmemory.SetImportRefreshEvery(20 * time.Millisecond)()
			defer translationmemory.HoldImportSlots(longWait)()
			imp := e.startTMX(t, tmxUnits(3)+`</body></tmx>`)
			if n := len(spoolFiles(t)); n != 1 {
				t.Fatalf("spool files = %d, want the waiting import's", n)
			}
			e.exec(t, sql, imp.ID)
			eventually(t, "the spool file is removed", func() bool { return len(spoolFiles(t)) == 0 })
			var pending int
			if err := e.pool.QueryRow(t.Context(), `SELECT count(*) FROM tm_imports WHERE tm_id = $1 AND status = 'pending'`, e.tm).Scan(&pending); err != nil {
				t.Fatal(err)
			}
			if pending != 0 {
				t.Error("the import's row stays pending after the import ended")
			}
		})
	}
}

// The writes of a waiting import and of the TM's delete touch only the
// tenant's own rows, and only a pending import of a live TM starts.
func TestIntegrationTMImport_WaitingWritesAreTenantScoped(t *testing.T) {
	e := newXLIFFImportEnv(t)
	other := e.otherTenant(t, "OtherImporter")
	ctx, msg := t.Context(), "ended"
	seed := func(tmID int64, status string) db.TmImport {
		t.Helper()
		imp, err := e.q.CreateTMImport(ctx, db.CreateTMImportParams{TmID: tmID, TenantID: e.tenant, FileName: "a.tmx", OnConflict: "newest"})
		if err != nil {
			t.Fatal(err)
		}
		e.exec(t, `UPDATE tm_imports SET status = $2, updated_at = now() - interval '1 hour' WHERE id = $1`, imp.ID, status)
		return getImport(t, e.q, imp.ID)
	}
	for _, tc := range []struct {
		name  string
		after string
		run   func(imp db.TmImport, tenantID int64) (int64, error)
	}{
		{"touch", "pending", func(imp db.TmImport, tenantID int64) (int64, error) {
			return e.q.TouchPendingTMImport(ctx, db.TouchPendingTMImportParams{ID: imp.ID, TenantID: tenantID})
		}},
		{"start", "processing", func(imp db.TmImport, tenantID int64) (int64, error) {
			return e.q.StartTMImport(ctx, db.StartTMImportParams{ID: imp.ID, TenantID: tenantID})
		}},
		{"fail", "failed", func(imp db.TmImport, tenantID int64) (int64, error) {
			return e.q.FailPendingTMImport(ctx, db.FailPendingTMImportParams{ID: imp.ID, TenantID: tenantID, ErrorMessage: &msg})
		}},
		{"delete TM", "failed", func(imp db.TmImport, tenantID int64) (int64, error) {
			return e.q.SoftDeleteTMCollection(ctx, db.SoftDeleteTMCollectionParams{ID: imp.TmID, TenantID: tenantID, ImportError: &msg})
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tmID := testutil.SeedTM(t, e.q, e.tenant, "TM for "+tc.name).ID
			imp, running := seed(tmID, "pending"), seed(tmID, "processing")
			if n, err := tc.run(imp, other.tenant); err != nil || n != 0 {
				t.Fatalf("with another tenant's id = %d rows, %v; want 0", n, err)
			}
			if got := getImport(t, e.q, imp.ID); got.Status != "pending" || !got.UpdatedAt.Time.Equal(imp.UpdatedAt.Time) {
				t.Errorf("another tenant changed the import to %s", got.Status)
			}
			if n, err := tc.run(imp, e.tenant); err != nil || n != 1 {
				t.Fatalf("with the owner's id = %d rows, %v; want 1", n, err)
			}
			if got := getImport(t, e.q, imp.ID); got.Status != tc.after || !got.UpdatedAt.Time.After(imp.UpdatedAt.Time) {
				t.Errorf("the owner's import = %s, want %s and refreshed", got.Status, tc.after)
			}
			if tc.name != "delete TM" { // that one works on the whole TM
				if n, err := tc.run(running, e.tenant); err != nil || n != 0 {
					t.Errorf("on a running import = %d rows, %v; want 0", n, err)
				}
			}
			if got := getImport(t, e.q, running.ID); got.Status != "processing" || !got.UpdatedAt.Time.Equal(running.UpdatedAt.Time) {
				t.Errorf("a running import of the TM = %s, want it left alone", got.Status)
			}
		})
	}
}
