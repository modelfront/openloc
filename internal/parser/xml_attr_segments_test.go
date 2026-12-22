package parser

import (
	"reflect"
	"strings"
	"testing"
)

func xmlWithAttributes(attrs map[string][]string) XML {
	o := DefaultXMLOptions()
	o.Attributes = attrs
	return XML{Options: &o}
}

func xmlSegmentKeys(segments []Segment) []string {
	out := make([]string, len(segments))
	for i, s := range segments {
		out[i] = s.Key
	}
	return out
}

func mustParseXML(t *testing.T, p XML, src string) []Segment {
	t.Helper()
	segments, err := p.Parse([]byte(src))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	return segments
}

func mustReconstructXML(t *testing.T, p XML, src string, translations map[string]string) string {
	t.Helper()
	out, err := p.Reconstruct([]byte(src), translations)
	if err != nil {
		t.Fatalf("Reconstruct: %v", err)
	}
	return string(out)
}

const xmlAttrTOC = `<?xml version="1.0" encoding="utf-8"?>
<Toc Version="1">
  <Entry
    Title="Getting started"
    Link="/a.htm">
    <Entry Title='Install &amp; run' Link="/b.htm" />
  </Entry>
  <Entry Title="" Link="/c.htm" />
  <Entry Title="   " />
  <Entry Link="/d.htm" />
</Toc>
`

// A document whose text is all in attributes: a parent's attribute comes
// before its children's, and an empty or blank value is no segment.
func TestXMLAttributes_SegmentsInDocumentOrder(t *testing.T) {
	p := xmlWithAttributes(map[string][]string{"Entry": {"Title"}})
	segments := mustParseXML(t, p, xmlAttrTOC)

	wantKeys := []string{"/Toc/Entry[1]/@Title", "/Toc/Entry[1]/Entry/@Title"}
	if got := xmlSegmentKeys(segments); !reflect.DeepEqual(got, wantKeys) {
		t.Fatalf("keys = %q, want %q", got, wantKeys)
	}
	wantTexts := []string{"Getting started", "Install & run"}
	if got := xmlSegmentTexts(segments); !reflect.DeepEqual(got, wantTexts) {
		t.Fatalf("texts = %q, want %q", got, wantTexts)
	}
	for i, s := range segments {
		if s.RichText != "" {
			t.Errorf("segment %d has tags: %q", i, s.RichText)
		}
		if s.Position != i {
			t.Errorf("segment %d has position %d", i, s.Position)
		}
	}
}

func TestXMLAttributes_ExportWritesOnlyTheValue(t *testing.T) {
	p := xmlWithAttributes(map[string][]string{"Entry": {"Title"}})

	if got := mustReconstructXML(t, p, xmlAttrTOC, map[string]string{}); got != xmlAttrTOC {
		t.Fatalf("export with no translation changed the file:\n%s", got)
	}

	got := mustReconstructXML(t, p, xmlAttrTOC, map[string]string{
		"/Toc/Entry[1]/@Title":       `Erste "Schritte" <jetzt>`,
		"/Toc/Entry[1]/Entry/@Title": "Installieren & 'starten'\nZeile",
	})
	want := strings.NewReplacer(
		`Title="Getting started"`, `Title="Erste &quot;Schritte&quot; &lt;jetzt&gt;"`,
		`Title='Install &amp; run'`, `Title='Installieren &amp; &apos;starten&apos;&#xA;Zeile'`,
	).Replace(xmlAttrTOC)
	if got != want {
		t.Fatalf("export =\n%s\nwant\n%s", got, want)
	}

	// The exported file reads back as the translations.
	again := mustParseXML(t, p, got)
	wantTexts := []string{`Erste "Schritte" <jetzt>`, "Installieren & 'starten'\nZeile"}
	if texts := xmlSegmentTexts(again); !reflect.DeepEqual(texts, wantTexts) {
		t.Fatalf("re-parsed texts = %q, want %q", texts, wantTexts)
	}
}

