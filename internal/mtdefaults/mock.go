package mtdefaults

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
)

// MockVendorPath is where the server answers as the mock engine's vendor:
// the mock integration sends {base_url}/translate there.
const MockVendorPath = "/api/dev/mock-mt"

// maxMockBody caps a mock translate request. A pipeline batch is a few
// hundred KB at most.
const maxMockBody = 8 << 20

// MockAvailable reports whether this deployment supplies the mock engine and
// serves its vendor: everywhere but production. A translation that is
// silently fabricated is worse than no translation, and nothing in
// production should be testing the pipeline against canned text.
func MockAvailable() bool { return environment() != "production" }

// MockURL is the mock engine's address: this server's own MockVendorPath on
// PORT (config's default when unset), written into the mock engine row.
func MockURL() string {
	port := strings.TrimSpace(os.Getenv("PORT"))
	if port == "" {
		port = "8080"
	}
	return "http://localhost:" + port + MockVendorPath
}

// mockTranslation is the mock vendor's request and answer.
type mockTranslation struct {
	Target string   `json:"target,omitempty"`
	Texts  []string `json:"texts"`
}

// HandleMockTranslate answers POST {MockVendorPath}/translate like an MT
// vendor, with MockTranslate.
func HandleMockTranslate(w http.ResponseWriter, r *http.Request) {
	var in mockTranslation
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxMockBody)).Decode(&in); err != nil {
		http.Error(w, "invalid JSON", http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(mockTranslation{Texts: MockTranslate(in.Target, in.Texts)})
}

// MockTranslate is the mock vendor's translation: each text prefixed with the
// upper-case target, "[DE] Hello".
func MockTranslate(target string, texts []string) []string {
	prefix := "[" + strings.ToUpper(target) + "] "
	out := make([]string, len(texts))
	for i, t := range texts {
		out[i] = prefix + t
	}
	return out
}
