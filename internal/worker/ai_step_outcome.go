package worker

import (
	"openloc/internal/ai"
	"openloc/internal/pipeline"
)

// aiStepPhase names the run in the project history: "finished <phase> for …".
func aiStepPhase(mode string) string {
	if mode == ai.ModeComment {
		return "AI comment review"
	}
	return pipeline.PhaseQEAPE
}
