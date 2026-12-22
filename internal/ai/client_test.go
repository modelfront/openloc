package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"openloc/internal/extension"
	"openloc/internal/llmdebug"
	"openloc/internal/trialcredit"
	"openloc/pkg/extsdk"
)

// texts builds index-ided TranslateInputs, the way the pipeline does for a
// chunk without segment identity.
func texts(ss ...string) []TranslateInput {
	in := make([]TranslateInput, len(ss))
	for i, s := range ss {
		in[i] = TranslateInput{ID: fmt.Sprint(i), Text: s}
	}
	return in
}

// upperTargets answers every segment of the batch with its uppercased source.
func upperTargets(segs []reqSegment, _ extsdk.CompleteRequest) string {
	objects := make([]string, len(segs))
	for i, s := range segs {
		obj, _ := json.Marshal(map[string]string{"id": s.ID, "target": strings.ToUpper(s.text())})
		objects[i] = string(obj)
	}
	return resultsReply(objects...)
}

// MT replies follow the {"target": string} contract per segment, wrapped in
// the batch envelope. With no model list the model gets the prose contract,
// the path where the prose is the whole story.
func TestTranslateBatch_ParsesTargetContract(t *testing.T) {
	fe := answering(t, func(segs []reqSegment, in extsdk.CompleteRequest) string {
		if !strings.Contains(in.System, `"target": string`) {
			t.Errorf("MT system prompt must state the target contract, got: %s", in.System)
		}
		if strings.Contains(in.System, `"comment"`) {
			t.Errorf("MT declares no comment output, so the contract must not ask for one: %s", in.System)
		}
		if !strings.Contains(in.System, `"results"`) {
			t.Errorf("MT system prompt must ask for the results envelope, got: %s", in.System)
		}
		return "```json\n" + resultsReply(`{"id":"`+segs[0].ID+`","target":"Hallo Welt"}`) + "\n```"
	})
	out, err := newTestClient(fe).TranslateBatch(context.Background(), TranslateConfig{
		Provider: ProviderOpenAI, Model: "gpt-4-turbo", APIKey: "sk-test",
		SourceLang: "en", TargetLang: "de",
	}, texts("hello world"))
	if err != nil {
		t.Fatal(err)
	}
	if out[0].Text != "Hallo Welt" {
		t.Errorf("want parsed target, got %q", out[0].Text)
	}
}

// An MT prompt declares no comment output, so a model that volunteers one
// anyway is translated from and otherwise ignored — it must not reach the
// segment as an AI comment.
func TestTranslateBatch_IgnoresAVolunteeredComment(t *testing.T) {
	fe := answering(t, func(segs []reqSegment, _ extsdk.CompleteRequest) string {
		return resultsReply(`{"id":"` + segs[0].ID + `","target":"Hallo","comment":"brand name kept in English"}`)
	})
	out, err := newTestClient(fe).TranslateBatch(context.Background(), TranslateConfig{
		Provider: ProviderOpenAI, Model: "gpt-4-turbo", APIKey: "sk-test",
		SourceLang: "en", TargetLang: "de",
	}, texts("hello"))
	if err != nil {
		t.Fatal(err)
	}
	if out[0].Text != "Hallo" {
		t.Errorf("want the target parsed, got %+v", out[0])
	}
}

