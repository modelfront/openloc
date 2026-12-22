package parser

import (
	"reflect"
	"strings"
	"testing"
)

// limitWithAttributes reads the maxlen attribute as the limit and translates
// the given attributes.
func limitWithAttributes(attrs map[string][]string) XML {
	o := DefaultXMLOptions()
	o.Attributes = attrs
	o.Limit = XMLLimit{Kind: XMLLimitAttribute, Name: "maxlen"}
	return XML{Options: &o}
}

// A translated attribute value is a label of its own: the element's limit is
// for its text only.
func TestXMLLimitWithTranslatedAttributes(t *testing.T) {
	p := limitWithAttributes(map[string][]string{"string": {"title"}})
	src := `<strings><string maxlen="10" title="Save button">Save the file. Then close it.</string></strings>`

	got := limitSegs(t, p, src)
	want := []limitSeg{{"Save button", 0}, {"Save the file. Then close it.", 10}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("segments = %v, want %v", got, want)
	}

	_, out := xmlParseAndExport(t, p, []byte(src))
	wantOut := `<strings><string maxlen="10" title="T: Save button">T: Save the file. Then close it.</string></strings>`
	if string(out) != wantOut {
		t.Errorf("export =\n%s\nwant\n%s", out, wantOut)
	}
}

// The attribute that holds the limit is never a segment, even when the
// configuration names it, or every attribute, as translated: a translator
// must not change the number.
func TestXMLLimitAttributeIsNeverTranslated(t *testing.T) {
	src := `<strings><string maxlen="10" title="Save button">Save</string></strings>`
	for name, attrs := range map[string]map[string][]string{
		"named":         {"string": {"maxlen", "title"}},
		"every element": {XMLAnyElement: {"maxlen", "title"}},
	} {
		t.Run(name, func(t *testing.T) {
			p := limitWithAttributes(attrs)
			got := limitSegs(t, p, src)
			want := []limitSeg{{"Save button", 0}, {"Save", 10}}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("segments = %v, want %v", got, want)
			}
			_, out := xmlParseAndExport(t, p, []byte(src))
			if !strings.Contains(string(out), `maxlen="10"`) {
				t.Errorf("export changed the limit:\n%s", out)
			}
		})
	}

	// Another attribute of the same name is text as usual when no limit is read.
	plain := mustParseXML(t, xmlWithAttributes(map[string][]string{"string": {"maxlen"}}), src)
	if len(plain) != 2 || plain[0].Text != "10" {
		t.Errorf("without a limit: segments = %+v, want the maxlen value first", plain)
	}
}

// A MadCap Flare configuration reads a limit like a generic XML one.
func TestFlareLimit(t *testing.T) {
	o := DefaultFlareOptions()
	o.Limit = XMLLimit{Kind: XMLLimitAttribute, Name: "maxlen"}
	src := `<?xml version="1.0" encoding="utf-8"?>
<html xmlns:MadCap="http://www.madcapsoftware.com/Schemas/MadCap.xsd"><body>` +
		`<p maxlen="40">Save the file. Then close it.</p><p>Open the file. Then read it.</p></body></html>`
	segs, err := Flare{Options: &o}.Parse([]byte(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	got := make([]limitSeg, len(segs))
	for i, s := range segs {
		got[i] = limitSeg{Text: s.Text, Limit: s.MaxLength}
	}
	want := []limitSeg{{"Save the file. Then close it.", 40}, {"Open the file.", 0}, {"Then read it.", 0}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("segments = %v, want %v", got, want)
	}
}
