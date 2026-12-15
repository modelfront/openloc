package ai

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"sync"
	"testing"
	"time"

	"openloc/internal/segmentprompt"
	"openloc/pkg/extsdk"
)

// A bigger batch, or one with a context message, gets longer before its call
// times out.
func TestCallTimeout_GrowsWithTheBatch(t *testing.T) {
	for _, tc := range []struct {
		segments    int
		withContext bool
		want        time.Duration
	}{
		{1, false, 60 * time.Second},
		{DefaultBatchSegments, false, 60 * time.Second},
		{20, false, 100 * time.Second},
		{20, true, 130 * time.Second},
		{MaxBatchSegments, true, 170 * time.Second},
	} {
		if got := callTimeout(tc.segments, tc.withContext); got != tc.want {
			t.Errorf("callTimeout(%d, %v) = %v, want %v", tc.segments, tc.withContext, got, tc.want)
		}
	}
}

// Each request runs under the deadline for its own batch: its size, and
// whether it carries a context message.
func TestComplete_RunsUnderTheBatchDeadline(t *testing.T) {
	var mu sync.Mutex
	var left []time.Duration
	fe := &fakeEngines{reply: func(ctx context.Context, _ string, in extsdk.CompleteRequest) (extsdk.CompleteResponse, error) {
		deadline, ok := ctx.Deadline()
		if !ok {
			t.Error("a request must run under a deadline")
		}
		mu.Lock()
		left = append(left, time.Until(deadline))
		mu.Unlock()
		return textReply(targetsX(segsOf(t, in), in)), nil
	}}
	tr := newTestClient(fe)
	var asked []string
	tr.callTimeout = func(segments int, withContext bool) time.Duration {
		mu.Lock()
		asked = append(asked, fmt.Sprint(segments, withContext))
		mu.Unlock()
		return time.Hour
	}
	document := PlanDocument(segmentprompt.Context{Mode: segmentprompt.DocumentFile}, doc(20))
	if _, err := tr.TranslateBatch(context.Background(), TranslateConfig{
		Provider: ProviderClaude, Model: "claude-sonnet-5", APIKey: "k", Document: document,
	}, translateRows(3)); err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(asked) != "[3 true]" {
		t.Errorf("deadline asked for %v, want one 3-segment batch with context", asked)
	}
	if len(left) != 1 || left[0] < 59*time.Minute {
		t.Errorf("the request's deadline left %v, want the batch's hour", left)
	}
}

// The row's batch caps decide how many requests a run costs, and never reach
// the integration: they are the host's, not model parameters.
func TestTranslateBatch_RowBatchSizeDecidesRequests(t *testing.T) {
	fe := answering(t, targetsX)
	in := make([]string, 7)
	for i := range in {
		in[i] = fmt.Sprintf("s%d", i)
	}
	if _, err := newTestClient(fe).TranslateBatch(context.Background(), TranslateConfig{
		Provider: ProviderOpenAI, Model: testOpenAIModel, APIKey: "sk-test",
		Settings: Settings{ParamKeyBatchSegments: float64(3), ParamKeyBatchChars: float64(20000), "temperature": 0.2},
	}, texts(in...)); err != nil {
		t.Fatal(err)
	}
	var sizes []int
	for _, r := range fe.requests() {
		sizes = append(sizes, r.in.Segments)
		if _, ok := r.in.ModelSettings[ParamKeyBatchSegments]; ok {
			t.Errorf("batch settings reached the integration: %v", r.in.ModelSettings)
		}
		if _, ok := r.in.ModelSettings[ParamKeyBatchChars]; ok {
			t.Errorf("batch settings reached the integration: %v", r.in.ModelSettings)
		}
	}
	sort.Ints(sizes)
	if fmt.Sprint(sizes) != "[1 3 3]" {
		t.Errorf("7 segments at 3 per request → want batches [1 3 3], got %v", sizes)
	}
}

func TestBatchLimits_DefaultsAndClamps(t *testing.T) {
	for name, tc := range map[string]struct {
		s               Settings
		segments, chars int
	}{
		"unset":         {nil, DefaultBatchSegments, DefaultBatchChars},
		"set":           {Settings{ParamKeyBatchSegments: float64(4), ParamKeyBatchChars: float64(5000)}, 4, 5000},
		"over the max":  {Settings{ParamKeyBatchSegments: float64(99), ParamKeyBatchChars: float64(1e6)}, MaxBatchSegments, MaxBatchChars},
		"under the min": {Settings{ParamKeyBatchSegments: float64(0), ParamKeyBatchChars: float64(10)}, DefaultBatchSegments, DefaultBatchChars},
	} {
		segs, chars := BatchLimits(tc.s)
		if segs != tc.segments || chars != tc.chars {
			t.Errorf("%s: got %d/%d, want %d/%d", name, segs, chars, tc.segments, tc.chars)
		}
	}
}

