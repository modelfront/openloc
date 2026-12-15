package extension_test

import (
	"testing"

	"openloc/internal/extension"
)

// TestMain lets the tests' extension runtimes share compiled module code:
// each test still builds its own Runtime.
func TestMain(m *testing.M) {
	extension.ShareCompiledCodeInTests()
	m.Run()
}
