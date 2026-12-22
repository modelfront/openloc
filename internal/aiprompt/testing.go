package aiprompt

import "testing"

// WithPublicDefaults gives the test the built-in prompts of the public code,
// without the reviewing ones, until it ends. A test that calls it does not run
// in parallel.
func WithPublicDefaults(t testing.TB) {
	t.Helper()
	saved := DefaultPrompts
	DefaultPrompts = publicDefaults
	t.Cleanup(func() { DefaultPrompts = saved })
}

// WithStandInDefault adds a built-in prompt of that name for the test, also
// where this build has none, so a test of a reviewing feature runs the same in
// the public code. A test that calls it does not run in parallel.
func WithStandInDefault(t testing.TB, name string) {
	t.Helper()
	if HasDefault(name) {
		return
	}
	saved := DefaultPrompts
	DefaultPrompts = append(append([]defaultPrompt{}, saved...), defaultPrompt{
		Name: name, PromptText: "Review the translation of the source segment.", OutStatus: true, OutText: true,
	})
	t.Cleanup(func() { DefaultPrompts = saved })
}
