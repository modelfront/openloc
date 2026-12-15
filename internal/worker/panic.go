package worker

import (
	"context"
	"fmt"

	"openloc/internal/errtrack"
	"openloc/internal/logging"
	"openloc/internal/pipeline"
)

// recoveredPanic is a run that panicked. Its message is what the job shows;
// the panic value and backtrace went to the log and the notice where it was
// recovered.
type recoveredPanic struct{}

func (recoveredPanic) Error() string {
	return "the run stopped on an internal error; it was reported to us"
}

// translateFile runs the pipeline and turns a panic into a permanent failure,
// so the job fails on the first attempt instead of staying "in progress": the
// same input panics again on every retry. The notice is sent here, from the
// deferred recover, because only here does the backtrace still exist.
func (h *Handler) translateFile(ctx context.Context, taskType string, p PipelinePayload, onProgress pipeline.ProgressFunc, phases pipeline.TranslatePhases) (o pipeline.TranslateOutcome, err error) {
	defer func() {
		if rec := recover(); rec != nil {
			var triggeredBy int64
			if p.TriggeredBy != nil {
				triggeredBy = *p.TriggeredBy
			}
			ctx, _ := withTaskScope(ctx, taskType, p.TenantID, triggeredBy)
			logging.Error(ctx, nil, fmt.Sprintf("pre-translation panicked: %v", rec), "worker-run-panic", logging.JobID(p.JobID))
			errtrack.CapturePanic(ctx, rec, "worker", taskType)
			err = pipeline.Permanent(recoveredPanic{})
		}
	}()
	return h.pipeline.TranslateFile(ctx, p.TenantID, p.FileID, p.SourceLanguage, p.TargetLanguage, onProgress, phases)
}
