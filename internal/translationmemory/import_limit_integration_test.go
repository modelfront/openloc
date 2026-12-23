package translationmemory_test

import (
	"context"
	"net/http"
	"os"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/translationmemory"
)

const longWait = time.Minute

func getImport(t *testing.T, q db.Querier, id int64) db.TmImport {
	t.Helper()
	imp, err := q.GetTMImport(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return imp
}

// eventually polls ok until it holds.
func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("never happened: %s", what)
}

// startTMX uploads content to the env's TM and returns the import it started.
func (e xliffImportEnv) startTMX(t *testing.T, content string) db.TmImport {
	t.Helper()
	resp, imp := uploadTMX(t, e.router, e.tm, content, e.user, e.tenant)
	wantAccepted(t, resp)
	return imp
}

func wantAccepted(t *testing.T, resp *http.Response) {
	t.Helper()
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("upload status %d, want 202", resp.StatusCode)
	}
}

// One tenant runs one import at a time: its second stays pending while
// another tenant's runs, and completes once the first has ended.
func TestIntegrationTMImportLimit_OneTenantsSecondImportWaits(t *testing.T) {
	e := newXLIFFImportEnv(t)
	other := testutil.SeedTenant(t, e.q, "OtherImports")
	otherUser := testutil.SeedUser(t, e.q, other.ID, "other-imports@test.com", "pass")
	otherTM := testutil.SeedTM(t, e.q, other.ID, "Other TM")

	firstRuns, finish := make(chan int64, 1), make(chan struct{})
	defer translationmemory.SetImportBatchHook(func(id int64) {
		select {
		case firstRuns <- id: // only the first import's batch finds room
			<-finish
		default:
		}
	})()
	content := tmxUnits(3) + `</body></tmx>`
	first := e.startTMX(t, content)
	eventually(t, "the first import runs", func() bool { return len(firstRuns) == 1 })

	second := e.startTMX(t, content)
	resp, theirs := uploadTMX(t, e.router, otherTM.ID, content, otherUser.ID, other.ID)
	wantAccepted(t, resp)
	eventually(t, "the other tenant's import completes", func() bool { return getImport(t, e.q, theirs.ID).Status == "completed" })
	if got := getImport(t, e.q, second.ID); got.Status != "pending" || got.TotalUnits != 0 {
		t.Errorf("the tenant's second import = %s with %d units counted, want pending and not counted", got.Status, got.TotalUnits)
	}
	if got := getImport(t, e.q, first.ID).Status; got != "processing" {
		t.Errorf("the first import = %s, want processing", got)
	}

	close(finish)
	for _, id := range []int64{first.ID, second.ID} {
		if done := waitImportDone(t, e.q, id); done.Status != "completed" || done.TotalUnits != 3 {
			t.Errorf("import %d = %s with %d units, want completed with 3", id, done.Status, done.TotalUnits)
		}
	}
}

// A waiting import refreshes its row and its spool file, so neither stale
// sweep takes it for one whose process died.
func TestIntegrationTMImportLimit_WaitingImportSurvivesTheSweeps(t *testing.T) {
	e := newXLIFFImportEnv(t)
	defer translationmemory.SetImportRefreshEvery(5 * time.Millisecond)()
	release := translationmemory.HoldImportSlots(longWait)
	defer release()
	imp := e.startTMX(t, tmxUnits(3)+`</body></tmx>`)

	files := spoolFiles(t)
	if len(files) != 1 {
		t.Fatalf("spool files = %v, want the waiting import's", files)
	}
	old := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(files[0], old, old); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(context.Background(), `UPDATE tm_imports SET updated_at = $2 WHERE id = $1`, imp.ID, old); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the row and the spool file are refreshed", func() bool {
		info, err := os.Stat(files[0])
		if err != nil {
			t.Fatal(err)
		}
		return info.ModTime().After(old.Add(time.Hour)) && getImport(t, e.q, imp.ID).UpdatedAt.Time.After(old.Add(time.Hour))
	})
	if err := translationmemory.NewImportSweeper(e.q).HandleSweep(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if got := getImport(t, e.q, imp.ID).Status; got != "pending" || !slices.Equal(spoolFiles(t), files) {
		t.Errorf("after the sweeps: %s, spool %v; want pending with its file", got, spoolFiles(t))
	}

	release()
	if done := waitImportDone(t, e.q, imp.ID); done.Status != "completed" || done.Imported != 3 {
		t.Errorf("import = %s with %d imported, want completed with 3", done.Status, done.Imported)
	}
}

