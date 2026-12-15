package demodata

import "testing"

// Every context names a string its file really holds: a mistyped source
// would leave that segment without its key and notes, with nothing to say so.
func TestFileContexts_MatchTheFilesStrings(t *testing.T) {
	sources := map[string]bool{}
	for _, r := range bookingRows {
		sources[r.src] = true
	}
	contexts := fileContexts[fileBooking]
	if len(contexts) == 0 {
		t.Fatal("the booking file has no context")
	}
	for src := range contexts {
		if !sources[src] {
			t.Errorf("context for %q, which is not a string of %s", src, fileBooking)
		}
	}
	for src := range sources {
		if contexts[src].key == "" {
			t.Errorf("%q has no key: every string of a JSON file has one", src)
		}
	}
}
