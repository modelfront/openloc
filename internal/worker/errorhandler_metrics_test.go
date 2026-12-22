package worker_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/hibiken/asynq"

	"openloc/internal/errtrack/errtracktest"
	"openloc/internal/httputil"
	"openloc/internal/pipeline"
	"openloc/internal/promexport"
	"openloc/internal/worker"
)

// failedSeries reads openloc_tasks_failed_total for one task type from the
// registry /metrics serves, and whether that series exists at all.
func failedSeries(t *testing.T, task string) (float64, bool) {
	t.Helper()
	families, err := promexport.Registry().Gather()
	if err != nil {
		t.Fatalf("gather: %v", err)
	}
	for _, fam := range families {
		if fam.GetName() != "openloc_tasks_failed_total" {
			continue
		}
		for _, m := range fam.GetMetric() {
			for _, l := range m.GetLabel() {
				if l.GetName() == "task" && l.GetValue() == task {
					return m.GetCounter().GetValue(), true
				}
			}
		}
	}
	return 0, false
}

func failedForGood(t *testing.T, task string) float64 {
	t.Helper()
	v, _ := failedSeries(t, task)
	return v
}

// A task type's failure series exists at 0 from the type's first run, before
// any failure: Prometheus reads a series born at 1 as no increase, so the
// first failure after a restart would not alert.
func TestFailureSeries_StartsEachTaskTypeAtZero(t *testing.T) {
	const task = "metrics-test:first-run"
	if _, ok := failedSeries(t, task); ok {
		t.Fatalf("series %s exists before the task ran", task)
	}
	// The wrapped handler runs and its error comes back: asynq retries and
	// reports a failure only through that error.
	ran, boom := false, errors.New("handler failed")
	h := worker.FailureSeries(asynq.HandlerFunc(func(context.Context, *asynq.Task) error { ran = true; return boom }))
	if err := h.ProcessTask(context.Background(), asynq.NewTask(task, nil)); !errors.Is(err, boom) {
		t.Errorf("ProcessTask = %v, want the handler's error", err)
	}
	if !ran {
		t.Error("the wrapped handler did not run")
	}
	if v, ok := failedSeries(t, task); !ok || v != 0 {
		t.Errorf("series after a first run = %v (exists %v), want 0", v, ok)
	}
}

// A task waiting for a busy resource is neither counted nor reported, even
// past its last attempt: it has not failed.
func TestErrorHandler_WaitingIsNotAFailure(t *testing.T) {
	rec := errtracktest.Install(t)
	const task = "metrics-test:waiting"
	before := failedForGood(t, task)

	// A bare context has no retry metadata: any failure would be terminal.
	worker.ErrorHandler(nil).HandleError(context.Background(), asynq.NewTask(task, []byte(`{"tenant_id":1}`)),
		fmt.Errorf("every slot is taken: %w", worker.ErrWaiting))

	if got := failedForGood(t, task) - before; got != 0 {
		t.Errorf("a waiting task counted %v, want 0", got)
	}
	if rec.Len() != 0 {
		t.Errorf("notices = %d, want 0", rec.Len())
	}
}

// A task that fails for good through our own fault counts in
// openloc_tasks_failed_total by task type, the number the dead-task alert
// reads; one the user fixes does not, as it sends no notice either.
func TestErrorHandler_CountsTasksThatFailedForGood(t *testing.T) {
	errtracktest.Install(t)
	const ours, users = "metrics-test:ours", "metrics-test:user"
	beforeOurs, beforeUsers := failedForGood(t, ours), failedForGood(t, users)

	// A bare context has no retry metadata, so each failure is terminal.
	h := worker.ErrorHandler(nil)
	h.HandleError(context.Background(), asynq.NewTask(ours, []byte(`{"tenant_id":1}`)), errors.New("get project: connection reset"))
	h.HandleError(context.Background(), asynq.NewTask(users, []byte(`{"tenant_id":1}`)),
		fmt.Errorf("%w: %w", pipeline.Permanent(httputil.NewClientError("No TM configured")), asynq.SkipRetry))

	if got := failedForGood(t, ours) - beforeOurs; got != 1 {
		t.Errorf("our failure counted %v, want 1", got)
	}
	if got := failedForGood(t, users) - beforeUsers; got != 0 {
		t.Errorf("a failure the user fixes counted %v, want 0", got)
	}
}
