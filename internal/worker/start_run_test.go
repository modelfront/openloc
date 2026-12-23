package worker

import (
	"context"
	"errors"
	"testing"

	"github.com/hibiken/asynq"
	"github.com/prometheus/client_golang/prometheus/testutil"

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

// Each kind of run is counted when it starts. One whose start write fails, or
// that was stopped before it began, is not; one the tenant limit holds back
// counts as held back only.
func TestHandlers_CountTheRunsThatStart(t *testing.T) {
	setLastAttempt(t, false)
	payload := PipelinePayload{
		FileID: 1, SourceLanguage: "en", TargetLanguage: "de",
		JobID: 42, TenantID: 7, Phases: pipeline.TranslatePhases{UseMT: true},
	}
	for name, handle := range map[string]func(*Handler, context.Context, *asynq.Task) error{
		TaskTranslate: (*Handler).HandleTranslate,
		TaskPipeline:  (*Handler).HandlePipeline,
		TaskAIStep:    (*Handler).HandleAIStep,
	} {
		for _, tc := range []struct {
			what              string
			q                 *workerMockQuerier
			limited           bool
			wantErr           bool
			started, heldBack float64
		}{
			{what: "started", q: &workerMockQuerier{}, started: 1},
			{what: "with a failed start write", q: &workerMockQuerier{startRunErr: errors.New("lock timeout")}, wantErr: true},
			{what: "stopped before it began", q: &workerMockQuerier{stopRequestedJobIDs: map[int64]struct{}{42: {}}}},
			{what: "held back", limited: true, wantErr: true, heldBack: 1},
		} {
			t.Run(name+" "+tc.what, func(t *testing.T) {
				h := NewHandler(&stubPipeline{}, tc.q)
				if tc.limited {
					h = NewHandler(&stubPipeline{}, nil).WithTenantLimit(4, 1)
					release, err := h.tenantSlots.Acquire(context.Background(), payload.TenantID, 1)
					if err != nil {
						t.Fatal(err)
					}
					defer release()
				}
				started, heldBack := testutil.ToFloat64(longRunsStarted), testutil.ToFloat64(longRunsHeldBack)
				if err := handle(h, context.Background(), makeTask(name, payload)); (err != nil) != tc.wantErr {
					t.Fatalf("run = %v, want an error: %v", err, tc.wantErr)
				}
				if got := testutil.ToFloat64(longRunsStarted) - started; got != tc.started {
					t.Errorf("started counter moved by %v, want %v", got, tc.started)
				}
				if got := testutil.ToFloat64(longRunsHeldBack) - heldBack; got != tc.heldBack {
					t.Errorf("held back counter moved by %v, want %v", got, tc.heldBack)
				}
			})
		}
	}
}
