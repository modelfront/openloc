package parser

import (
	"bytes"
	"encoding/xml"
	"io"
	"strings"
	"testing"
)

// codesFR is the "codes" unit's French translation as the editor stores it:
// the source's chips, around translated text.
func codesFR(t *testing.T) string {
	t.Helper()
	src := parseXLIFF2Fixture(t)["codes"].RichText
	return strings.NewReplacer("Click ", "Cliquez ", ">here<", ">ici<", " now<", " maintenant<", " and ", " et ", ">bold<", ">gras<").Replace(src)
}

const codesFRXML = `Cliquez <pc id="1" dataRefStart="d1" dataRefEnd="d2" fs:fs="b">ici</pc> maintenant<ph id="2" dataRef="d3"/> et <sc id="3" dataRef="d1"/>gras<ec startRef="3" dataRef="d2"/> <mrk id="m1" translate="no">ACME</mrk>.<sm id="m2" type="comment" value="check"/>x<em startRef="m2"/>`

func assertWellFormed(t *testing.T, doc []byte) {
	t.Helper()
	d := xml.NewDecoder(bytes.NewReader(doc))
	for {
		if _, err := d.Token(); err == io.EOF {
			return
		} else if err != nil {
			t.Fatalf("export is not well-formed XML: %v\n%s", err, doc)
		}
	}
}

func TestXLIFF2Reconstruct_OnlyTargetsChange(t *testing.T) {
	orig := readXLIFF2Fixture(t)
	out, err := XLIFF{}.Reconstruct(orig, map[string]string{
		"greeting":    "Salut",
		"login.title": "Connexion",
		"intro:a":     "Première phrase.",
		"intro:3":     "Troisième & dernière.",
		"codes":       codesFR(t),
		"f2/greeting": "Re-bonjour",
	})
	if err != nil {
		t.Fatalf("Reconstruct: %v", err)
	}
	assertWellFormed(t, out)
	want := strings.NewReplacer(
		"<target>Bonjour</target>", "<target>Salut</target>",
		"<source>Sign in</source>", "<source>Sign in</source><target>Connexion</target>",
		"<source>First sentence.</source>", "<source>First sentence.</source><target>Première phrase.</target>",
		"<target>Troisième phrase.</target>", "<target>Troisième &amp; dernière.</target>",
		"<em startRef=\"m2\"/></source>", "<em startRef=\"m2\"/></source><target>"+codesFRXML+"</target>",
		"<source>Hello again</source>", "<source>Hello again</source><target>Re-bonjour</target>",
	).Replace(string(orig))
	if string(out) != want {
		t.Errorf("export differs from the original outside the targets:\n%s", out)
	}

	segs, err := XLIFF{}.Parse(out)
	if err != nil {
		t.Fatalf("re-parse: %v", err)
	}
	byKey := map[string]Segment{}
	for _, s := range segs {
		byKey[s.Key] = s
	}
	if got := byKey["codes"]; got.TargetRichText != codesFR(t) || got.Target != "Cliquez ici maintenant et gras ACME.x" {
		t.Errorf("codes target re-parsed as %q / %q, want the stored translation back", got.Target, got.TargetRichText)
	}
	if got := byKey["intro:3"].Target; got != "Troisième & dernière." {
		t.Errorf("intro:3 target %q", got)
	}
}

func TestXLIFF2Reconstruct_DeletedChipKeepsTheDocumentWellFormed(t *testing.T) {
	orig := readXLIFF2Fixture(t)
	// The translator removed the end of the mrk and the 1.2-only <it> came
	// from another file's TM: neither has a place in the 2.0 target.
	fr := codesFR(t)
	fr = strings.Replace(fr, `<ept id="m1">&lt;/mrk&gt;</ept>`, "", 1)
	fr += `<it id="9" pos="open">&lt;i&gt;</it>`
	out, err := XLIFF{}.Reconstruct(orig, map[string]string{"codes": fr})
	if err != nil {
		t.Fatalf("Reconstruct: %v", err)
	}
	assertWellFormed(t, out)
	if !strings.Contains(string(out), `<sc id="3" dataRef="d1"/>gras<ec startRef="3" dataRef="d2"/> ACME.<sm id="m2" type="comment" value="check"/>x<em startRef="m2"/></target>`) {
		t.Errorf("unexpected codes target:\n%s", out)
	}
}

