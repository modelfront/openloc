package worker

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/hibiken/asynq"
	"github.com/prometheus/client_golang/prometheus/testutil"

	"openloc/internal/errtrack"
	"openloc/internal/errtrack/errtracktest"
	"openloc/internal/pipeline"
)

// A panic inside a pre-translation run fails the job on the first attempt: the
// same input panics again on a retry, and a job left running only shows up in
// the stuck-jobs alert an hour later.
func TestPipelineHandlers_PanicFailsTheJob(t *testing.T) {
	handlers := map[string]func(*Handler, *asynq.Task) error{
		TaskPipeline: func(h *Handler, task *asynq.Task) error {
			return h.HandlePipeline(context.Background(), task)
		},
		TaskTranslate: func(h *Handler, task *asynq.Task) error {
			return h.HandleTranslate(context.Background(), task)
		},
	}
	starter := int64(3)
	for taskType, run := range handlers {
		t.Run(taskType, func(t *testing.T) {
			notices := errtracktest.Install(t)
			spy := &spyFailureNotifier{}
			mq := &workerMockQuerier{}
			sp := &stubPipeline{onTranslate: func() {
				var s []int
				_ = s[:3] // a slice bound past the capacity, as in the reported crash
			}}
			h := NewHandler(sp, mq).WithFailureNotifier(spy)
			task := makeTask(taskType, PipelinePayload{
				FileID: 1, SourceLanguage: "en", TargetLanguage: "de",
				JobID: 42, TenantID: 7, TriggeredBy: &starter, Phases: pipeline.TranslatePhases{UseTM: true},
			})

			var err error
			func() {
				defer func() {
					if rec := recover(); rec != nil {
						t.Fatalf("the panic escaped the handler: %v", rec)
					}
				}()
				err = run(h, task)
			}()

			if !errors.Is(err, asynq.SkipRetry) {
				t.Errorf("want asynq.SkipRetry so the same panic is not retried, got %v", err)
			}
			if len(mq.errorCalls) != 1 || mq.errorCalls[0].ID != 42 {
				t.Fatalf("want job 42 marked failed once, got %+v", mq.errorCalls)
			}
			msg := mq.errorCalls[0].ErrorMessage
			if msg == nil || strings.Contains(*msg, "slice bounds") {
				t.Errorf("job error = %v, want a message for the user, not the runtime error", msg)
			}
			if len(spy.got) != 1 {
				t.Errorf("want the failure bell once, got %d", len(spy.got))
			}

			// asynq hands the returned error to the task error handler; the
			// panic must reach Honeybadger once, as a panic with its backtrace
			// and the task's identity, and count for the dead-task alert.
			failedBefore := testutil.ToFloat64(tasksFailed.WithLabelValues(taskType))
			ErrorHandler(nil).HandleError(context.Background(), task, err)
			n := notices.One(t)
			if n.ErrorClass != errtrack.ClassBackgroundPanic {
				t.Errorf("notice class = %q, want %q", n.ErrorClass, errtrack.ClassBackgroundPanic)
			}
			if len(n.Backtrace) == 0 {
				t.Error("want the panic's backtrace on the notice")
			}
			for key, want := range map[string]string{
				"openloc.tenant.id": "7", "user.id": "3", "openloc.task.type": taskType,
				errtrack.ContextEvent: taskType, // ops triage groups notices by this key
			} {
				if got := fmt.Sprint(n.Context[key]); got != want {
					t.Errorf("notice %s = %q, want %q", key, got, want)
				}
			}
			if got := testutil.ToFloat64(tasksFailed.WithLabelValues(taskType)) - failedBefore; got != 1 {
				t.Errorf("tasks_failed_total grew by %v, want 1", got)
			}
		})
	}
}
