package parser

import (
	"os"
	"strings"
	"testing"
)

// A translated SDLXLIFF carries each segment's confirmation and lock back
// into its sdl:seg, so a CAT tool reading the file sees OpenLoc's status.
// Read back, the file gives the states it was written with.
func TestXLIFFReconstructWithState_SDLXLIFF(t *testing.T) {
	original, err := os.ReadFile("testdata/meta.sdlxliff")
	if err != nil {
		t.Fatal(err)
	}
	out, err := XLIFF{}.ReconstructWithState(original,
		map[string]string{
			"u1": "Drücken Sie die Starttaste.", "u2:2": "Öffnen Sie den Deckel.",
			"u2:3": "Ziehen Sie den Filter heraus.", "u3": "Reinigen Sie den Filter wöchentlich.",
			"u4": "Sicherheitshinweise", "u6": "Gewährleistung", "u5": "Drücken Sie die Starttaste.",
		},
		map[string]SegmentState{
			"u1":   {Confirmed: true, MayClear: true}, // Draft + locked → Translated, unlocked
			"u2:2": {MayClear: true},                  // Translated → Draft
			"u2:3": {Confirmed: true, Locked: true},   // Draft → Translated, locked
			"u3":   {Confirmed: true},                 // ApprovedSignOff stays
			"u4":   {Locked: true},                    // stays Draft + locked
			"u6":   {Confirmed: true},                 // no sdl:seg: text only
			"u5":   {},                                // status not read at import: Translated stays
		})
	if err != nil {
		t.Fatal(err)
	}
	segs, err := XLIFF{}.Parse(out)
	if err != nil {
		t.Fatal(err)
	}
	byKey := map[string]Segment{}
	for _, s := range segs {
		byKey[s.Key] = s
	}
	want := map[string]struct {
		conf      string
		locked    bool
		hasMeta   bool
		confirmed bool
	}{
		"u1":   {"Translated", false, true, true},
		"u2:2": {"Draft", false, true, false},
		"u2:3": {"Translated", true, true, true},
		"u3":   {"ApprovedSignOff", false, true, true},
		"u4":   {"Draft", true, true, false},
		"u6":   {"", false, false, false},
		"u5":   {"Translated", false, true, true},
	}
	for key, w := range want {
		m := byKey[key].Meta
		if !w.hasMeta {
			if m != nil {
				t.Errorf("%s: got meta %+v, want none", key, *m)
			}
			continue
		}
		if m == nil {
			t.Errorf("%s: meta missing", key)
			continue
		}
		if m.Raw["conf"] != w.conf || m.Locked != w.locked || m.Confirmed != w.confirmed {
			t.Errorf("%s: conf=%q locked=%v confirmed=%v, want %q %v %v", key, m.Raw["conf"], m.Locked, m.Confirmed, w.conf, w.locked, w.confirmed)
		}
	}
	if got := byKey["u2:3"].Target; got != "Ziehen Sie den Filter heraus." {
		t.Errorf("u2:3 target = %q", got)
	}
	// Everything else in the sdl:seg survives: its origin, score and children.
	for _, keep := range []string{`origin-system="Example TM"`, `<sdl:prev-origin origin="tm"`, `<sdl:rep id="r1"/>`, `percent="99"`} {
		if !strings.Contains(string(out), keep) {
			t.Errorf("output lost %s", keep)
		}
	}
}

// Without states, Reconstruct leaves every sdl:seg as the file had it.
func TestXLIFFReconstruct_LeavesSDLSegAlone(t *testing.T) {
	original, err := os.ReadFile("testdata/meta.sdlxliff")
	if err != nil {
		t.Fatal(err)
	}
	out, err := XLIFF{}.Reconstruct(original, map[string]string{"u1": "Neu"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), `<sdl:seg id="1" locked="true" conf="Draft" origin="tm"`) {
		t.Errorf("Reconstruct changed sdl:seg:\n%s", out)
	}
}

// Sentences joined in the editor merge into their first <mrk>, whose sdl:seg
// takes the run's state.
func TestXLIFFReconstructWithState_JoinedRun(t *testing.T) {
	original, err := os.ReadFile("testdata/meta.sdlxliff")
	if err != nil {
		t.Fatal(err)
	}
	run := xliffRangeKey("u2", "2", "3")
	out, err := XLIFF{}.ReconstructWithState(original,
		map[string]string{run: "Deckel öffnen, Filter entfernen."},
		map[string]SegmentState{run: {Confirmed: true, Locked: true}})
	if err != nil {
		t.Fatal(err)
	}
	segs, err := XLIFF{}.Parse(out)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range segs {
		if s.Key != "u2" {
			continue
		}
		if m := s.Meta; m == nil || m.Raw["conf"] != "Translated" || !m.Locked {
			t.Errorf("joined run meta = %+v, want conf=Translated locked", m)
		}
		return
	}
	t.Fatalf("joined unit u2 missing from %v", segs)
}

