package notification_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"testing"
	"time"

	db "openloc/internal/database/sqlcgen"
	notif "openloc/internal/notification"
	"openloc/internal/testutil"
)

// vendorLookupDownQuerier fails the vendor managers' reminder lookup.
type vendorLookupDownQuerier struct {
	db.Querier
	err error
}

func (q vendorLookupDownQuerier) ListVendorTasksDueSoon(context.Context) ([]db.ListVendorTasksDueSoonRow, error) {
	return nil, q.err
}

// A failed vendor reminder lookup fails the run: the job reminders still go
// out, the error comes back so asynq retries the task, and /health/scheduler
// does not count the run.
func TestScheduled_VendorLookupFailure_FailsTheRun(t *testing.T) {
	_, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()

	userID, _ := seedDeadlineFixture(t, q, 12*time.Hour)
	down := errors.New("vendor lookup down")
	sender := &spySender{}
	handler := notif.NewScheduledHandler(vendorLookupDownQuerier{Querier: q, err: down}, notif.NewService(q, sender))

	if err := handler.HandleDeadlineCheck(context.Background(), nil); !errors.Is(err, down) {
		t.Fatalf("HandleDeadlineCheck returned %v, want the vendor lookup error", err)
	}
	if got := countDeadlineNotifsForUser(t, q, userID); got != 1 {
		t.Errorf("job deadline notifications = %d, want 1 (sent before the vendor lookup)", got)
	}

	rec := httptest.NewRecorder()
	handler.HandleHealth(rec, httptest.NewRequest("GET", "/health/scheduler", nil))
	var resp map[string]any
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp["last_run_at"] != nil {
		t.Errorf("last_run_at = %v after a failed run, want nil", resp["last_run_at"])
	}
}