// Results come back index-aligned, a blank input is never sent, and the run's
// organization, key, endpoint and model reach the integration, with an LLM
// call log entry naming the call and holding what was sent.
func TestTranslateBatch_AlignsResultsAndPassesTheKey(t *testing.T) {
	fe := answering(t, upperTargets)
	out, err := newTestClient(fe).TranslateBatch(context.Background(), TranslateConfig{
		TenantID: 42, Provider: ProviderClaude, Model: "claude-sonnet-5",
		APIKey: "sk-test", BaseURL: "https://gateway.example.com",
		PromptText: "Translate from <source_lang> to <target_lang>.", SourceLang: "en", TargetLang: "es",
	}, texts("hello", "", "world"))
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 3 {
		t.Fatalf("expected 3 results (index-aligned), got %d", len(out))
	}
	if out[0].Text != "HELLO" || out[1].Text != "" || out[2].Text != "WORLD" {
		t.Errorf("want [HELLO, \"\", WORLD], got %+v", out)
	}
	reqs := fe.requests()
	if len(reqs) != 1 {
		t.Fatalf("want 1 request, got %d", len(reqs))
	}
	r := reqs[0]
	if r.tenantID != 42 || r.provider != ProviderClaude || r.in.Model != "claude-sonnet-5" {
		t.Errorf("request went to tenant %d, %s/%s; want 42, claude/claude-sonnet-5", r.tenantID, r.provider, r.in.Model)
	}
	if r.key.Token != "sk-test" || r.key.BaseURL != "https://gateway.example.com" {
		t.Errorf("key = %+v, want the run's key and endpoint", r.key)
	}
	if r.in.Segments != 2 || len(segsOf(t, r.in)) != 2 {
		t.Errorf("the blank input must not be sent: segments=%d, user=%s", r.in.Segments, r.in.User)
	}
	l := r.log
	if l.Kind != llmdebug.KindMT || l.Provider != ProviderClaude || l.Model != "claude-sonnet-5" {
		t.Errorf("log entry = %s %s/%s, want mt claude/claude-sonnet-5", l.Kind, l.Provider, l.Model)
	}
	if !strings.HasPrefix(l.System, "Translate from English (en) to Spanish (es).") || l.System != r.in.System {
		t.Errorf("log system = %q, want the sent system prompt with its languages filled in", l.System)
	}
	if l.User != r.in.User || l.Segments != 2 {
		t.Errorf("log user = %q (%d segments), want the batch sent: %q", l.User, l.Segments, r.in.User)
	}
}

// Batching: N segments cost N/DefaultBatchSegments requests, not N.
func TestTranslateBatch_BatchesRequests(t *testing.T) {
	fe := answering(t, func(segs []reqSegment, _ extsdk.CompleteRequest) string {
		objects := make([]string, len(segs))
		for i, s := range segs {
			objects[i] = `{"id":"` + s.ID + `","target":"t-` + s.text() + `"}`
		}
		return resultsReply(objects...)
	})
	// Two full batches plus a remainder, derived so the case keeps its shape
	// whatever DefaultBatchSegments becomes.
	in := make([]string, DefaultBatchSegments*2+5)
	for i := range in {
		in[i] = fmt.Sprintf("s%d", i)
	}
	out, err := newTestClient(fe).TranslateBatch(context.Background(), TranslateConfig{
		Provider: ProviderOpenAI, Model: testOpenAIModel, APIKey: "sk-test",
	}, texts(in...))
	if err != nil {
		t.Fatal(err)
	}
	if n := len(fe.requests()); n != 3 {
		t.Errorf("%d segments at batch size %d → want 3 requests, got %d", len(in), DefaultBatchSegments, n)
	}
	for i := range in {
		if want := "t-" + in[i]; out[i].Text != want {
			t.Fatalf("result %d: want %q, got %q", i, want, out[i].Text)
		}
	}
}

// Results are matched by id, so a model that reorders (or interleaves) its
// array can't misattribute a translation to the wrong segment.
func TestTranslateBatch_MatchesByIDNotPosition(t *testing.T) {
	fe := answering(t, func(segs []reqSegment, _ extsdk.CompleteRequest) string {
		objects := make([]string, 0, len(segs))
		for i := len(segs) - 1; i >= 0; i-- { // reversed on purpose
			objects = append(objects, `{"id":"`+segs[i].ID+`","target":"T-`+segs[i].text()+`"}`)
		}
		return resultsReply(objects...)
	})
	out, err := newTestClient(fe).TranslateBatch(context.Background(), TranslateConfig{
		Provider: ProviderOpenAI, Model: testOpenAIModel, APIKey: "sk-test",
	}, texts("one", "two", "three"))
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"T-one", "T-two", "T-three"} {
		if out[i].Text != want {
			t.Errorf("result %d: want %q, got %q — results must be matched by id", i, want, out[i].Text)
		}
	}
}

