package config

import "os"

// TrialAICredit is the model the trial AI credit runs on, as the server's
// settings give it; trialcredit.Parse reads and checks it. AWS credentials
// come from the AWS default chain, never from here.
//
//	Model       — TRIAL_AI_CREDIT_MODEL, the Bedrock model id of the
//	              server's own geography (e.g. eu.anthropic.claude-sonnet-…).
//	Region      — TRIAL_AI_CREDIT_REGION, e.g. eu-central-1.
//	InputPrice  — TRIAL_AI_CREDIT_INPUT_PRICE, US dollars per million input tokens.
//	OutputPrice — TRIAL_AI_CREDIT_OUTPUT_PRICE, US dollars per million output tokens.
type TrialAICredit struct {
	Model       string
	Region      string
	InputPrice  string
	OutputPrice string
}

func loadTrialAICredit() TrialAICredit {
	return TrialAICredit{
		Model:       os.Getenv("TRIAL_AI_CREDIT_MODEL"),
		Region:      os.Getenv("TRIAL_AI_CREDIT_REGION"),
		InputPrice:  os.Getenv("TRIAL_AI_CREDIT_INPUT_PRICE"),
		OutputPrice: os.Getenv("TRIAL_AI_CREDIT_OUTPUT_PRICE"),
	}
}
