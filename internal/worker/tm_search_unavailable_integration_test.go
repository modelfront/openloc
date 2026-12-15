package worker_test

import (
	"context"
	"errors"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/tmsearch"
	"openloc/internal/worker"
)

// A pre-translation whose TM search cannot run is retried, and fails with the
// user's message once the attempts run out: never "finished" with the fuzzy
// matches silently missing.
func TestIntegrationWorkerTMSearchUnavailableFailsTheJob(t *testing.T) {
	f := newRetryFixture(t)
	job, task := f.job(t, "tm-down.txt", worker.TaskPipeline)
	down := tmsearch.Unavailable(errors.New("dial tcp: connection refused"))
	fake := &scriptedPipeline{results: []scriptedResult{{err: down}, {err: down}}}
	handle := worker.NewHandler(fake, f.q).HandlePipeline

	if err := deliver(t, handle, task, false, false); err == nil {
		t.Fatal("first attempt: no error, want asynq to retry it")
	}
	if status, msg := jobState(t, f, job.ID); status == "failed" || msg != tmsearch.UnavailableMessage {
		t.Fatalf("after a retried attempt: status %q, message %q; want retrying with the message", status, msg)
	}
	if err := deliver(t, handle, task, true, true); err == nil {
		t.Fatal("last attempt: no error")
	}
	if status, msg := jobState(t, f, job.ID); status != "failed" || msg != tmsearch.UnavailableMessage {
		t.Fatalf("after the last attempt: status %q, message %q; want failed with %q", status, msg, tmsearch.UnavailableMessage)
	}
}

func jobState(t *testing.T, f retryFixture, jobID int64) (status, message string) {
	t.Helper()
	j, err := f.q.GetJobTenant(context.Background(), db.GetJobTenantParams{ID: jobID, TenantID: f.tenant.ID})
	if err != nil {
		t.Fatal(err)
	}
	if j.ErrorMessage != nil {
		message = *j.ErrorMessage
	}
	return string(j.Status), message
}
