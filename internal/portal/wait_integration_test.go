package portal_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"openloc/internal/notification"
	"openloc/internal/planlimit"
	"openloc/internal/testutil"
	"openloc/internal/worker"
)

// dayUsed is a plan past its processed words whose day's allowance is used.
type dayUsed struct{}

func (dayUsed) BulkWords(context.Context, int64) (planlimit.DayWords, error) { return dayUsed{}, nil }
func (dayUsed) Take(context.Context, int64) (bool, error)                    { return false, nil }
func (dayUsed) HasRoom(context.Context) (bool, error)                        { return false, nil }
func (dayUsed) GiveBack(context.Context, int64)                              {}

// A request whose translation waits for the plan's next day is still
// running for its customer: not failed, and no notice yet. When the kept run
// goes on and finishes, the request is done and the one notice is sent.
func TestIntegrationPortalRequestThatWaitsIsStillRunning(t *testing.T) {
	f := newFixture(t)
	f.withNotices()
	f.enable(nil)
	rec := f.uploadFiles([]testutil.UploadFile{txt("a.txt", "First file.")}, []string{"fr"})
	testutil.AssertStatus(t, rec, http.StatusCreated)
	id := decodeRequest(t, rec).ID

	f.allowance = dayUsed{}
	f.run()
	got := decodeRequest(t, f.asReq("GET", path("/api/portal/requests/%d", id), nil))
	if langs := got.languages(); got.Status != "running" || len(langs) != 1 || langs[0].Status != "running" {
		t.Fatalf("request = %q with languages %+v, want running", got.Status, langs)
	}
	if got := f.notices(f.req); len(got) != 0 {
		t.Fatalf("customer notices while the request waits = %v, want none", got)
	}

	var raw []byte
	if err := f.pool.QueryRow(context.Background(), `SELECT payload FROM job_waits WHERE tenant_id = $1`, f.tenant).Scan(&raw); err != nil {
		t.Fatalf("the kept run: %v", err)
	}
	var kept worker.PipelinePayload
	if err := json.Unmarshal(raw, &kept); err != nil {
		t.Fatal(err)
	}
	f.allowance = nil
	f.runJob(kept, false)
	if got := decodeRequest(t, f.asReq("GET", path("/api/portal/requests/%d", id), nil)); got.Status != "done" {
		t.Fatalf("request status after the run went on = %q, want done", got.Status)
	}
	if got := f.notices(f.req); len(got) != 1 || got[0] != string(notification.EventPortalRequestReady) {
		t.Fatalf("customer notices = %v, want one %s", got, notification.EventPortalRequestReady)
	}
}
