package trialcredit

import (
	"context"
	"errors"
	"net/http"

	anthropic "github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/bedrock"
	"github.com/anthropics/anthropic-sdk-go/option"
	"github.com/aws/aws-sdk-go-v2/aws"

	"openloc/internal/netguard"
	"openloc/pkg/extsdk"
)

// Provider is the credit's name where a provider is expected: the chat's
// model id, and the provider of an engine row that runs on the credit and so
// has no key. It is the same on every server.
const Provider = "trial-ai-credit"

// DisplayName is the credit where a provider or a model is named to the user.
const DisplayName = "Claude · trial AI credit"

// InactiveError refuses a call because the credit's budget for its use does
// not run it. Its text is the user's.
type InactiveError struct {
	Status Status
	Use    Use
}

func (e *InactiveError) Error() string { return e.Status.GoneText(e.Use) }

// GoneText says why the budget of a use runs nothing.
func (st Status) GoneText(u Use) string {
	name := "The trial AI credit"
	if u == Translation {
		name = "The trial AI credit for translation"
	}
	switch b := st.Budget(u); {
	case b.UsedUp():
		return name + " is used up."
	case b.Ended():
		return name + " has ended."
	}
	return name + " is off."
}

// httpClient is shared, so calls reuse connections; the caller's context
// bounds each one.
var httpClient = netguard.Client(0)

// NewClient is a client for Claude at Amazon Bedrock, signed with the server's
// own AWS configuration. opts win over its own options.
func NewClient(cfg aws.Config, opts ...option.RequestOption) anthropic.Client {
	return anthropic.NewClient(append([]option.RequestOption{
		// Without this the SDK adds ANTHROPIC_API_KEY from the server's
		// environment as x-api-key.
		option.WithoutEnvironmentDefaults(),
		option.WithHTTPClient(httpClient),
		bedrock.WithConfig(cfg),
	}, opts...)...)
}

// Complete runs one engine request on the credit's model and counts its cost
// on the translation budget. The credit is read before each call, so a long run stops at the limit: calls
// in flight at the same time pass it by at most their own cost. It answers
// *InactiveError when the translation budget is off, used up or ended, and the SDK's error
// when the model fails.
func (s *Service) Complete(ctx context.Context, tenantID int64, in extsdk.CompleteRequest) (extsdk.CompleteResponse, error) {
	st, err := s.Status(ctx, tenantID)
	if err != nil {
		return extsdk.CompleteResponse{}, err
	}
	if !st.Translation.Active() {
		return extsdk.CompleteResponse{}, &InactiveError{Status: st, Use: Translation}
	}
	client := NewClient(s.aws, s.clientOptions...)

	var content []anthropic.ContentBlockParamUnion
	if in.Document != "" {
		doc := anthropic.TextBlockParam{Text: in.Document}
		if in.CacheDocument {
			doc.CacheControl = anthropic.NewCacheControlEphemeralParam()
		}
		content = append(content, anthropic.ContentBlockParamUnion{OfText: &doc})
	}
	content = append(content, anthropic.NewTextBlock(in.User))

	// Streamed, as a long reply outlives the SDK's limit for a plain call.
	stream := client.Messages.NewStreaming(ctx, anthropic.MessageNewParams{
		Model:     anthropic.Model(s.settings.Model),
		MaxTokens: int64(in.MaxTokens),
		System:    []anthropic.TextBlockParam{{Text: in.System}},
		Messages:  []anthropic.MessageParam{anthropic.NewUserMessage(content...)},
	})
	acc := anthropic.Message{}
	// Also a reply cut short: its tokens are paid for.
	defer func() { s.Count(ctx, tenantID, Translation, InputTokens(acc.Usage), acc.Usage.OutputTokens) }()
	for stream.Next() {
		if err := acc.Accumulate(stream.Current()); err != nil {
			return extsdk.CompleteResponse{}, err
		}
	}
	if err := stream.Err(); err != nil {
		return extsdk.CompleteResponse{}, err
	}

	out := extsdk.CompleteResponse{Finish: extsdk.FinishStop, Usage: extsdk.Usage{
		Input: int(InputTokens(acc.Usage)), Output: int(acc.Usage.OutputTokens),
		CacheRead: int(acc.Usage.CacheReadInputTokens), CacheWrite: int(acc.Usage.CacheCreationInputTokens),
	}}
	switch acc.StopReason {
	case anthropic.StopReasonMaxTokens:
		out.Finish = extsdk.FinishLength
	case anthropic.StopReasonRefusal:
		out.Finish, out.Reason = extsdk.FinishBlocked, string(acc.StopReason)
	}
	for _, block := range acc.Content {
		if text, ok := block.AsAny().(anthropic.TextBlock); ok {
			out.Text += text.Text
		}
	}
	return out, nil
}

// InputTokens counts every input token, cached or not.
func InputTokens(u anthropic.Usage) int64 {
	return u.InputTokens + u.CacheReadInputTokens + u.CacheCreationInputTokens
}

// RateLimited reports whether the credit's model refused a call for its rate.
func RateLimited(err error) bool {
	var apiErr *anthropic.Error
	return errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusTooManyRequests
}

// WithClientOptions replaces how the model is reached. Tests point it at a
// fake server.
func (s *Service) WithClientOptions(opts ...option.RequestOption) *Service {
	s.clientOptions = opts
	return s
}
