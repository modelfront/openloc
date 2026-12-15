package extension_test

import (
	"testing"

	"openloc/internal/ai"
	"openloc/internal/extension"
)

// An integration's page is /integrations/<id>: the ids of the built-in
// providers, of their Assistant integrations, of the server-supplied
// providers and of the pages beside them stay out of reach of an uploaded zip.
func TestReservedID(t *testing.T) {
	reserved := []string{"store", "connections", "libretranslate", "mock"}
	reserved = append(reserved, ai.KnownProviders...)
	for _, p := range ai.AssistantProviders {
		reserved = append(reserved, p+"-assistant")
	}
	for _, id := range reserved {
		if !extension.ReservedID(id) {
			t.Errorf("id %q is not reserved", id)
		}
	}
	if extension.ReservedID("acme-qe") {
		t.Error("an ordinary id is reserved")
	}
}
