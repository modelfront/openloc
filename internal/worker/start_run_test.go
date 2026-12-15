package worker

import (
	"context"
	"errors"
	"testing"

	"github.com/hibiken/asynq"
	"openloc/internal/pipeline"
)

// The start write is the check that keeps a queued run off an archived
// project, so a run whose start write fails does not go ahead: the task fails
// and asynq tries it again.
func TestHandlers_StartRunErrorStopsTheRun(t *testing.T) {
	payload := PipelinePayload{
		FileID: 1, SourceLanguage: "en", TargetLanguage: "de",
		JobID: 42, TenantID: 7, Phases: pipeline.TranslatePhases{UseMT: true},
	}
	cases := []struct {
		name   string
		task   string
		handle func(*Handler, context.Context, *asynq.Task) error
		ran    func(*stubPipeline) bool
	}{
		{"translate", TaskTranslate, (*Handler).HandleTranslate, func(s *stubPipeline) bool { return s.translateCalled }},
		{"pipeline", TaskPipeline, (*Handler).HandlePipeline, func(s *stubPipeline) bool { return s.translateCalled }},
		{"ai step", TaskAIStep, (*Handler).HandleAIStep, func(s *stubPipeline) bool { return s.aiStepCalled }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mq := &workerMockQuerier{startRunErr: errors.New("canceling statement due to lock timeout")}
			sp := &stubPipeline{}
			h := NewHandler(sp, mq)

			err := tc.handle(h, context.Background(), makeTask(tc.task, payload))
			if err == nil {
				t.Fatal("a failed start write must fail the task, so asynq tries it again")
			}
			if tc.ran(sp) {
				t.Error("the run went ahead although its start write failed")
			}
		})
	}
}
