package cms_test

import (
	"context"
	"testing"

	"openloc/internal/testutil"
)

// A sync run by the worker, with no request around it, records the
// connector's calls for the connection's org, so they land in its LLM call
// log rather than among the calls made outside any org.
func TestIntegrationCMSSyncCallsAreTheOrgs(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	f := newFixture(t, pool, q, "llmlog")
	c := f.create(t, "Site")
	f.cms.set("a", jsonItem("en/app.json", "v1", "App"))

	if _, err := f.svc.Sync(context.Background(), f.tenantID, c.ID, nil); err != nil {
		t.Fatalf("sync: %v", err)
	}
	calls, _ := f.calls.Snapshot(context.Background())
	if len(calls) == 0 {
		t.Fatal("the sync recorded no connector calls")
	}
	for _, e := range calls {
		if e.TenantID != f.tenantID {
			t.Errorf("call %s %s recorded for org %d, want %d", e.Kind, e.URL, e.TenantID, f.tenantID)
		}
	}
}

// A delivery the sweep runs records the connector's calls for the org too.
func TestIntegrationCMSDeliveryCallsAreTheOrgs(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	f := newFixture(t, pool, q, "llmlogdeliver")
	f.cms.set("a", jsonItem("en/app.json", "v1", "App"))
	c := f.create(t, "Site")
	_, frJob := f.syncedJob(t, c.ID, "fr")
	f.setJobStatus(t, frJob, "completed")

	before, _ := f.calls.Snapshot(context.Background())
	f.sweep(t)
	if len(f.cms.pushed()) != 1 {
		t.Fatalf("the sweep pushed %d deliveries, want 1", len(f.cms.pushed()))
	}
	after, _ := f.calls.Snapshot(context.Background())
	if len(after) <= len(before) {
		t.Fatal("the delivery recorded no connector calls")
	}
	for _, e := range after[:len(after)-len(before)] {
		if e.TenantID != f.tenantID {
			t.Errorf("delivery call %s %s recorded for org %d, want %d", e.Kind, e.URL, e.TenantID, f.tenantID)
		}
	}
}