// A match a person edited in OpenLoc goes back as Trados records an edit:
// origin interactive, with the match it replaced as the nearest
// sdl:prev-origin (an older one nests inside it). Read back, the file gives
// the same edited match. A segment the file already records as edited, and
// one that is not edited, keep their sdl:seg.
func TestXLIFFReconstructWithState_SDLXLIFFEditedMatch(t *testing.T) {
	original, err := os.ReadFile("testdata/meta.sdlxliff")
	if err != nil {
		t.Fatal(err)
	}
	nested := strings.Replace(string(original),
		`<sdl:seg id="3" conf="Draft" origin="tm" origin-system="Example TM" percent="99"/>`,
		`<sdl:seg id="3" conf="Draft" origin="tm" origin-system="Example TM" percent="99"><sdl:prev-origin origin="mt"/></sdl:seg>`, 1)
	if nested == string(original) {
		t.Fatal("fixture changed: u2:3's sdl:seg not found")
	}
	translations := map[string]string{
		"u1": "Drücken Sie jetzt die Starttaste.", "u2:2": "Öffnen Sie den Deckel.",
		"u2:3": "Ziehen Sie den Filter heraus.", "u3": "Reinigen Sie den Filter jede Woche.",
		"u4": "Hinweise zur Sicherheit", "u5": "Drücken Sie die Starttaste.",
	}
	out, err := XLIFF{}.ReconstructWithState([]byte(nested), translations, map[string]SegmentState{
		"u1":   {Locked: true, Edited: true},    // tm 100 with an sdl:value child
		"u2:2": {Confirmed: true, Edited: true}, // already interactive
		"u2:3": {Edited: true},                  // tm 99 over an older mt
		"u3":   {Confirmed: true, Edited: true}, // mt
		"u4":   {Locked: true, Edited: true},    // document-match, self-closing
		"u5":   {Confirmed: true},               // not edited
	})
	if err != nil {
		t.Fatal(err)
	}
	segs, err := XLIFF{}.Parse(out)
	if err != nil {
		t.Fatalf("reconstructed file does not parse: %v\n%s", err, out)
	}
	byKey := map[string]Segment{}
	for _, s := range segs {
		byKey[s.Key] = s
	}
	checkMeta(t, byKey, map[string]wantMeta{
		"u1":   {locked: true, origin: MetaOriginTM, percent: 100, edited: true},
		"u2:2": {confirmed: true, origin: MetaOriginTM, percent: 85, edited: true},
		"u2:3": {origin: MetaOriginTM, percent: 99, edited: true},
		"u3":   {confirmed: true, origin: MetaOriginMT, percent: -1, edited: true},
		"u4":   {locked: true, origin: MetaOriginTM, percent: 101, edited: true},
		"u5":   {confirmed: true, origin: MetaOriginTM, percent: 100},
		"u6":   {none: true},
	})
	for _, want := range []string{
		`<sdl:seg id="1" locked="true" conf="Draft" origin="interactive"><sdl:prev-origin origin="tm" origin-system="Example TM" percent="100"/><sdl:value key="SegmentIdentityHash">h1</sdl:value></sdl:seg>`,
		`<sdl:seg id="2" conf="Translated" origin="interactive"><sdl:prev-origin origin="tm" origin-system="Example TM" percent="85"/></sdl:seg>`,
		`<sdl:seg id="3" conf="Draft" origin="interactive"><sdl:prev-origin origin="tm" origin-system="Example TM" percent="99"><sdl:prev-origin origin="mt"/></sdl:prev-origin></sdl:seg>`,
		`<sdl:seg id="4" conf="ApprovedSignOff" origin="interactive"><sdl:prev-origin origin="mt" origin-system="Example MT"/></sdl:seg>`,
		`<sdl:seg id="5" locked="true" conf="Draft" origin="interactive"><sdl:prev-origin origin="document-match" percent="100"/></sdl:seg>`,
		`<sdl:seg id="6" conf="Translated" origin="auto-propagated" percent="100"><sdl:rep id="r1"/></sdl:seg>`,
	} {
		if !strings.Contains(string(out), want) {
			t.Errorf("output lacks %s", want)
		}
	}
}

