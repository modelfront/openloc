package chat

import (
	"openloc/internal/ai"
)

// EngineModel picks the model a ready-made AI engine runs on: the vendor's
// newest Sonnet when it lists one, else its best model that is not very
// expensive. vendorID gives the vendor model id a model ranks by. "" when the
// list has none.
func EngineModel(provider string, models []ai.Model, vendorID func(ai.Model) string) string {
	if provider != ai.ProviderAzure {
		if m := newestSonnet(models); m != "" {
			return m
		}
	}
	for _, m := range rankChatModels(provider, models, vendorID) {
		if !veryExpensive(vendorID(m)) {
			return m.ID
		}
	}
	return ""
}
