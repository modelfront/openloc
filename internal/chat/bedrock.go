package chat

import (
	anthropic "github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/bedrock"
	"github.com/anthropics/anthropic-sdk-go/option"
	"github.com/aws/aws-sdk-go-v2/aws"

	"openloc/internal/ai"
)

// newBedrock returns an LLM on a Claude model at Amazon Bedrock, signed with
// the server's own AWS configuration: the trial AI credit's model. onUsage
// gets each call's tokens, to count the credit.
func newBedrock(cfg aws.Config, model string, onUsage func(inputTokens, outputTokens int64), opts ...option.RequestOption) LLM {
	opts = append([]option.RequestOption{
		// Without this the SDK adds ANTHROPIC_API_KEY from the server's
		// environment as x-api-key.
		option.WithoutEnvironmentDefaults(),
		option.WithHTTPClient(llmClient),
		bedrock.WithConfig(cfg),
	}, opts...)
	return &anthropicLLM{
		client:   anthropic.NewClient(opts...),
		model:    model,
		provider: ai.ProviderClaude,
		// Bedrock takes the system and tool breakpoints; the top-level one
		// is left out.
		noAutoCache: true,
		onUsage:     onUsage,
	}
}
