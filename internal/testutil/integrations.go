package testutil

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/reporoot"
	"openloc/pkg/extsdk"
)

// Test manifests of the pre-installed MT integrations, cut down to what the
// MT engine types read: name, key and options. The real
// ones live in the Store repository.
var mtManifests = map[string]string{
	"deepl": `{"id": "deepl", "name": "DeepL", "capabilities": ["mt_engine"],
		"settings": [{"key": "token", "label": "API key", "secret": true}, {"key": "base_url", "label": "Endpoint"}],
		"mt": {"tags": "xml", "options": [
			{"key": "formality", "label": "Formality", "type": "enum", "description": "Tone.", "options": [
				{"value": "default", "label": "Default"}, {"value": "prefer_more", "label": "More formal (if supported)"},
				{"value": "prefer_less", "label": "Less formal (if supported)"}, {"value": "more", "label": "More formal"},
				{"value": "less", "label": "Less formal"}]},
			{"key": "glossary_id", "label": "Glossary ID", "type": "string", "description": "A DeepL glossary."},
			{"key": "preserve_formatting", "label": "Preserve formatting", "type": "boolean", "description": "Keep punctuation."}]}}`,
	"google": `{"id": "google", "name": "Google Translate", "capabilities": ["mt_engine"],
		"settings": [{"key": "token", "label": "API key", "secret": true}],
		"mt": {"tags": "xml", "options": [
			{"key": "model", "label": "Model", "type": "enum", "description": "Which model.", "options": [
				{"value": "nmt", "label": "Neural"}, {"value": "base", "label": "Phrase-based"}]}]}}`,
}

// PreinstallMT installs the pre-installed MT integrations with these ids
// ("deepl", "google", "mock") without their modules:
// enough to build and check MT engines of their types, not to translate.
// The mock's manifest is the test integration's own.
func PreinstallMT(t testing.TB, q db.Querier, ids ...string) {
	t.Helper()
	for _, id := range ids {
		manifest, ok := mtManifests[id]
		if id == "mock" {
			b, err := os.ReadFile(reporoot.Join("internal", "extension", "testdata", "mock", "manifest.json"))
			if err != nil {
				t.Fatalf("PreinstallMT: read the mock manifest: %v", err)
			}
			manifest, ok = string(b), true
		}
		if !ok {
			t.Fatalf("PreinstallMT: no test manifest for %q", id)
		}
		PreinstallIntegration(t, q, manifest)
	}
}

// PreinstallIntegration records a pre-installed integration with this
// manifest (JSON), as `server migrate` does, but stores no module.
func PreinstallIntegration(t testing.TB, q db.Querier, manifest string) {
	t.Helper()
	var m extsdk.Manifest
	if err := json.Unmarshal([]byte(manifest), &m); err != nil {
		t.Fatalf("PreinstallIntegration: decode manifest: %v", err)
	}
	if _, err := q.InsertServerExtension(context.Background(), db.InsertServerExtensionParams{
		ExtID: m.ID, Name: m.Name, Version: "1.0.0", ApiVersion: 1, Capabilities: m.Capabilities,
		Manifest: []byte(manifest), Sha256: m.ID, ZipSha256: m.ID, StorageKey: m.ID, DeveloperKey: m.ID,
	}); err != nil {
		t.Fatalf("PreinstallIntegration(%s): %v", m.ID, err)
	}
}
