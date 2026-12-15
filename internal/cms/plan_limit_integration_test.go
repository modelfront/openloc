package cms_test

import (
	"context"
	"strings"
	"testing"

	"openloc/internal/testutil"
)

// At a plan limit a sync fails with the limit's message, reads nothing from
// the content system and leaves no project. The items are not marked as
// read, so the first sync after the limit is lifted brings them in.
func TestIntegrationCMSSyncAtPlanLimit(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	f := newFixture(t, pool, q, "limit")
	c := f.create(t, "Site")
	f.cms.set("a", jsonItem("en/app.json", "v1", "App"))
	before := f.projectCount(t)

	f.limits.Reached = true
	if _, err := f.svc.Sync(context.Background(), f.tenantID, c.ID, nil); err != nil {
		t.Fatalf("recording the refused sync: %v", err)
	}
	run := f.runs(t, c.ID)[0]
	if run.Status != "failed" || !strings.Contains(run.Error, testutil.PlanLimitMessage) || len(run.Skipped) != 0 {
		t.Fatalf("a sync at the limit = %+v, want failed with the limit's message and nothing skipped", run)
	}
	if got := f.projectCount(t); got != before {
		t.Errorf("projects = %d, want %d: the refused sync made one", got, before)
	}
	if f.cms.fetches != 0 {
		t.Errorf("the refused sync read %d items from the content system, want none", f.cms.fetches)
	}

	f.limits.Reached = false
	after, err := f.svc.Sync(context.Background(), f.tenantID, c.ID, nil)
	if err != nil || after.Status != "succeeded" || after.ItemsChanged != 1 || after.ProjectID == nil {
		t.Fatalf("the sync after the limit was lifted = %+v, %v, want the item brought in", after, err)
	}
}

// A file the plan's storage has no room for is skipped with the plan's
// message; the files that fit still come in. The skipped file is not marked
// as read, so the first sync after there is room brings it in.
func TestIntegrationCMSSyncSkipsAFileThatDoesNotFit(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	f := newFixture(t, pool, q, "room")
	c := f.create(t, "Site")
	f.cms.set("a", jsonItem("en/big.json", "v1", strings.Repeat("A long text. ", 50)))
	f.cms.set("b", jsonItem("en/small.json", "v1", "App"))

	sync := func() runResp {
		t.Helper()
		if _, err := f.svc.Sync(context.Background(), f.tenantID, c.ID, nil); err != nil {
			t.Fatalf("sync: %v", err)
		}
		return f.runs(t, c.ID)[0]
	}
	f.limits.Room = 200
	run := sync()
	if run.ProjectID == nil || run.ItemsChanged != 1 || len(run.Skipped) != 1 ||
		run.Skipped[0].Path != "en/big.json" || run.Skipped[0].Reason != testutil.PlanLimitMessage {
		t.Fatalf("a sync with room for one file = %+v, want the small file in and the big one skipped with the plan's message", run)
	}

	f.limits.Room = 0
	if after := sync(); after.ItemsChanged != 1 || len(after.Skipped) != 0 || after.ProjectID == nil {
		t.Fatalf("the sync after there is room = %+v, want the big file brought in", after)
	}
}