// An auto-propagated fill with a percent is a match like a TM fill: edited in
// OpenLoc, it downloads as an edit of that match and reads back as one. One
// without a percent is a translator's text and keeps its sdl:seg.
func TestXLIFFReconstructWithState_SDLXLIFFEditedPropagatedMatch(t *testing.T) {
	doc := sdlDoc(
		sdlUnit("1", `origin="auto-propagated" percent="100"`, ""),
		sdlUnit("2", `origin="auto-propagated"`, ""))
	out, err := XLIFF{}.ReconstructWithState([]byte(doc), map[string]string{"1": "C.", "2": "C."}, map[string]SegmentState{
		"1": {Confirmed: true, Edited: true},
		"2": {Confirmed: true, Edited: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`<sdl:seg id="1" conf="Translated" origin="interactive"><sdl:prev-origin origin="auto-propagated" percent="100"/></sdl:seg>`,
		`<sdl:seg id="2" conf="Translated" origin="auto-propagated"></sdl:seg>`,
	} {
		if !strings.Contains(string(out), want) {
			t.Errorf("output lacks %s\n%s", want, out)
		}
	}
	checkMeta(t, parseSDLDoc(t, string(out)), map[string]wantMeta{
		"1": {confirmed: true, origin: MetaOriginTM, percent: 100, edited: true},
		"2": {confirmed: true, origin: MetaOriginHuman, percent: -1},
	})
}

// sdlSegStart returns the sdl:seg start tag with id in doc.
func sdlSegStart(t *testing.T, doc, id string) string {
	t.Helper()
	for _, tag := range sdlSegTag.FindAllString(doc, -1) {
		if v, ok := tagAttr(tag, "id"); ok && v == id {
			return tag
		}
	}
	t.Fatalf("no sdl:seg %s in\n%s", id, doc)
	return ""
}

// A TM or MT fill OpenLoc made is written on the sdl:seg as Trados records
// one, replacing whatever fill the sdl:seg had: a TM match with its percent,
// a context match (101) as a 100% match on source and target, MT and AI
// post-editing as MT. An edited fill becomes an edit of that match. A
// segment whose fill the file recorded keeps its sdl:seg. Read back, the file
// gives the fills OpenLoc made.
func TestXLIFFReconstructWithState_SDLXLIFFOpenLocFill(t *testing.T) {
	pct := func(p int16) *int16 { return &p }
	doc := sdlDoc(
		sdlUnit("1", "", ""),
		sdlUnit("2", "", ""),
		sdlUnit("3", "", ""),
		sdlUnit("4", "", ""),
		sdlUnit("5", `origin="tm" origin-system="Example TM" percent="70"`, ""),
		sdlUnit("6", `origin="mt" origin-system="Example MT"`, ""))
	translations := map[string]string{"1": "B.", "2": "B.", "3": "B.", "4": "B.", "5": "B.", "6": "B."}
	out, err := XLIFF{}.ReconstructWithState([]byte(doc), translations, map[string]SegmentState{
		"1": {Fill: MetaOriginTM, FillPercent: pct(90)},
		"2": {Confirmed: true, Fill: MetaOriginTM, FillPercent: pct(101)},
		"3": {Fill: MetaOriginMT},
		"4": {Fill: MetaOriginTM, FillPercent: pct(85), Edited: true},
		"5": {Confirmed: true},
		"6": {Fill: MetaOriginTM, FillPercent: pct(95)},
	})
	if err != nil {
		t.Fatal(err)
	}
	got := string(out)
	want := map[string]map[string]string{
		"1": {"conf": "Draft", "origin": "tm", "percent": "90"},
		"2": {"conf": "Translated", "origin": "tm", "percent": "100", "text-match": "SourceAndTarget"},
		"3": {"conf": "Draft", "origin": "mt"},
		"4": {"conf": "Draft", "origin": "interactive"},
		"5": {"conf": "Translated", "origin": "tm", "origin-system": "Example TM", "percent": "70"},
		"6": {"conf": "Draft", "origin": "tm", "percent": "95"},
	}
	for id, attrs := range want {
		tag := sdlSegStart(t, got, id)
		for _, name := range sdlMatchAttrs {
			v, ok := tagAttr(tag, name)
			if w, wok := attrs[name]; ok != wok || v != w {
				t.Errorf("sdl:seg %s: %s = %q (present %v), want %q\n%s", id, name, v, ok, w, tag)
			}
		}
		if v, _ := tagAttr(tag, "conf"); v != attrs["conf"] {
			t.Errorf("sdl:seg %s: conf = %q, want %q", id, v, attrs["conf"])
		}
	}
	if !strings.Contains(got, `<sdl:prev-origin origin="tm" percent="85"/>`) {
		t.Errorf("sdl:seg 4 lacks the edited 85%% match as its prev-origin\n%s", got)
	}
	checkMeta(t, parseSDLDoc(t, got), map[string]wantMeta{
		"1": {origin: MetaOriginTM, percent: 90},
		"2": {confirmed: true, origin: MetaOriginTM, percent: 101},
		"3": {origin: MetaOriginMT, percent: -1},
		"4": {origin: MetaOriginTM, percent: 85, edited: true},
		"5": {confirmed: true, origin: MetaOriginTM, percent: 70},
		"6": {origin: MetaOriginTM, percent: 95},
	})
}