// Spaces at the edges of a value stay in the file and out of the segment.
func TestXMLAttributes_EdgeSpacesStayOutside(t *testing.T) {
	const src = `<r><e t="  Hello world.  Second one. "/></r>`
	p := xmlWithAttributes(map[string][]string{"e": {"t"}})
	segments := mustParseXML(t, p, src)
	if got, want := xmlSegmentTexts(segments), []string{"Hello world.  Second one."}; !reflect.DeepEqual(got, want) {
		t.Fatalf("texts = %q, want %q (one segment, never split into sentences)", got, want)
	}
	got := mustReconstructXML(t, p, src, map[string]string{"/r/e/@t": "Hallo"})
	if want := `<r><e t="  Hallo "/></r>`; got != want {
		t.Fatalf("export = %s, want %s", got, want)
	}
}

func TestXMLAttributes_AnyElementAndPrefixedNames(t *testing.T) {
	const src = `<doc xmlns:xlink="http://www.w3.org/1999/xlink" xmlns:title="urn:x">` +
		`<img alt="A cat" src="cat.png"/>` +
		`<fig alt="A dog" title="Dog" xlink:title="Link text"><cap>Caption</cap></fig>` +
		`</doc>`
	p := xmlWithAttributes(map[string][]string{"*": {"alt"}, "fig": {"title"}})
	segments := mustParseXML(t, p, src)

	wantKeys := []string{
		"/doc/img/@alt",
		"/doc/fig/@alt", "/doc/fig/@title", "/doc/fig/@xlink:title",
		"/doc/fig/cap",
	}
	if got := xmlSegmentKeys(segments); !reflect.DeepEqual(got, wantKeys) {
		t.Fatalf("keys = %q, want %q", got, wantKeys)
	}

	got := mustReconstructXML(t, p, src, map[string]string{
		"/doc/fig/@title":       "Hund",
		"/doc/fig/@xlink:title": "Linktext",
	})
	want := strings.NewReplacer(` title="Dog"`, ` title="Hund"`, `xlink:title="Link text"`, `xlink:title="Linktext"`).Replace(src)
	if got != want {
		t.Fatalf("export = %s\nwant %s", got, want)
	}
}

const xmlAttrInline = `<doc><p>Press the <img src="b.png" alt="Red button"/> button. ` +
	`Then <kw term="Start"/>wait for <b title="Bold hint">it</b>.</p></doc>`

// Attributes of the tags inside a text follow that text's segments.
func TestXMLAttributes_InlineElementsFollowTheirText(t *testing.T) {
	p := xmlWithAttributes(map[string][]string{"img": {"alt"}, "kw": {"term"}, "b": {"title"}})
	segments := mustParseXML(t, p, xmlAttrInline)

	wantKeys := []string{"/doc/p#1", "/doc/p#2", "/doc/p/img/@alt", "/doc/p/kw/@term", "/doc/p/b/@title"}
	if got := xmlSegmentKeys(segments); !reflect.DeepEqual(got, wantKeys) {
		t.Fatalf("keys = %q, want %q", got, wantKeys)
	}
	wantTexts := []string{"Press the  button.", "Then wait for it.", "Red button", "Start", "Bold hint"}
	if got := xmlSegmentTexts(segments); !reflect.DeepEqual(got, wantTexts) {
		t.Fatalf("texts = %q, want %q", got, wantTexts)
	}

	blocks, err := p.SentenceBlocks([]byte(xmlAttrInline))
	if err != nil {
		t.Fatalf("SentenceBlocks: %v", err)
	}
	if len(blocks) != 1 || !reflect.DeepEqual(blocks[0].Keys, []string{"/doc/p#1", "/doc/p#2"}) {
		t.Fatalf("sentence blocks = %+v, want one block of the two sentences", blocks)
	}
}

