package extension

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// testdata/manifests.json is an identical file in OpenLoc and in the OpenLoc
// Integration Store: both copies of this package must accept and refuse the
// same manifests, with the same words. Each case sets top-level fields of the
// base manifest; error is a part of the refusal, or empty for a manifest that
// passes.
func TestManifests(t *testing.T) {
	raw, err := os.ReadFile("testdata/manifests.json")
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Base  map[string]json.RawMessage `json:"base"`
		Cases []struct {
			Name  string                     `json:"name"`
			Set   map[string]json.RawMessage `json:"set"`
			Error string                     `json:"error"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	for _, c := range file.Cases {
		t.Run(c.Name, func(t *testing.T) {
			m := map[string]json.RawMessage{}
			for k, v := range file.Base {
				m[k] = v
			}
			for k, v := range c.Set {
				m[k] = v
			}
			data, err := json.Marshal(m)
			if err != nil {
				t.Fatal(err)
			}
			_, err = ParseManifest(data)
			switch {
			case c.Error == "" && err != nil:
				t.Fatalf("refused: %v", err)
			case c.Error != "" && (err == nil || !strings.Contains(err.Error(), c.Error)):
				t.Fatalf("err = %v, want %q", err, c.Error)
			}
		})
	}
}
