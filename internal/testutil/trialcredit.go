package testutil

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"hash/crc32"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/anthropics/anthropic-sdk-go/option"
	"github.com/jackc/pgx/v5/pgtype"

	"openloc/internal/config"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/trialcredit"
)

// SeedSharedTrial saves the Store's answer for tenantID: a trial that ends
// in a week, with a trial AI credit of creditCents.
func SeedSharedTrial(t testing.TB, q db.Querier, tenantID, creditCents int64) {
	t.Helper()
	ends := pgtype.Timestamptz{Time: time.Now().Add(7 * 24 * time.Hour), Valid: true}
	if err := q.SaveSharedOrgAccess(context.Background(), db.SaveSharedOrgAccessParams{TenantID: tenantID,
		State: "trial", AccessEndsAt: ends, AiCreditCents: creditCents}); err != nil {
		t.Fatalf("seed shared trial: %v", err)
	}
}

// TestTrialCredit is a trial AI credit on a server the Store shares, at
// US$3 per million input tokens and US$15 per million output tokens.
func TestTrialCredit(t testing.TB, q db.Querier) *trialcredit.Service {
	t.Helper()
	svc := trialcredit.New(context.Background(), q, config.TrialAICredit{
		Model: "eu.anthropic.claude-test", Region: "eu-central-1", InputPrice: "3", OutputPrice: "15",
	}, func(context.Context) (bool, error) { return true, nil })
	if svc == nil {
		t.Fatal("trial AI credit not built")
	}
	return svc
}

// FakeBedrock is TestTrialCredit whose model answers with reply, given the
// request's JSON body; every answer reports 1000 input and 100 output tokens,
// US$0.0045. Nothing is sent to AWS.
func FakeBedrock(t testing.TB, q db.Querier, reply func(body string) string) *trialcredit.Service {
	t.Helper()
	return FakeBedrockHTTP(t, q, func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read the model request: %v", err)
		}
		WriteBedrockStream(t, w, reply(string(body)), "end_turn")
	})
}

// FakeBedrockHTTP is TestTrialCredit whose model is serve. A failed call is
// not tried again.
func FakeBedrockHTTP(t testing.TB, q db.Querier, serve http.HandlerFunc) *trialcredit.Service {
	t.Helper()
	t.Setenv("AWS_ACCESS_KEY_ID", "AKIDTEST")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "secret")
	t.Setenv("AWS_SESSION_TOKEN", "")
	t.Setenv("AWS_BEARER_TOKEN_BEDROCK", "")
	srv := httptest.NewServer(serve)
	t.Cleanup(srv.Close)
	return TestTrialCredit(t, q).WithClientOptions(option.WithBaseURL(srv.URL), option.WithHTTPClient(srv.Client()), option.WithMaxRetries(0))
}

// WriteBedrockStream writes a streamed answer of text that ends with
// stopReason, for 1000 input and 100 output tokens. With stopReason "" the
// stream stops after the text, as a cut reply does.
func WriteBedrockStream(t testing.TB, w http.ResponseWriter, text, stopReason string) {
	t.Helper()
	quoted, err := json.Marshal(text)
	if err != nil {
		t.Errorf("encode the reply: %v", err)
	}
	events := []struct{ event, data string }{
		{"message_start", `{"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"m","content":[],"stop_reason":null,"usage":{"input_tokens":1000,"output_tokens":1}}}`},
		{"content_block_start", `{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`},
		{"content_block_delta", `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":` + string(quoted) + `}}`},
	}
	if stopReason != "" {
		events = append(events, []struct{ event, data string }{
			{"content_block_stop", `{"type":"content_block_stop","index":0}`},
			{"message_delta", `{"type":"message_delta","delta":{"stop_reason":"` + stopReason + `"},"usage":{"output_tokens":100}}`},
			{"message_stop", `{"type":"message_stop"}`},
		}...)
	}
	w.Header().Set("Content-Type", "text/event-stream")
	for _, e := range events {
		_, _ = io.WriteString(w, "event: "+e.event+"\ndata: "+e.data+"\n\n")
	}
}

// WriteBedrockException writes the exception frame Bedrock sends inside a
// stream that began well.
func WriteBedrockException(w http.ResponseWriter, kind, message string) {
	var headers []byte
	for _, h := range [][2]string{{":message-type", "exception"}, {":exception-type", kind}} {
		headers = append(headers, byte(len(h[0])))
		headers = append(headers, h[0]...)
		headers = append(headers, 7) // the value is a string
		headers = binary.BigEndian.AppendUint16(headers, uint16(len(h[1])))
		headers = append(headers, h[1]...)
	}
	payload := []byte(`{"message":"` + message + `"}`)
	f := binary.BigEndian.AppendUint32(nil, uint32(16+len(headers)+len(payload)))
	f = binary.BigEndian.AppendUint32(f, uint32(len(headers)))
	f = binary.BigEndian.AppendUint32(f, crc32.ChecksumIEEE(f))
	f = append(append(f, headers...), payload...)
	w.Header().Set("Content-Type", "application/vnd.amazon.eventstream")
	_, _ = w.Write(binary.BigEndian.AppendUint32(f, crc32.ChecksumIEEE(f)))
}
