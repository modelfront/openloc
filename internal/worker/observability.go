package worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/hibiken/asynq"
	"openloc/internal/ai"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/enginehealth"
	"openloc/internal/errtrack"
	"openloc/internal/httputil"
	"openloc/internal/logging"
	"openloc/internal/pipeline"
	"openloc/internal/promexport"
)

// ErrorHandler returns the asynq.ErrorHandler wired into the server in
// cmd/server/main.go.
//
// Only terminal failures are reported. asynq retries on a 1m/2m/4m backoff, so
// reporting every attempt would multiply one broken task into four notices —
// and Honeybadger counts every occurrence with no server-side dedup, against a
// quota shared with every other service in the org. Transient attempts are
// logged and left alone; the notice fires when retries are exhausted, or
// immediately for a panic, which no retry will fix. A failure the user fixes
// (userFacing) is logged, never reported: the job already shows it to them.
//
// Deliberately no honeybadger.Monitor() in the task handlers themselves:
// Monitor re-panics by design, asynq's own recovery converts that into an error
// which arrives here with IsPanicError true, and the panic would be reported
// twice. This handler alone is sufficient.
//
// q resolves the triggering user's email for the notice (user_id + user_email
// in Honeybadger, matching the HTTP paths). Nil-safe like the other optional
// worker wiring: a nil querier skips the email, never the notice.
func ErrorHandler(q db.Querier) asynq.ErrorHandler {
	return asynq.ErrorHandlerFunc(func(ctx context.Context, t *asynq.Task, err error) {
		reportTaskError(ctx, q, t, err)
	})
}

// tasksFailed counts the tasks that failed for good through our own fault,
// the ones that also send a notice. The dead-task alert reads it: asynq trims
// its archived set, so that set's size cannot tell a new failure apart.
var tasksFailed = promexport.NewCounterVec("tasks_failed_total",
	"Background tasks that failed for good through our own fault, by task type.", "task")

// longRunsStarted counts the pipeline, translate and QE+APE runs that began to
// work, and longRunsHeldBack each time the tenant limit sent one back to wait.
// An alert reads both: runs held back while none starts are stuck.
var (
	longRunsStarted = promexport.NewCounter("long_runs_started_total",
		"Pre-translation and AI step runs that started.")
	longRunsHeldBack = promexport.NewCounter("long_runs_held_back_total",
		"Times a pre-translation or AI step run was sent back to wait by the tenant limit.")
)

// FailureSeries is asynq middleware that makes a task type's tasks_failed
// series exist at 0 from its first run on this replica. Prometheus reads a
// series born at 1 as no increase, so without it the first failure of a type
// after a restart would not alert. Any failure for good of a type before the
// first scrape after that type's first run on this replica is still missed;
// its notice is not.
func FailureSeries(next asynq.Handler) asynq.Handler {
	return asynq.HandlerFunc(func(ctx context.Context, t *asynq.Task) error {
		tasksFailed.WithLabelValues(t.Type())
		return next.ProcessTask(ctx, t)
	})
}

// withTaskScope gives ctx a scope carrying the task's identity. Tasks run on
// their own goroutines from a background context, so there is no request
// scope to inherit; this one puts the identity on the log lines and the
// notice. Zero ids are left out.
func withTaskScope(ctx context.Context, taskType string, tenantID, triggeredBy int64) (context.Context, *logging.Scope) {
	ctx, scope := logging.WithScope(ctx)
	scope.Set(logging.TaskType(taskType))
	if tenantID != 0 {
		scope.Set(logging.TenantID(tenantID))
	}
	if triggeredBy != 0 {
		scope.Set(logging.UserID(triggeredBy))
	}
	if id, ok := asynq.GetTaskID(ctx); ok {
		scope.Set(logging.Label("task_id", id))
	}
	return ctx, scope
}

