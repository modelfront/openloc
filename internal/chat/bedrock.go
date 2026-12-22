package chat

import (
	"github.com/anthropics/anthropic-sdk-go/option"
	"github.com/aws/aws-sdk-go-v2/aws"

	"openloc/internal/ai"
	"openloc/internal/trialcredit"
)

// newBedrock returns an LLM on a Claude model at Amazon Bedrock, signed with
// the server's own AWS configuration: the trial AI credit's model. onUsage
// gets each call's tokens, to count the credit.
func newBedrock(cfg aws.Config, model string, onUsage func(inputTokens, outputTokens int64), opts ...option.RequestOption) LLM {
	return &anthropicLLM{
		client:   trialcredit.NewClient(cfg, append([]option.RequestOption{option.WithHTTPClient(llmClient)}, opts...)...),
		model:    model,
		provider: ai.ProviderClaude,
		// Bedrock takes the system and tool breakpoints; the top-level one
		// is left out.
		noAutoCache: true,
		onUsage:     onUsage,
	}
}
