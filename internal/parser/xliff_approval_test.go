package parser

import (
	"os"
	"strings"
	"testing"
)

// approvals reads each segment's approval marker back from a parsed file.
func approvals(t *testing.T, doc []byte) map[string]string {
	t.Helper()
	segs, err := XLIFF{}.Parse(doc)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, s := range segs {
		if s.Meta != nil {
			out[s.Key] = s.Meta.Approval
		}
	}
	return out
}

// A rebuilt SDLXLIFF records who confirmed each segment as an sdl:value of
// its sdl:seg, where Trados keeps metadata, and writes nothing outside the
// SDL schema: Trados flags every attribute it does not declare.
func TestXLIFFReconstructWithState_SDLXLIFFApprovalValue(t *testing.T) {
	original, err := os.ReadFile("testdata/meta.sdlxliff")
	if err != nil {
		t.Fatal(err)
	}
	out, err := XLIFF{}.ReconstructWithState(original,
		map[string]string{"u1": "Eins.", "u2:2": "Zwei.", "u2:3": "Drei.", "u3": "Vier.", "u4": "Fünf."},
		map[string]SegmentState{
			"u1":   {Confirmed: true, Approval: "auto"},
			"u2:2": {Confirmed: true, Approval: "human"},
			"u2:3": {Confirmed: true, Approval: "assistant"},
			"u3":   {Confirmed: true, Approval: "human"},
			"u4":   {}, // unconfirmed: no value
		})
	if err != nil {
		t.Fatal(err)
	}
	doc := string(out)
	if strings.Contains(doc, "openloc") {
		t.Errorf("a rebuilt SDLXLIFF must not carry openloc attributes or namespaces:\n%s", doc)
	}
	for _, want := range []string{
		`<sdl:value key="SegmentIdentityHash">h1</sdl:value><sdl:value key="OpenLocApproval">auto</sdl:value></sdl:seg>`,
		`<sdl:prev-origin origin="tm" origin-system="Example TM" percent="85"/><sdl:value key="OpenLocApproval">human</sdl:value></sdl:seg>`,
		`<sdl:value key="OpenLocApproval">assistant</sdl:value></sdl:seg>`,
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("export lacks %s", want)
		}
	}
	got := approvals(t, out)
	for key, want := range map[string]string{"u1": "auto", "u2:2": "human", "u2:3": "assistant", "u3": "human", "u4": ""} {
		if got[key] != want {
			t.Errorf("%s reads back approval %q, want %q", key, got[key], want)
		}
	}
}

// Rebuilding a file that already carries an approval replaces it: a segment
// no longer confirmed loses it, so the value never says more than the state.
func TestXLIFFReconstructWithState_SDLXLIFFApprovalReplaced(t *testing.T) {
	original, err := os.ReadFile("testdata/meta.sdlxliff")
	if err != nil {
		t.Fatal(err)
	}
	first, err := XLIFF{}.ReconstructWithState(original, map[string]string{"u1": "Eins.", "u3": "Vier."},
		map[string]SegmentState{"u1": {Confirmed: true, Approval: "human"}, "u3": {Confirmed: true, Approval: "human"}})
	if err != nil {
		t.Fatal(err)
	}
	second, err := XLIFF{}.ReconstructWithState(first, map[string]string{"u1": "Eins!", "u3": "Vier!"},
		map[string]SegmentState{"u1": {Confirmed: true, Approval: "auto"}, "u3": {MayClear: true}})
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(second), `key="OpenLocApproval"`); n != 1 {
		t.Errorf("want exactly one approval value, got %d:\n%s", n, second)
	}
	got := approvals(t, second)
	if got["u1"] != "auto" || got["u3"] != "" {
		t.Errorf("approvals after the second rebuild: %v", got)
	}
}

// An approval an SDLXLIFF carries as a trans-unit attribute reads back.
func TestXLIFFParse_SDLXLIFFUnitApprovalStillRead(t *testing.T) {
	doc := []byte(`<?xml version="1.0" encoding="utf-8"?>
<xliff xmlns:sdl="http://sdl.com/FileTypes/SdlXliff/1.0" xmlns="urn:oasis:names:tc:xliff:document:1.2" xmlns:openloc="urn:openloc:xliff" version="1.2" sdl:version="1.0"><file original="a.docx" datatype="x-sdlfilterframework2" source-language="en-US" target-language="de-DE"><header/><body>
<trans-unit id="k" openloc:approval="auto"><source>A</source><seg-source><mrk mtype="seg" mid="1">A</mrk></seg-source><target><mrk mtype="seg" mid="1">B</mrk></target><sdl:seg-defs><sdl:seg id="1" conf="Translated"/></sdl:seg-defs></trans-unit>
</body></file></xliff>`)
	if got := approvals(t, doc)["k"]; got != "auto" {
		t.Errorf("approval %q, want auto", got)
	}
}

// A rebuilt XLIFF 2 carries the marker on <unit>, the element that allows
// it, and reads it back for each of the unit's segments.
func TestXLIFF2ReconstructWithState_ApprovalMarker(t *testing.T) {
	out, err := XLIFF{}.ReconstructWithState(readXLIFF2Fixture(t),
		map[string]string{"greeting": "Bonjour", "intro:a": "Première.", "intro:b": "Deuxième.", "login.title": "Connexion"},
		map[string]SegmentState{
			"greeting":    {MayClear: true},
			"intro:a":     {Confirmed: true, Approval: "human"},
			"intro:b":     {Confirmed: true, Approval: "auto"},
			"login.title": {Confirmed: true, Approval: "human"},
		})
	if err != nil {
		t.Fatal(err)
	}
	doc := string(out)
	for _, want := range []string{`xmlns:openloc="urn:openloc:xliff"`, `<unit id="intro" openloc:approval="auto">`, `<unit id="login.title" openloc:approval="human">`} {
		if !strings.Contains(doc, want) {
			t.Errorf("export lacks %s", want)
		}
	}
	if strings.Contains(doc, `<unit id="greeting" name="home.greeting" slr:sizeRestriction="20" openloc:approval`) {
		t.Error("an unconfirmed unit got an approval marker")
	}
	got := approvals(t, out)
	if got["intro:a"] != "auto" || got["intro:b"] != "auto" || got["login.title"] != "human" || got["greeting"] != "" {
		t.Errorf("approvals read back = %v", got)
	}
}

// Without states, a rebuild writes no marker and leaves the root alone.
func TestXLIFFReconstruct_NoStateNoApprovalMarker(t *testing.T) {
	original, err := os.ReadFile("testdata/meta.sdlxliff")
	if err != nil {
		t.Fatal(err)
	}
	out, err := XLIFF{}.Reconstruct(original, map[string]string{"u1": "Eins."})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), "openloc") {
		t.Error("a rebuild without states wrote OpenLoc markup")
	}
}

func TestCautiousApproval(t *testing.T) {
	for _, tc := range []struct{ a, b, want string }{
		{"human", "auto", "auto"}, {"auto", "assistant", "auto"}, {"human", "assistant", "assistant"},
		{"", "human", "human"}, {"human", "", "human"}, {"", "", ""},
	} {
		if got := CautiousApproval(tc.a, tc.b); got != tc.want {
			t.Errorf("CautiousApproval(%q, %q) = %q, want %q", tc.a, tc.b, got, tc.want)
		}
	}
}