// A segment the model skips is retried on its own; the other segments in the
// batch keep their translations.
func TestTranslateBatch_RetriesMissingSegment(t *testing.T) {
	fe := answering(t, func(segs []reqSegment, _ extsdk.CompleteRequest) string {
		objects := make([]string, 0, len(segs))
		for _, s := range segs {
			if len(segs) > 1 && s.text() == "two" {
				continue // drop it from the batched reply
			}
			objects = append(objects, `{"id":"`+s.ID+`","target":"T-`+s.text()+`"}`)
		}
		return resultsReply(objects...)
	})
	out, err := newTestClient(fe).TranslateBatch(context.Background(), TranslateConfig{
		Provider: ProviderOpenAI, Model: testOpenAIModel, APIKey: "sk-test",
	}, texts("one", "two", "three"))
	if err != nil {
		t.Fatal(err)
	}
	if n := len(fe.requests()); n != 2 {
		t.Errorf("want 1 batch + 1 single-segment retry = 2 requests, got %d", n)
	}
	for i, want := range []string{"T-one", "T-two", "T-three"} {
		if out[i].Text != want {
			t.Errorf("result %d: want %q, got %q", i, want, out[i].Text)
		}
	}
}

// When even the retry comes back empty the result stays empty — the pipeline
// then leaves the segment untranslated rather than writing blank text.
func TestTranslateBatch_UnanswerableSegmentStaysEmpty(t *testing.T) {
	fe := answering(t, func(segs []reqSegment, _ extsdk.CompleteRequest) string {
		objects := make([]string, 0, len(segs))
		for _, s := range segs {
			if s.text() == "two" {
				continue
			}
			objects = append(objects, `{"id":"`+s.ID+`","target":"T-`+s.text()+`"}`)
		}
		return resultsReply(objects...)
	})
	out, err := newTestClient(fe).TranslateBatch(context.Background(), TranslateConfig{
		Provider: ProviderOpenAI, Model: testOpenAIModel, APIKey: "sk-test",
	}, texts("one", "two", "three"))
	if err != nil {
		t.Fatal(err)
	}
	if out[1].Text != "" {
		t.Errorf("unanswered segment must stay empty, got %q", out[1].Text)
	}
	if out[0].Text != "T-one" || out[2].Text != "T-three" {
		t.Errorf("one bad segment must not cost the others: %+v", out)
	}
}

// The rendered segment prompt is what the model sees, not the raw
// source text.
func TestTranslateBatch_SendsRenderedSegmentPrompt(t *testing.T) {
	var mu sync.Mutex
	var got []reqSegment
	fe := answering(t, func(segs []reqSegment, _ extsdk.CompleteRequest) string {
		mu.Lock()
		got = segs
		mu.Unlock()
		return resultsReply(`{"id":"` + segs[0].ID + `","target":"x"}`)
	})
	if _, err := newTestClient(fe).TranslateBatch(context.Background(), TranslateConfig{
		Provider: ProviderOpenAI, Model: testOpenAIModel, APIKey: "sk-test",
	}, []TranslateInput{{ID: "5001", Text: "hello", Content: json.RawMessage(`{"source":"hello","tm_match":{"source":"hi","target":"hola"}}`)}}); err != nil {
		t.Fatal(err)
	}
	// The rendered context is spliced in flat, beside the id.
	if len(got) != 1 || got[0].text() != "hello" || !strings.Contains(got[0].raw(), `"tm_match"`) {
		t.Fatalf("want the rendered context beside the id, got %+v", got)
	}
	if got[0].ID != "5001" {
		t.Errorf("want the caller's id echoed into the request, got %q", got[0].ID)
	}
}

// A run without a model fails before any request: the integration is never
// asked to guess one.
func TestTranslateBatch_NoModelSendsNothing(t *testing.T) {
	fe := answering(t, targetsX)
	_, err := newTestClient(fe).TranslateBatch(context.Background(), TranslateConfig{
		Provider: ProviderOpenAI, APIKey: "sk-test",
	}, texts("hi"))
	if err == nil || !strings.Contains(err.Error(), "without a model") {
		t.Fatalf("want a missing-model error, got %v", err)
	}
	if n := len(fe.requests()); n != 0 {
		t.Errorf("a run without a model sent %d requests", n)
	}
}

