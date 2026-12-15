package portal_test

import (
	"testing"

	"openloc/internal/file"
	"openloc/internal/planlimit"
	"openloc/internal/portal"
	"openloc/internal/testutil"
)

// A request whose file does not fit in the plan's storage is not made: it
// answers with the refusal, and nothing is left behind.
func TestIntegrationPortal_PlanStorageFull(t *testing.T) {
	f := newFixture(t)
	f.enable(nil)
	svc := portal.NewService(f.q, f.pool, nil)

	files := file.NewHandler(f.q, f.pool, f.store, f.queue)
	files.SetPlanLimits(&testutil.PlanLimit{Reached: true})
	_, err := svc.Create(testutil.Ctx(), files, f.tenant, f.req, portal.CreateInput{Source: "en", Targets: []string{"de"},
		Files: []portal.InFile{bytesFile("note.txt", []byte("Hello"))}})
	if msg, ok := planlimit.Message(err); !ok || msg != testutil.PlanLimitMessage {
		t.Fatalf("a request with the storage full: %v, want the refusal", err)
	}
	if n := f.count(`SELECT count(*) FROM projects WHERE tenant_id = $1 AND deleted_at IS NULL`, f.tenant); n != 0 {
		t.Errorf("projects left by a refused request = %d, want 0", n)
	}
	if calls := f.queue.take(); len(calls) != 0 {
		t.Errorf("queued jobs = %d, want 0", len(calls))
	}
}
