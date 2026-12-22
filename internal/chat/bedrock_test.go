package chat

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/anthropics/anthropic-sdk-go/option"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"

	"openloc/internal/ai"
	"openloc/internal/testutil"
)

const bedrockStream = `event: message_start
data: {"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"m","content":[],"stop_reason":null,"usage":{"input_tokens":10,"cache_read_input_tokens":5,"output_tokens":1}}}

event: content_block_start
data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Hi"}}

`

const bedrockEnd = `event: content_block_stop
data: {"type":"content_block_stop","index":0}

event: message_delta
data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":7}}

event: message_stop
data: {"type":"message_stop"}

`

// A fake Bedrock: no real AWS call is made. The adapter signs with the
// server's AWS credentials, never sends an Anthropic key from the
// environment, calls the model's streaming route in the region, and reports
// each call's tokens, also those of a stream cut short.
func TestBedrockSignsAndCountsTokens(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "sk-ant-must-not-leak")
	t.Setenv("AWS_BEARER_TOKEN_BEDROCK", "")
	var cut bool
	var got *http.Request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Clone(context.Background())
		_, _ = io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, bedrockStream)
		if !cut {
			_, _ = io.WriteString(w, bedrockEnd)
		}
	}))
	defer srv.Close()
	cfg := aws.Config{Region: "eu-central-1", Credentials: credentials.NewStaticCredentialsProvider("AKIDTEST", "secret", "")}
	var in, out int64
	llm := newBedrock(cfg, "eu.anthropic.claude-test", func(i, o int64) { in, out = i, o }, option.WithBaseURL(srv.URL))

	turn, err := llm.Stream(context.Background(), Request{Messages: []Message{{Role: "user", Text: "hi"}}, MaxTokens: 100}, func(string) {})
	if err != nil {
		t.Fatalf("stream: %v", err)
	}
	if got.URL.Path != "/model/eu.anthropic.claude-test/invoke-with-response-stream" {
		t.Errorf("path = %s", got.URL.Path)
	}
	if a := got.Header.Get("Authorization"); !strings.HasPrefix(a, "AWS4-HMAC-SHA256 Credential=AKIDTEST/") || !strings.Contains(a, "/eu-central-1/bedrock/") {
		t.Errorf("not signed for Bedrock: %q", a)
	}
	if k := got.Header.Get("X-Api-Key"); k != "" {
		t.Errorf("an Anthropic key went to AWS: %q", k)
	}
	if turn.Text != "Hi" || in != 15 || out != 7 {
		t.Errorf("turn %q, counted in=%d out=%d; want Hi, 15, 7", turn.Text, in, out)
	}

	cut = true
	in, out = 0, 0
	_, _ = llm.Stream(context.Background(), Request{Messages: []Message{{Role: "user", Text: "hi"}}, MaxTokens: 100}, func(string) {})
	if in != 15 || out != 1 {
		t.Errorf("cut stream counted in=%d out=%d; want 15, 1", in, out)
	}
}

// An exception Bedrock sends inside a stream comes from a vendor that was
// reached, and its text, which can repeat the request, stays out of the logs.
// A dropped connection is the unreachable one.
func TestBedrockStreamFailures(t *testing.T) {
	const echoed = "Confidential source text"
	for _, tc := range []struct {
		name, kind string
		serve      http.HandlerFunc
	}{
		{"exception inside the stream", ai.ProviderErrProvider, func(w http.ResponseWriter, _ *http.Request) {
			testutil.WriteBedrockException(w, "validationException", echoed)
		}},
		{"dropped connection", ai.ProviderErrUnreachable, func(http.ResponseWriter, *http.Request) {
			panic(http.ErrAbortHandler)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("AWS_BEARER_TOKEN_BEDROCK", "")
			srv := httptest.NewServer(tc.serve)
			defer srv.Close()
			cfg := aws.Config{Region: "eu-central-1", Credentials: credentials.NewStaticCredentialsProvider("AKIDTEST", "secret", "")}
			llm := newBedrock(cfg, "eu.anthropic.claude-test", func(_, _ int64) {}, option.WithBaseURL(srv.URL), option.WithMaxRetries(0))
			_, err := llm.Stream(t.Context(), Request{Messages: []Message{{Role: "user", Text: echoed}}, MaxTokens: 100}, func(string) {})
			var pe *ai.ProviderError
			if !errors.As(err, &pe) || pe.Kind != tc.kind {
				t.Fatalf("err = %v, want kind %s", err, tc.kind)
			}
			if strings.Contains(pe.LogMessage(), echoed) {
				t.Errorf("the log message repeats the vendor's text: %s", pe.LogMessage())
			}
		})
	}
}