func reportTaskError(ctx context.Context, q db.Querier, t *asynq.Task, err error) {
	// A task waiting for a busy resource has not failed: asynq retries it
	// without counting an attempt, however many it used before.
	if errors.Is(err, ErrWaiting) {
		return
	}
	retried, _ := asynq.GetRetryCount(ctx)
	maxRetry, _ := asynq.GetMaxRetry(ctx)
	isPanic := asynq.IsPanicError(err)
	terminal := terminalFailure(retried, maxRetry, err)

	tenantID, triggeredBy := identityFromPayload(t.Payload())
	ctx, scope := withTaskScope(ctx, t.Type(), tenantID, triggeredBy)

	if !terminal {
		logging.Warn(ctx, err, "task failed, will retry", "worker-task-retry",
			logging.Label("retry", fmt.Sprintf("%d/%d", retried, maxRetry)))
		return
	}

	// The user already sees this failure on the job, with what to fix; a
	// notice is for our own faults.
	if !isPanic && userFacing(err) {
		logging.Warn(ctx, err, fmt.Sprintf("task %s failed for a reason the user fixes", t.Type()), "worker-task-failed-user")
		return
	}

	// A recovered panic was logged and reported, with its backtrace, where it
	// was recovered; it still counts for the dead-task alert.
	if errors.As(err, new(recoveredPanic)) {
		tasksFailed.WithLabelValues(t.Type()).Inc()
		return
	}

	// Terminal only: resolve the triggering user's email for the notice
	// (user_email next to user_id in Honeybadger, matching the HTTP paths).
	// Best-effort — a failed lookup drops the email, never the notice. GetUser
	// is unscoped by design: triggered_by comes from a server-generated payload
	// (never a client), same justification as the worker's audit events.
	if q != nil && triggeredBy != 0 {
		lookupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if u, uErr := q.GetUser(lookupCtx, triggeredBy); uErr == nil {
			scope.SetUserEmail(u.Email)
		}
	}

	tasksFailed.WithLabelValues(t.Type()).Inc()

	action := "worker-task-failed"
	message := fmt.Sprintf("task %s failed permanently after %d retries", t.Type(), retried)
	if isPanic {
		action = "worker-task-panic"
		message = fmt.Sprintf("task %s panicked", t.Type())
	}

	logging.Error(ctx, err, message, action)
	errtrack.Capture(ctx, err, errtrack.CaptureOptions{
		Class:     errtrack.ClassWorkerTaskFail,
		Message:   message,
		Subsystem: "worker",
		Event:     t.Type(),
	})
}

// userFacing reports whether err is the user's to fix: a message for them
// (missing configuration, an unsupported pair), an engine that cannot run, or
// a vendor refusing their key, plan or request rate. A vendor outage is not:
// it may be our integration. Neither is an engine whose integration this
// server has not installed: only its administrator fixes that.
func userFacing(err error) bool {
	if _, ok := httputil.AsClientError(err); ok {
		return true
	}
	if _, ok := httputil.AsConflictError(err); ok {
		return true
	}
	if _, ok := httputil.AsForbiddenError(err); ok {
		return true
	}
	var unusable *pipeline.EngineUnusableError
	if errors.As(err, &unusable) {
		return unusable.Reason != enginehealth.NotInstalled
	}
	var pe *ai.ProviderError
	return errors.As(err, &pe) && pe.UserFixable()
}

// terminalFailure reports whether asynq is done with a task that returned err
// on its retried-th retry. A SkipRetry error ends it on any attempt.
func terminalFailure(retried, maxRetry int, err error) bool {
	return asynq.IsPanicError(err) || errors.Is(err, asynq.SkipRetry) || retried >= maxRetry
}

// identityFromPayload pulls tenant_id and triggered_by out of any task payload.
// Every payload type carries tenant_id under that JSON key (PipelinePayload,
// AnalysisPayload) and every handler already validates it non-zero, so one
// shared shape covers all task types without a switch that would need editing
// per new task. triggered_by is optional (system-triggered tasks omit it).
//
// Returns zeros on any decode failure: a notice with a missing identity is far
// better than no notice at all.
func identityFromPayload(payload []byte) (tenantID, triggeredBy int64) {
	var p struct {
		TenantID    int64  `json:"tenant_id"`
		TriggeredBy *int64 `json:"triggered_by"`
	}
	if err := json.Unmarshal(payload, &p); err != nil {
		return 0, 0
	}
	if p.TriggeredBy != nil {
		triggeredBy = *p.TriggeredBy
	}
	return p.TenantID, triggeredBy
}