func TestXMLAttributes_ExportInsideATranslatedText(t *testing.T) {
	p := xmlWithAttributes(map[string][]string{"img": {"alt"}, "kw": {"term"}, "b": {"title"}})
	segments := mustParseXML(t, p, xmlAttrInline)
	rich := map[string]string{}
	for _, s := range segments {
		rich[s.Key] = s.RichText
	}
	attrs := map[string]string{
		"/doc/p/img/@alt": "Roter Knopf",
		"/doc/p/kw/@term": "Start & Stopp",
		"/doc/p/b/@title": "Fetter Hinweis",
	}
	withAttrs := strings.NewReplacer(
		`alt="Red button"`, `alt="Roter Knopf"`,
		`term="Start"`, `term="Start &amp; Stopp"`,
		`title="Bold hint"`, `title="Fetter Hinweis"`,
	)

	t.Run("text not translated", func(t *testing.T) {
		got := mustReconstructXML(t, p, xmlAttrInline, attrs)
		if want := withAttrs.Replace(xmlAttrInline); got != want {
			t.Fatalf("export = %s\nwant %s", got, want)
		}
	})

	t.Run("text translated", func(t *testing.T) {
		translations := map[string]string{
			"/doc/p#1": strings.NewReplacer("Press the", "Drücke den", "button.", "Knopf.").Replace(rich["/doc/p#1"]),
			"/doc/p#2": strings.NewReplacer("Then", "Dann", "wait for", "warte auf", ">it<", ">es<").Replace(rich["/doc/p#2"]),
		}
		for k, v := range attrs {
			translations[k] = v
		}
		got := mustReconstructXML(t, p, xmlAttrInline, translations)
		want := `<doc><p>Drücke den <img src="b.png" alt="Roter Knopf"/> Knopf. ` +
			`Dann <kw term="Start &amp; Stopp"/>warte auf <b title="Fetter Hinweis">es</b>.</p></doc>`
		if got != want {
			t.Fatalf("export = %s\nwant %s", got, want)
		}
	})

	t.Run("sentences joined", func(t *testing.T) {
		blocks, err := p.SentenceBlocks([]byte(xmlAttrInline))
		if err != nil {
			t.Fatalf("SentenceBlocks: %v", err)
		}
		run, err := blocks[0].run(0, 1)
		if err != nil {
			t.Fatalf("run: %v", err)
		}
		translations := map[string]string{run.Key: strings.ReplaceAll(run.Rich, "Press the", "Drücke den")}
		for k, v := range attrs {
			translations[k] = v
		}
		got := mustReconstructXML(t, p, xmlAttrInline, translations)
		want := withAttrs.Replace(strings.ReplaceAll(xmlAttrInline, "Press the", "Drücke den"))
		if got != want {
			t.Fatalf("export = %s\nwant %s", got, want)
		}
	})

	t.Run("tag deleted by the translator", func(t *testing.T) {
		translations := map[string]string{"/doc/p#1": "Drücke den Knopf.", "/doc/p/img/@alt": "Roter Knopf"}
		got := mustReconstructXML(t, p, xmlAttrInline, translations)
		want := `<doc><p>Drücke den Knopf. ` +
			`Then <kw term="Start"/>wait for <b title="Bold hint">it</b>.</p></doc>`
		if got != want {
			t.Fatalf("export = %s\nwant %s", got, want)
		}
	})
}

// A text that is one wrapper element keeps the wrapper outside its segment,
// so the wrapper's attribute is edited in place.
func TestXMLAttributes_SoleWrapper(t *testing.T) {
	const src = `<doc><p><b title="Hint">General</b> </p></doc>`
	p := xmlWithAttributes(map[string][]string{"b": {"title"}})
	segments := mustParseXML(t, p, src)
	if got, want := xmlSegmentKeys(segments), []string{"/doc/p/b", "/doc/p/b/@title"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("keys = %q, want %q", got, want)
	}
	got := mustReconstructXML(t, p, src, map[string]string{"/doc/p/b": "Allgemein", "/doc/p/b/@title": "Hinweis"})
	if want := `<doc><p><b title="Hinweis">Allgemein</b> </p></doc>`; got != want {
		t.Fatalf("export = %s, want %s", got, want)
	}
}