// The integration's failure comes back as the ProviderError the callers
// classify on: an auth failure stays an auth failure with its vendor status.
func TestTranslateBatch_AuthErrorPropagates(t *testing.T) {
	fe := &fakeEngines{reply: func(context.Context, string, extsdk.CompleteRequest) (extsdk.CompleteResponse, error) {
		return extsdk.CompleteResponse{}, &extension.CallError{Kind: extsdk.ErrorAuth, VendorStatus: 401, Msg: "bad key"}
	}}
	_, err := newTestClient(fe).TranslateBatch(context.Background(), TranslateConfig{
		Provider: ProviderOpenAI, Model: testOpenAIModel, APIKey: "wrong-key",
	}, texts("hello"))
	var pe *ProviderError
	if !errors.As(err, &pe) {
		t.Fatalf("expected *ProviderError, got %T: %v", err, err)
	}
	if pe.Kind != ProviderErrAuth || pe.Status != 401 {
		t.Errorf("want auth with status 401, got %q status %d", pe.Kind, pe.Status)
	}
}

func TestTranslateBatch_RejectsExtension(t *testing.T) {
	fe := answering(t, targetsX)
	_, err := newTestClient(fe).TranslateBatch(context.Background(), TranslateConfig{
		Provider: testExtProvider, Model: "m", APIKey: "x",
	}, texts("hi"))
	if err == nil {
		t.Fatal("an extension reviews translations, it is not an AI translator — expected rejection")
	}
	if n := len(fe.requests()); n != 0 {
		t.Errorf("a rejected provider sent %d requests", n)
	}
}

// The output cap scales with the batch so an APE-sized reply isn't cut off
// mid-array, and the request says how many segments it carries.
func TestTranslateBatch_MaxTokensScalesWithTheBatch(t *testing.T) {
	fe := answering(t, targetsX)
	in := make([]string, DefaultBatchSegments)
	for i := range in {
		in[i] = fmt.Sprintf("s%d", i)
	}
	if _, err := newTestClient(fe).TranslateBatch(context.Background(), TranslateConfig{
		Provider: ProviderClaude, Model: "claude-sonnet-5", APIKey: "sk-ant",
	}, texts(in...)); err != nil {
		t.Fatal(err)
	}
	r := fe.requests()[0].in
	if want := batchMaxTokens(DefaultBatchSegments); r.MaxTokens != want || r.MaxTokens <= batchMaxTokens(1) {
		t.Errorf("want max tokens %d for a full batch, got %d", want, r.MaxTokens)
	}
	if r.Segments != DefaultBatchSegments {
		t.Errorf("segments = %d, want %d", r.Segments, DefaultBatchSegments)
	}
}

// A user's Stop cancels the run's context mid-request; the error must still
// read as a cancellation, not as the provider being unreachable, or the run is
// recorded as failed (and reported as a vendor outage) instead of stopped.
func TestTranslateBatch_CanceledStaysCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	fe := &fakeEngines{reply: func(ctx context.Context, _ string, _ extsdk.CompleteRequest) (extsdk.CompleteResponse, error) {
		cancel() // the Stop arrives while the provider is still answering
		<-ctx.Done()
		return extsdk.CompleteResponse{}, ctx.Err()
	}}
	_, err := newTestClient(fe).TranslateBatch(ctx, TranslateConfig{
		Provider: ProviderOpenAI, Model: "gpt-4-turbo", APIKey: "sk-test",
		SourceLang: "en", TargetLang: "de",
	}, texts("hello world"))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("want context.Canceled in the chain, got %T: %v", err, err)
	}
	var pe *ProviderError
	if errors.As(err, &pe) {
		t.Errorf("a canceled request is not a provider failure: %v", pe)
	}
}

func TestProviderErrorUserFixable(t *testing.T) {
	for kind, want := range map[string]bool{
		ProviderErrAuth: true, ProviderErrQuota: true, ProviderErrRateLimit: true, ProviderErrBlocked: true,
		ProviderErrUnreachable: false, ProviderErrProvider: false,
	} {
		if got := (&ProviderError{Kind: kind}).UserFixable(); got != want {
			t.Errorf("%s: UserFixable() = %v, want %v", kind, got, want)
		}
	}
	// The credit's model account is ours, so its rate limit is too.
	if (&ProviderError{Provider: trialcredit.Provider, Kind: ProviderErrRateLimit}).UserFixable() {
		t.Error("a rate limit on the trial AI credit is the user's to fix")
	}
}