// Every listed model is offered the batch caps after its own parameters, with
// their defaults, so the form can show the batch size in use.
func TestCatalogModels_OfferBatchLimits(t *testing.T) {
	fe := &fakeEngines{models: map[string][]extsdk.Model{ProviderClaude: {
		{ID: "claude-sonnet-5", Params: []extsdk.ParamDef{{Key: "effort", Type: extsdk.ParamEnum}}},
	}}}
	c := NewCatalog(fe, stubKeys{}, DefaultModelLimit)
	ms := c.Models(context.Background(), 1, ProviderClaude)
	if len(ms) != 1 {
		t.Fatalf("want 1 model, got %d", len(ms))
	}
	var keys []string
	defaults := map[string]float64{}
	for _, p := range ms[0].Params {
		keys = append(keys, p.Key)
		if p.Default != nil {
			defaults[p.Key] = *p.Default
		}
	}
	if fmt.Sprint(keys) != fmt.Sprint([]string{"effort", ParamKeyBatchSegments, ParamKeyBatchChars}) {
		t.Errorf("params = %v, want the model's own, then the batch caps", keys)
	}
	if defaults[ParamKeyBatchSegments] != DefaultBatchSegments || defaults[ParamKeyBatchChars] != DefaultBatchChars {
		t.Errorf("batch defaults = %v", defaults)
	}
}

// timeoutOnce blocks the first request until its deadline passes and answers
// the rest; it records every request.
func timeoutOnce(t *testing.T) *fakeEngines {
	var mu sync.Mutex
	n := 0
	return &fakeEngines{reply: func(ctx context.Context, _ string, in extsdk.CompleteRequest) (extsdk.CompleteResponse, error) {
		mu.Lock()
		n++
		first := n == 1
		mu.Unlock()
		if first {
			<-ctx.Done() // no answer until the client gives up
			return extsdk.CompleteResponse{}, ctx.Err()
		}
		segs := segsOf(t, in)
		objects := make([]string, len(segs))
		for i, seg := range segs {
			objects[i] = `{"id":"` + seg.ID + `","target":"t-` + seg.ID + `"}`
		}
		return textReply(resultsReply(objects...)), nil
	}}
}

// A batch whose call timed out is sent once more before the run gives up: a
// provider's first answer to a new request shape can be slow, and the second
// usually comes at once. The retry is the very same request, and each result
// lands on its own segment.
func TestTranslateBatch_RetriesATimedOutCallOnce(t *testing.T) {
	fe := timeoutOnce(t)
	tr := newTestClient(fe)
	tr.callTimeout = func(int, bool) time.Duration { return 300 * time.Millisecond }
	rows := translateRows(3)
	got, err := tr.TranslateBatch(context.Background(), TranslateConfig{Provider: ProviderClaude, Model: "claude-sonnet-5", APIKey: "k"}, rows)
	if err != nil {
		t.Fatalf("a call that timed out once must succeed on its retry: %v", err)
	}
	for i, row := range rows {
		if want := "t-" + row.ID; got[i].Text != want {
			t.Errorf("row %s got %q, want %q: a result landed on another segment", row.ID, got[i].Text, want)
		}
	}
	reqs := fe.requests()
	if len(reqs) != 2 {
		t.Fatalf("provider calls = %d, want the timed-out one and one retry", len(reqs))
	}
	if !reflect.DeepEqual(reqs[0].in, reqs[1].in) {
		t.Errorf("the retry must be the same request:\n%+v\n---\n%+v", reqs[0].in, reqs[1].in)
	}
}

// A second timeout fails the batch: one retry, not a loop.
func TestTranslateBatch_GivesUpAfterTheRetryTimesOut(t *testing.T) {
	fe := &fakeEngines{reply: func(ctx context.Context, _ string, _ extsdk.CompleteRequest) (extsdk.CompleteResponse, error) {
		<-ctx.Done()
		return extsdk.CompleteResponse{}, ctx.Err()
	}}
	tr := newTestClient(fe)
	tr.callTimeout = func(int, bool) time.Duration { return 300 * time.Millisecond }
	_, err := tr.TranslateBatch(context.Background(), TranslateConfig{Provider: ProviderClaude, Model: "claude-sonnet-5", APIKey: "k"}, translateRows(3))
	var pe *ProviderError
	if !errors.As(err, &pe) || !pe.TimedOut {
		t.Fatalf("err = %v, want a timed-out ProviderError", err)
	}
	if n := len(fe.requests()); n != 2 {
		t.Errorf("provider calls = %d, want the call and one retry", n)
	}
}

// A timed-out batch is not retried once another batch has failed the call:
// the run fails anyway, and the retry would cost a request and a deadline.
func TestTranslateBatch_NoRetryAfterTheCallFailed(t *testing.T) {
	var mu sync.Mutex
	timedOut := 0
	// The failure answers only once the slow batch is in flight, so what the
	// test counts is the retry, not whether the slow batch started in time.
	slowArrived := make(chan struct{})
	fe := &fakeEngines{reply: func(ctx context.Context, _ string, in extsdk.CompleteRequest) (extsdk.CompleteResponse, error) {
		if segsOf(t, in)[0].ID == "0" {
			<-slowArrived
			return extsdk.CompleteResponse{}, errBadRequest
		}
		mu.Lock()
		timedOut++
		if timedOut == 1 {
			close(slowArrived)
		}
		mu.Unlock()
		<-ctx.Done()
		return extsdk.CompleteResponse{}, ctx.Err()
	}}
	tr := newTestClient(fe)
	tr.callTimeout = func(int, bool) time.Duration { return 300 * time.Millisecond }
	cfg := TranslateConfig{Provider: ProviderClaude, Model: "claude-sonnet-5", APIKey: "k",
		Settings: Settings{ParamKeyBatchSegments: float64(1)}}
	if _, err := tr.TranslateBatch(context.Background(), cfg, translateRows(2)); err == nil {
		t.Fatal("a failed batch must fail the call")
	}
	mu.Lock()
	defer mu.Unlock()
	if timedOut != 1 {
		t.Errorf("the slow batch was sent %d times, want once: no retry after the call failed", timedOut)
	}
}
