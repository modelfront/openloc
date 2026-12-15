package ai

import (
	"reflect"
	"testing"

	"openloc/pkg/extsdk"
)

// testOpenAIModel is a model id the tests run on where the vendor does not
// matter.
const testOpenAIModel = "gpt-4o"

// An integration's parameter list arrives in the core's types unchanged, so
// the settings form and the save-time check read what the module declared.
func TestParamsFrom_KeepsTheIntegrationsDefinitions(t *testing.T) {
	lo, hi, step, def := 0.0, 2.0, 0.1, 1.0
	got := ParamsFrom([]extsdk.ParamDef{
		{Key: "temperature", Label: "Temperature", Type: extsdk.ParamNumber, Min: &lo, Max: &hi, Step: &step, Default: &def, Description: "Randomness."},
		{Key: "effort", Label: "Effort", Type: extsdk.ParamEnum, Options: []extsdk.ParamOption{{Value: "low", Label: "Low"}, {Value: "high", Label: "High"}}},
	})
	want := []ParamDef{
		{Key: "temperature", Label: "Temperature", Type: ParamNumber, Min: &lo, Max: &hi, Step: &step, Default: &def, Description: "Randomness."},
		{Key: "effort", Label: "Effort", Type: ParamEnum, Options: []ParamOption{{Value: "low", Label: "Low"}, {Value: "high", Label: "High"}}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ParamsFrom =\n%+v\nwant\n%+v", got, want)
	}
	if got[0].Options != nil {
		t.Error("a parameter without options must carry none, not an empty list")
	}
}