// Nothing inside an element left out of translation, or inside a
// cross-reference, is a segment; neither is a namespace declaration.
func TestXMLAttributes_LeftOut(t *testing.T) {
	const src = `<doc xmlns:alt="urn:alt">` +
		`<sec translate="no" alt="Hidden"><img alt="Hidden too"/></sec>` +
		`<skipme alt="Skipped"><img alt="Skipped too"/></skipme>` +
		`<p>See <meta-ref alt="Ref" linkid="x_1"><img alt="In ref"/>Eco</meta-ref> and <i translate="no" alt="No"><img alt="No too"/>x</i>.</p>` +
		`<img alt="Kept"/>` +
		`</doc>`
	o := DefaultXMLOptions()
	o.SkipElements = []string{"skipme"}
	o.Attributes = map[string][]string{"*": {"alt"}}
	segments := mustParseXML(t, XML{Options: &o}, src)

	var attrKeys []string
	for _, s := range segments {
		if strings.Contains(s.Key, "/@") {
			attrKeys = append(attrKeys, s.Key)
		}
	}
	if want := []string{"/doc/img/@alt"}; !reflect.DeepEqual(attrKeys, want) {
		t.Fatalf("attribute keys = %q, want %q", attrKeys, want)
	}
}

// A file read with the default options has no attribute segments.
func TestXMLAttributes_DefaultTranslatesNone(t *testing.T) {
	if n := len(DefaultXMLOptions().Attributes); n != 0 {
		t.Fatalf("default options translate %d elements' attributes, want none", n)
	}
	const src = `<doc><p>Text <a title="Tip" alt="x">link</a></p><img alt="A cat"/></doc>`
	segments := mustParseXML(t, XML{}, src)
	if got, want := xmlSegmentKeys(segments), []string{"/doc/p"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("keys = %q, want %q", got, want)
	}
}

func TestXMLAttributes_Context(t *testing.T) {
	const src = `<doc><node><title>Pump settings</title><img alt="Dial"/></node><img alt="Logo"/></doc>`
	p := xmlWithAttributes(map[string][]string{"img": {"alt"}})
	segments := mustParseXML(t, p, src)
	got := map[string]string{}
	for _, s := range segments {
		got[s.Key] = s.Context
	}
	if got["/doc/node/img/@alt"] != "Pump settings" {
		t.Errorf("context under a title = %q, want the title", got["/doc/node/img/@alt"])
	}
	if got["/doc/img/@alt"] != "img:alt" {
		t.Errorf("context with no title = %q, want img:alt", got["/doc/img/@alt"])
	}
}

// Every translated export of a document with attribute segments is still
// well-formed and reads back with the same keys.
func TestXMLAttributes_TranslateAllRoundTrip(t *testing.T) {
	p := xmlWithAttributes(map[string][]string{"*": {"alt", "title", "term", "Title"}})
	for name, src := range map[string]string{"toc": xmlAttrTOC, "inline": xmlAttrInline} {
		segments := mustParseXML(t, p, src)
		// A prefix with no punctuation, so a translation is still one sentence.
		translations := map[string]string{}
		for _, s := range segments {
			text := s.Text
			if s.RichText != "" {
				text = s.RichText
			}
			translations[s.Key] = "T " + text
		}
		out := mustReconstructXML(t, p, src, translations)
		again := mustParseXML(t, p, out)
		if got, want := xmlSegmentKeys(again), xmlSegmentKeys(segments); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: keys after export = %q, want %q", name, got, want)
		}
		for i, s := range again {
			if !strings.HasPrefix(s.Text, "T ") {
				t.Errorf("%s: segment %d = %q, want a translation", name, i, s.Text)
			}
		}
	}
}