func TestXLIFF2ReconstructWithState(t *testing.T) {
	orig := readXLIFF2Fixture(t)
	translations := map[string]string{
		"greeting": "Bonjour", "intro:a": "Première phrase.", "intro:b": "Deuxième phrase.",
		"intro:3": "Troisième phrase.", "login.title": "Connexion",
	}
	out, err := XLIFF{}.ReconstructWithState(orig, translations, map[string]SegmentState{
		// The file's confirmation was read on import and is now cleared.
		"greeting": {MayClear: true},
		// Confirmed in OpenLoc.
		"intro:a":     {Confirmed: true},
		"login.title": {Confirmed: true},
		// Already confirmed at a higher level: kept.
		"intro:b": {Confirmed: true},
		// Not confirmed, but imported before the status was read: kept.
		"intro:3": {},
	})
	if err != nil {
		t.Fatalf("Reconstruct: %v", err)
	}
	for _, want := range []string{
		`<segment id="s1" state="initial">`,
		`<segment id="a" state="translated">`,
		`<segment state="translated">
          <source>Sign in</source>`,
		`<segment id="b" state="reviewed">`,
		`<segment state="final">`,
	} {
		if !strings.Contains(string(out), want) {
			t.Errorf("export lacks %q:\n%s", want, out)
		}
	}
	segs, err := XLIFF{}.Parse(out)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range segs {
		if s.Key == "intro:a" && (s.Meta == nil || !s.Meta.Confirmed) {
			t.Errorf("intro:a re-imports unconfirmed: %+v", s.Meta)
		}
		if s.Key == "greeting" && (s.Meta == nil || s.Meta.Confirmed) {
			t.Errorf("greeting re-imports confirmed: %+v", s.Meta)
		}
	}
}

func TestXLIFF2SentenceBlocks_None(t *testing.T) {
	blocks, err := XLIFF{}.SentenceBlocks(readXLIFF2Fixture(t))
	if err != nil || len(blocks) != 0 {
		t.Errorf("got %d blocks, %v; XLIFF 2 segments are not joined", len(blocks), err)
	}
}

// A segment made only of codes is imported, and its translation (the codes,
// moved or kept) is exported as 2.0 markup.
func TestXLIFF2TagOnlySegment(t *testing.T) {
	doc := `<xliff xmlns="urn:oasis:names:tc:xliff:document:2.0" version="2.0" srcLang="en" trgLang="fr"><file id="f"><unit id="u"><segment><source><ph id="1" equiv="{page}"/></source></segment></unit></file></xliff>`
	segs, err := XLIFF{}.Parse([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	if len(segs) != 1 || segs[0].Text != "" || segs[0].RichText != `<x id="1" equiv="{page}"></x>` {
		t.Fatalf("got %+v", segs)
	}
	out, err := XLIFF{}.Reconstruct([]byte(doc), map[string]string{"u": segs[0].RichText})
	if err != nil {
		t.Fatal(err)
	}
	if want := `<source><ph id="1" equiv="{page}"/></source><target><ph id="1" equiv="{page}"/></target>`; !strings.Contains(string(out), want) {
		t.Errorf("got %s", out)
	}
}

// Empty 2.0 markers come back under their own names; a chip another format
// made (`x-xml-…`, from a TM match) stays a plain placeholder, never a
// made-up 2.0 element.
func TestXLIFF2Export_MarkersAndForeignChips(t *testing.T) {
	got := xliff2FromXLIFF12(`a<x id="m2" type="comment" ctype="x-xliff2-sm"></x>b<x startRef="m2" ctype="x-xliff2-em"></x>` +
		`<x id="9" ctype="x-xml-meta-ref"></x>c`)
	want := `a<sm id="m2" type="comment"/>b<em startRef="m2"/><ph id="9" ctype="x-xml-meta-ref"/>c`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
