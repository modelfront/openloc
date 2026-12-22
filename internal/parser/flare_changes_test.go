package parser

import (
	"strings"
	"testing"
)

// testdata/flare/tracked-changes.htm is written for these tests: MadCap
// documents only that the list sits in <head> and that changed elements
// carry MadCap:changes. Change 1 is an insertion, change 2 a deletion.

func TestFlare_HasTrackedChanges(t *testing.T) {
	for name, tc := range map[string]struct {
		src  string
		want bool
	}{
		"a change list and marks": {string(readFlareFixture(t, "tracked-changes.htm")), true},
		"a change element alone":  {`<html><body><p>A <MadCap:change MadCap:changes="9">b</MadCap:change></p></body></html>`, true},
		"a changed element alone": {`<html><body><p MadCap:changes="9">A</p></body></html>`, true},
		"a change list alone":     {`<html><head><MadCap:changeData /></head><body><p>A</p></body></html>`, true},
		"no changes":              {`<html><body><p>Use <MadCap:variable name="General.Product" />.</p></body></html>`, false},
		"the words in text":       {`<html><body><p>MadCap:change is a Flare element.</p></body></html>`, false},
		"not well-formed":         {`<html><body><p MadCap:changes="1">A</body></html>`, false},
	} {
		if got := FlareHasTrackedChanges([]byte(tc.src)); got != tc.want {
			t.Errorf("%s: FlareHasTrackedChanges = %v, want %v", name, got, tc.want)
		}
	}
}

// A topic with tracked changes reads as Flare's Accept All leaves it, and its
// translated file is clean: no deleted text, no marks, no change list.
func TestFlare_TrackedChangesReadAsAccepted(t *testing.T) {
	src := readFlareFixture(t, "tracked-changes.htm")
	segs, err := Flare{}.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	keys, texts := flareKeysAndTexts(segs)
	want := []string{"Installing the pump", "Turn off the main power.", "Wear gloves.", "Open the cover."}
	if strings.Join(texts, "|") != strings.Join(want, "|") {
		t.Fatalf("segments = %q %q, want the accepted texts %q", keys, texts, want)
	}

	german := map[string]string{}
	for i, de := range []string{"Installieren der Pumpe", "Schalten Sie den Hauptstrom aus.", "Tragen Sie Handschuhe.", "Öffnen Sie die Abdeckung."} {
		german[keys[i]] = de
	}
	got := flareGerman(t, Flare{}, src, german)
	for _, gone := range []string{"MadCap:change", "first", "Call the office", "RemoveChange"} {
		if strings.Contains(got, gone) {
			t.Errorf("export still has %q\n%s", gone, got)
		}
	}
	for _, kept := range []string{
		`<p>Schalten Sie den Hauptstrom aus.</p>`,
		`<p>Tragen Sie Handschuhe.</p>`,
		`<p>Öffnen Sie die Abdeckung.</p>`,
		`xml:lang="de-de"`,
	} {
		if !strings.Contains(got, kept) {
			t.Errorf("export lacks %s\n%s", kept, got)
		}
	}
	if _, err := parseXMLDoc([]byte(got)); err != nil {
		t.Errorf("export is not well-formed: %v\n%s", err, got)
	}
}

// A change id the list does not name is kept: text is never dropped unless
// the list says it is deleted.
func TestFlare_UnknownChangeIsKept(t *testing.T) {
	segs, err := Flare{}.Parse([]byte(`<html xmlns:MadCap="http://www.madcapsoftware.com/Schemas/MadCap.xsd"><body>` +
		`<p>Keep <MadCap:change MadCap:changes="7">this</MadCap:change> text.</p></body></html>`))
	if err != nil {
		t.Fatal(err)
	}
	// No rich text: the mark is gone, not a tag around the word.
	if len(segs) != 1 || segs[0].Text != "Keep this text." || segs[0].RichText != "" {
		t.Errorf("segments = %+v, want the text with its mark taken off", segs)
	}
}

// A deletion is named by its entry or by its type, and an element marked with
// several ids is deleted when any of them is a deletion.
func TestFlare_RemovedChangeRules(t *testing.T) {
	const head = `<html xmlns:MadCap="http://www.madcapsoftware.com/Schemas/MadCap.xsd"><head><MadCap:changeData>` +
		`<MadCap:AddChange MadCap:id="1" />` +
		`<MadCap:Change MadCap:id="2" MadCap:type="Remove" />` +
		`<MadCap:Change MadCap:id="3" MadCap:type="delete" />` +
		`<MadCap:Change MadCap:id="4" MadCap:type="Add" />` +
		`</MadCap:changeData></head><body>`
	segs, err := Flare{}.Parse([]byte(head +
		`<p MadCap:changes="2">Typed remove.</p>` +
		`<p MadCap:changes="3">Typed delete.</p>` +
		`<p MadCap:changes="1 2">Spaced list.</p>` +
		`<p MadCap:changes="4,3">Comma list.</p>` +
		`<p MadCap:changes="1 4">Kept list.</p>` +
		`</body></html>`))
	if err != nil {
		t.Fatal(err)
	}
	_, texts := flareKeysAndTexts(segs)
	if got := strings.Join(texts, "|"); got != "Kept list." {
		t.Errorf("segments = %q, want only the paragraph no deletion names", texts)
	}
}