func TestIntegrationTMImportLimit_TooLongAWaitFailsTheImport(t *testing.T) {
	e := newXLIFFImportEnv(t)
	defer translationmemory.HoldImportSlots(10 * time.Millisecond)()
	imp := e.startTMX(t, tmxUnits(3)+`</body></tmx>`)
	done := waitImportDone(t, e.q, imp.ID)
	if done.Status != "failed" || !strings.Contains(*done.ErrorMessage, "busy") || !strings.Contains(*done.ErrorMessage, "upload the file again") {
		t.Errorf("import = %s %q, want failed with the busy message", done.Status, *done.ErrorMessage)
	}
	if n := len(tmRows(t, e.pool, e.tm)); n != 0 {
		t.Errorf("TM holds %d entries, want none", n)
	}
}

// An import whose row was marked failed while it waited does not come back.
func TestIntegrationTMImportLimit_FailedWhileWaitingDoesNotRun(t *testing.T) {
	e := newXLIFFImportEnv(t)
	release := translationmemory.HoldImportSlots(longWait)
	defer release()
	imp := e.startTMX(t, tmxUnits(3)+`</body></tmx>`)
	msg := "swept"
	if err := e.q.UpdateTMImportError(context.Background(), db.UpdateTMImportErrorParams{ID: imp.ID, ErrorMessage: &msg}); err != nil {
		t.Fatal(err)
	}
	release()
	eventually(t, "the spool file is removed", func() bool { return len(spoolFiles(t)) == 0 })
	if got := getImport(t, e.q, imp.ID); got.Status != "failed" {
		t.Errorf("import = %s, want it to stay failed", got.Status)
	}
	if n := len(tmRows(t, e.pool, e.tm)); n != 0 {
		t.Errorf("TM holds %d entries, want none", n)
	}
}

// A waiting XLIFF import keeps its file on disk and reads it again when it
// starts. The result is the one of an import that did not wait.
func TestIntegrationTMImportLimit_WaitingXLIFFIsReadWhenItStarts(t *testing.T) {
	e := newXLIFFImportEnv(t)
	releaseSlots := translationmemory.HoldImportSlots(longWait)
	defer releaseSlots()
	resp, imp := e.upload(t, "done.xlf", xliffForTM, nil)
	wantAccepted(t, resp)
	files := spoolFiles(t)
	if len(files) != 1 || getImport(t, e.q, imp.ID).Status != "pending" {
		t.Fatalf("spool files = %v, want the waiting import's", files)
	}
	// Another word in the file shows that the import reads it only now.
	if err := os.WriteFile(files[0], []byte(strings.Replace(xliffForTM, "Hallo", "Guten Tag", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	releaseSlots()
	done := waitImportDone(t, e.q, imp.ID)
	if done.Status != "completed" || done.Imported != 2 || done.Skipped != 4 || done.TotalUnits != 6 {
		t.Errorf("import = %s imported %d skipped %d total %d, want completed 2/4/6", done.Status, done.Imported, done.Skipped, done.TotalUnits)
	}
	rows := tmRows(t, e.pool, e.tm)
	if len(rows) != 2 || rows[1].tgtText != "Guten Tag" {
		t.Errorf("TM rows = %+v, want 2, the second with the file's text at the start", rows)
	}
}

// An import says processing from the moment it has its slot, with no total
// until its file is counted.
func TestIntegrationTMImportLimit_ProcessingWhileItCounts(t *testing.T) {
	e := newXLIFFImportEnv(t)
	releaseSlots := translationmemory.HoldImportSlots(longWait)
	defer releaseSlots()
	resp, imp := e.upload(t, "done.xlf", xliffForTM, nil)
	wantAccepted(t, resp)
	files := spoolFiles(t)
	if len(files) != 1 {
		t.Fatalf("spool files = %v, want the waiting import's", files)
	}
	// A pipe in the file's place holds the count until the test writes to it.
	if err := os.Remove(files[0]); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(files[0], 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { // ends a count that still waits, when the test failed
		if f, err := os.OpenFile(files[0], os.O_WRONLY|syscall.O_NONBLOCK, 0); err == nil {
			f.Close()
		}
	})
	releaseSlots()
	eventually(t, "the import says processing", func() bool { return getImport(t, e.q, imp.ID).Status == "processing" })
	if got := getImport(t, e.q, imp.ID).TotalUnits; got != 0 {
		t.Errorf("total while it counts = %d, want 0", got)
	}
	if err := os.WriteFile(files[0], []byte(xliffForTM), 0o600); err != nil {
		t.Fatal(err)
	}
	if done := waitImportDone(t, e.q, imp.ID); done.Status != "completed" || done.TotalUnits != 6 {
		t.Errorf("import = %s with %d units, want completed with 6", done.Status, done.TotalUnits)
	}
}
