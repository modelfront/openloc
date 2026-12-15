package ai

import (
	"context"
	"testing"

	"openloc/pkg/extsdk"
)

// fixedReply answers every request with the same text and finish.
func fixedReply(text, finish string) *fakeEngines {
	return &fakeEngines{reply: func(context.Context, string, extsdk.CompleteRequest) (extsdk.CompleteResponse, error) {
		return extsdk.CompleteResponse{Text: text, Finish: finish}, nil
	}}
}

func translateOne(t *testing.T, fe *fakeEngines, source string) TranslateResult {
	t.Helper()
	out, err := newTestClient(fe).TranslateBatch(context.Background(), TranslateConfig{
		Provider: ProviderOpenAI, Model: testOpenAIModel, APIKey: "sk-test", SourceLang: "en", TargetLang: "fr",
	}, texts(source))
	if err != nil {
		t.Fatal(err)
	}
	return out[0]
}

// A one-segment reply cut off mid-JSON is no translation: the segment stays
// empty, so the pipeline leaves it untranslated instead of saving the JSON.
func TestTranslateBatch_CutOffJSONReplyStaysEmpty(t *testing.T) {
	cut := `{"results":{"1":{"id":"0","target":"Bonjour le mon`
	for _, finish := range []string{extsdk.FinishStop, extsdk.FinishLength} {
		t.Run(finish, func(t *testing.T) {
			if got := translateOne(t, fixedReply(cut, finish), "Hello world, how are you today?"); got.Text != "" {
				t.Errorf("a cut-off reply must not become the target, got %q", got.Text)
			}
		})
	}
}

// A reply the provider stopped at the output cap is incomplete even when it
// reads as plain text.
func TestTranslateBatch_LengthStopIsAMiss(t *testing.T) {
	if got := translateOne(t, fixedReply("Bonjour le mon", extsdk.FinishLength), "Hello world"); got.Text != "" {
		t.Errorf("a reply stopped at the output cap must not be saved, got %q", got.Text)
	}
}

// A batch item with no string "target" is no answer for its segment.
func TestTranslateBatch_ItemWithoutTargetStaysEmpty(t *testing.T) {
	for _, item := range []string{
		`{"id":"0","translation":"Bonjour le monde"}`,
		`{"id":"0","target":42}`,
	} {
		if got := translateOne(t, fixedReply(resultsReply(item), extsdk.FinishStop), "Hello world"); got.Text != "" {
			t.Errorf("item %s: want no translation, got %q", item, got.Text)
		}
	}
}

// A model that skips the contract and replies with bare text, and finished
// normally, still translates its one segment.
func TestTranslateBatch_BarePlainTextReplyStillTranslates(t *testing.T) {
	if got := translateOne(t, fixedReply("Bonjour le monde", extsdk.FinishStop), "Hello world"); got.Text != "Bonjour le monde" {
		t.Errorf("want the bare reply as the target, got %q", got.Text)
	}
}

// A bare reply that opens with an ICU placeholder or a bracketed tag, or is a
// lone number, is plain text, not a JSON answer, and is still the translation.
func TestTranslateBatch_BareReplyOpeningWithABracketTranslates(t *testing.T) {
	for _, reply := range []string{"{name} éléments", "[Draft] rapport", "[{0}] éléments", "[ {count} ] fichiers", "2024"} {
		if got := translateOne(t, fixedReply(reply, extsdk.FinishStop), "Hello world"); got.Text != reply {
			t.Errorf("want %q as the target, got %q", reply, got.Text)
		}
	}
}

// A one-segment reply that is JSON, or starts like a JSON object or array of
// objects, fenced or not, is no translation even when the model stopped
// normally.
func TestTranslateBatch_JSONShapedReplyStaysEmpty(t *testing.T) {
	for _, reply := range []string{
		`[{"id":"0","tar`,
		`[ { "id":"0","tar`,
		"```json\n{\"results\":{\"1\":{\"id\":\"0\",\"tar",
		`{}`,
		"```json\n{}\n```",
	} {
		if got := translateOne(t, fixedReply(reply, extsdk.FinishStop), "Hello world"); got.Text != "" {
			t.Errorf("reply %q: want no translation, got %q", reply, got.Text)
		}
	}
}

// A batch reply cut off at the output cap is asked for again one segment at a
// time, so every segment still gets its translation.
func TestTranslateBatch_CutOffBatchRetriesEachSegment(t *testing.T) {
	cut := `{"results":{"1":{"id":"0","target":"T-one"},"2":{"id":"1","tar`
	fe := &fakeEngines{reply: func(_ context.Context, _ string, in extsdk.CompleteRequest) (extsdk.CompleteResponse, error) {
		segs := segsOf(t, in)
		if len(segs) > 1 {
			return extsdk.CompleteResponse{Text: cut, Finish: extsdk.FinishLength}, nil
		}
		return textReply(resultsReply(`{"id":"` + segs[0].ID + `","target":"T-` + segs[0].text() + `"}`)), nil
	}}
	out, err := newTestClient(fe).TranslateBatch(context.Background(), TranslateConfig{
		Provider: ProviderClaude, Model: "claude-sonnet-5", APIKey: "sk-test",
	}, texts("one", "two", "three"))
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"T-one", "T-two", "T-three"} {
		if out[i].Text != want {
			t.Errorf("segment %d: want %q, got %q", i, want, out[i].Text)
		}
	}
	if n := len(fe.requests()); n != 4 {
		t.Errorf("want the cut-off batch and 3 single retries, got %d requests", n)
	}
}

// A reply the provider withheld for its content answers none of the batch:
// each segment is asked for again on its own, and only the one the provider
// keeps blocking stays empty. The run does not fail.
func TestTranslateBatch_BlockedReplyRetriesEachSegment(t *testing.T) {
	fe := &fakeEngines{reply: func(_ context.Context, _ string, in extsdk.CompleteRequest) (extsdk.CompleteResponse, error) {
		segs := segsOf(t, in)
		if len(segs) > 1 || segs[0].text() == "two" {
			return extsdk.CompleteResponse{Finish: extsdk.FinishBlocked, Reason: "SAFETY"}, nil
		}
		return textReply(resultsReply(`{"id":"` + segs[0].ID + `","target":"T-` + segs[0].text() + `"}`)), nil
	}}
	out, err := newTestClient(fe).TranslateBatch(context.Background(), TranslateConfig{
		Provider: ProviderGemini, Model: "gemini-2.5-pro", APIKey: "k",
	}, texts("one", "two", "three"))
	if err != nil {
		t.Fatalf("a blocked reply must not fail the run: %v", err)
	}
	for i, want := range []string{"T-one", "", "T-three"} {
		if out[i].Text != want {
			t.Errorf("segment %d: want %q, got %q", i, want, out[i].Text)
		}
	}
}
