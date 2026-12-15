package segmentprompt

import "testing"

func TestContextNormalize_ZeroMeansDefaults(t *testing.T) {
	got, err := Context{}.Normalize()
	if err != nil {
		t.Fatalf("Normalize: %v", err)
	}
	want := Context{Mode: DocumentNone, NeighborCount: DefaultNeighborCount, TMMatchLimit: DefaultTMMatchLimit}
	if got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestContextNormalize_KeepsValidValues(t *testing.T) {
	in := Context{Mode: DocumentFile, NeighborCount: MaxNeighborCount, TMMatchLimit: MaxTMMatchLimit}
	got, err := in.Normalize()
	if err != nil {
		t.Fatalf("Normalize: %v", err)
	}
	if got != in {
		t.Errorf("got %+v, want %+v", got, in)
	}
}

func TestContextNormalize_RejectsOutOfRange(t *testing.T) {
	for name, c := range map[string]Context{
		"unknown mode":        {Mode: "everything"},
		"negative neighbors":  {NeighborCount: -1},
		"too many neighbors":  {NeighborCount: MaxNeighborCount + 1},
		"negative TM limit":   {TMMatchLimit: -1},
		"too many TM matches": {TMMatchLimit: MaxTMMatchLimit + 1},
	} {
		if _, err := c.Normalize(); err == nil {
			t.Errorf("%s: Normalize accepted %+v", name, c)
		}
	}
}
