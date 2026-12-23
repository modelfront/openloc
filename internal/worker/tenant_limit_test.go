package worker

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/hibiken/asynq"
)

// blockedRuns is a pipeline whose runs start and then wait for finish.
type blockedRuns struct {
	stubPipeline
	started chan struct{}
	finish  chan struct{}
}

func newBlockedRuns() *blockedRuns {
	b := &blockedRuns{started: make(chan struct{}, 8), finish: make(chan struct{})}
	wait := func() { b.started <- struct{}{}; <-b.finish }
	b.onTranslate, b.onAIStep = wait, wait
	return b
}

func setLastAttempt(t *testing.T, last bool) {
	t.Helper()
	t.Cleanup(SetLastAttemptForTest(last))
}

func limitTask(taskType string, tenantID int64) *asynq.Task {
	return makeTask(taskType, PipelinePayload{FileID: 1, JobID: 42, TenantID: tenantID, SourceLanguage: "en", TargetLanguage: "de"})
}

// start runs a pipeline task of the tenant and returns once it holds a worker,
// or its error when it ended without running.
func (b *blockedRuns) start(h *Handler, tenantID int64, done chan<- error) error {
	ended := make(chan error, 1)
	go func() {
		err := h.HandlePipeline(context.Background(), limitTask(TaskPipeline, tenantID))
		ended <- err
		done <- err
	}()
	select {
	case <-b.started:
		return nil
	case err := <-ended:
		return fmt.Errorf("the run ended without starting: %w", err)
	}
}

func TestTenantLimit_HoldsBackEveryKindOfRunAndReleasesOnReturn(t *testing.T) {
	setLastAttempt(t, false)
	runs := newBlockedRuns()
	h := NewHandler(runs, nil).WithTenantLimit(4, 2)
	done := make(chan error, 8)
	for range 2 {
		if err := runs.start(h, 7, done); err != nil {
			t.Fatal(err)
		}
	}

	idle := &stubPipeline{}
	third := NewHandler(idle, nil)
	third.tenantSlots = h.tenantSlots
	kinds := map[string]func(context.Context, *asynq.Task) error{
		TaskPipeline: third.HandlePipeline, TaskTranslate: third.HandleTranslate, TaskAIStep: third.HandleAIStep,
	}
	for taskType, handle := range kinds {
		err := handle(context.Background(), limitTask(taskType, 7))
		if !errors.Is(err, ErrTenantLimit) || IsFailure(err) {
			t.Errorf("%s over the limit = %v, want ErrTenantLimit that counts no attempt", taskType, err)
		}
	}
	if idle.translateCalled || idle.aiStepCalled {
		t.Error("a run over the limit reached the pipeline")
	}
	if err := runs.start(h, 8, done); err != nil {
		t.Errorf("another tenant: %v", err)
	}

	close(runs.finish)
	for range 3 {
		if err := <-done; err != nil {
			t.Errorf("run: %v", err)
		}
	}
	for taskType, handle := range kinds {
		// More rounds than places, so a run that keeps its place shows.
		for range 3 {
			if err := handle(context.Background(), limitTask(taskType, 7)); err != nil {
				t.Errorf("%s after the others ended: %v", taskType, err)
			}
		}
	}
}

func TestTenantLimit_OffLetsOneTenantFillThePool(t *testing.T) {
	setLastAttempt(t, false)
	runs := newBlockedRuns()
	h := NewHandler(runs, nil).WithTenantLimit(4, 0)
	done := make(chan error, 4)
	for i := range 4 {
		if err := runs.start(h, 7, done); err != nil {
			t.Fatalf("run %d: %v", i+1, err)
		}
	}
	close(runs.finish)
	for range 4 {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
}

// asynq archives a task on its last attempt whatever the error, so holding it
// back would lose the run.
func TestTenantLimit_LastAttemptRunsOverTheLimit(t *testing.T) {
	setLastAttempt(t, true)
	h := NewHandler(&stubPipeline{}, nil).WithTenantLimit(4, 1)
	release, err := h.tenantSlots.Acquire(context.Background(), 7, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	sp := &stubPipeline{}
	h.pipeline = sp
	if err := h.HandlePipeline(context.Background(), limitTask(TaskPipeline, 7)); err != nil || !sp.translateCalled {
		t.Errorf("last attempt over the limit: err = %v, ran = %v; want it to run", err, sp.translateCalled)
	}
}

func TestRetryDelay(t *testing.T) {
	for retried, want := range []time.Duration{time.Minute, 2 * time.Minute, 4 * time.Minute} {
		for _, err := range []error{errors.New("boom"), fmt.Errorf("every slot is taken: %w", ErrWaiting)} {
			if got := RetryDelay(retried, err, nil); got != want {
				t.Errorf("RetryDelay(%d, %v) = %v, want %v", retried, err, got, want)
			}
		}
	}
	seen := map[time.Duration]bool{}
	for range 200 {
		d := RetryDelay(3, fmt.Errorf("run: %w", ErrTenantLimit), nil)
		if d < 20*time.Second || d > 40*time.Second {
			t.Fatalf("delay over the tenant limit = %v, want 20 to 40 s", d)
		}
		seen[d] = true
	}
	if len(seen) < 2 {
		t.Error("the delay over the tenant limit has no spread")
	}
}
