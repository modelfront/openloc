package pipeline

import (
	"openloc/internal/ai"
	"openloc/internal/aiusage"
	"openloc/internal/secrets"
	"openloc/internal/trialcredit"
)

// ConfigureAI wires everything the pipeline needs to talk to AI providers: the
// LLM translator/predictor (AI-as-MT and LLM QE+APE) on the vendors'
// integrations (engines) and the model list (models), the decryptor for stored
// provider keys and the token ledger (ai_usage_events). The integrations'
// runtime records the vendor calls. Returns the encryptor concretely (not as
// the Decryptor interface).
//
// The HTTP router and the worker both call this, so they wire identical AI
// dependencies for MT (run by a handler) and QE+APE (run by the worker).
//
// credit runs the engines on the trial AI credit; nil = a server without it.
//
// A bad secrets key leaves the AI provider unwired.
func (s *Service) ConfigureAI(secretsKey string, engines ai.Engines, models ai.ModelInfo, keyLimits *aiusage.Limiter, credit *trialcredit.Service) (*secrets.Encryptor, error) {
	enc, err := secrets.NewEncryptor(secretsKey)
	if err != nil {
		return nil, err
	}

	s.keyLimits = keyLimits
	llm := ai.NewEngineClient(engines, models).
		WithUsageRecorder(aiusage.NewStore(s.queries).WithLimiter(s.keyLimits)).
		WithKeyLimits(s.keyLimits).
		WithCredit(credit)
	s.SetAIProvider(llm, llm, enc)
	return enc, nil
}
