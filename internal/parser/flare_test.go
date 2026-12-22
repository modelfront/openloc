package parser

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

const flareTopicPath = "testdata/flare/topic.htm"

// flareFixtures are one file of every Flare type, each with its German
// export next to it (name.de.ext).
var flareFixtures = []string{
	"topic.htm", "warning.flsnp", "page.flmsp", "contents.fltoc", "guide.flbrs", "general.flvar", "terms.flglo", "answers.flmco",
	"print.flpgl", "skin.fllng", "print.fltar",
}

func readFlareFixture(t testing.TB, name string) []byte {
	t.Helper()
	return readFixture(t, "testdata/flare/"+name)
}

func flareKeysAndTexts(segs []Segment) (keys, texts []string) {
	for _, s := range segs {
		keys = append(keys, s.Key)
		texts = append(texts, s.Text)
	}
	return keys, texts
}

func flareGerman(t *testing.T, p Flare, src []byte, translations map[string]string) string {
	t.Helper()
	out, err := p.ReconstructForLang(context.Background(), src, translations, ExportLangs{Source: "en-US", Target: "de-DE"})
	if err != nil {
		t.Fatalf("ReconstructForLang: %v", err)
	}
	return string(out)
}

func TestFlare_Format(t *testing.T) {
	for _, name := range []string{"Warning.FLSNP", "page.flmsp", "Contents.fltoc", "guide.flbrs", "General.flvar", "terms.flglo", "answers.flmco", "Print.flpgl", "Language-Skin.fllng", "PDF.fltar"} {
		if got := FormatFromFilename(name); got != "flare" {
			t.Errorf("FormatFromFilename(%s) = %q, want flare", name, got)
		}
	}
	topic := readFlareFixture(t, "topic.htm")
	for _, name := range []string{"Install.htm", "Install.HTML"} {
		if got := DetectFormat(name, topic); got != "flare" {
			t.Errorf("DetectFormat(%s, a topic) = %q, want flare", name, got)
		}
	}
	// Flare writes a byte order mark.
	if got := DetectFormat("Install.htm", append([]byte("\xEF\xBB\xBF"), topic...)); got != "flare" {
		t.Errorf("DetectFormat(a topic with a byte order mark) = %q, want flare", got)
	}
	for name, page := range map[string]string{
		"a web page":                 `<!DOCTYPE html><html lang="en"><body><p>Hello</p></body></html>`,
		"an XHTML page":              `<?xml version="1.0"?><html xmlns="http://www.w3.org/1999/xhtml"><body><p>Hello</p></body></html>`,
		"the namespace in the text":  `<html><body><p>http://www.madcapsoftware.com/Schemas/MadCap.xsd</p></body></html>`,
		"the namespace below a root": `<div><html xmlns:MadCap="http://www.madcapsoftware.com/Schemas/MadCap.xsd"></html></div>`,
		"an empty file":              ``,
		// Flare's HTML5 output keeps the namespace on its pages.
		"a page of a built output":       `<!DOCTYPE html><html xmlns:MadCap="http://www.madcapsoftware.com/Schemas/MadCap.xsd" lang="en-us" xml:lang="en-us" data-mc-target-type="WebHelp2" data-mc-runtime-file-type="Topic;Default"><head><title>Install</title></head><body><p>Hello</p></body></html>`,
		"a built page of another target": `<html xmlns:MadCap="http://www.madcapsoftware.com/Schemas/MadCap.xsd" data-mc-target-type="WebHelp"><body><p>Hello</p></body></html>`,
	} {
		if got := DetectFormat("page.htm", []byte(page)); got != "html" {
			t.Errorf("DetectFormat(%s) = %q, want html", name, got)
		}
	}

	p, err := GetParserWith("flare", ParseOptions{Segmenter: segmenterOr(nil)})
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := p.(Flare); !ok || v.Segmenter == nil {
		t.Errorf("GetParserWith(flare) = %#v, want Flare with the file's segmenter", p)
	}
	custom := DefaultFlareOptions()
	p, err = GetParserWith("flare", ParseOptions{XML: &custom})
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := p.(Flare); !ok || v.Options != &custom {
		t.Errorf("GetParserWith(flare, options) = %#v, want Flare with the file's options", p)
	}
	if !CanExportOriginal("flare") {
		t.Error("a Flare file cannot be exported")
	}
	if !buildsTree(Flare{}) {
		t.Error("Flare reads a whole-file tree and must count against the parse budget")
	}
}

// A topic gives its title, its blocks split into sentences, the alt and
// title text of its images and its index keywords. Variables, conditional
// text and cross-references are tags; a paragraph that is one
// cross-reference, snippets, <pre> and translate="no" give nothing.
func TestFlare_TopicSegments(t *testing.T) {
	segs, err := Flare{}.Parse(readFlareFixture(t, "topic.htm"))
	if err != nil {
		t.Fatal(err)
	}
	keys, texts := flareKeysAndTexts(segs)
	wantKeys := []string{
		"/html/head/title",
		"/html/body/h1",
		"/html/body/h1/keyword/@term",
		"/html/body/p[1]#1",
		"/html/body/p[1]#2",
		"/html/body/p[2]",
		"/html/body/p[3]",
		"/html/body/ol/li[1]",
		"/html/body/ol/li[2]",
		"/html/body/ol/li[2]/img/@alt",
		"/html/body/ol/li[2]/img/@title",
		"/html/body/dropDown/dropDownHead/dropDownHotspot",
		"/html/body/dropDown/dropDownBody/p#1",
		"/html/body/dropDown/dropDownBody/p#2",
		"/html/body/table/tr/td[1]",
		"/html/body/table/tr/td[2]",
	}
	wantTexts := []string{
		"Install the printer",
		"Install the printer",
		"Printer;Setup",
		"Welcome to .",
		"This guide takes five minutes.",
		"Keep the power cable away from water & heat.",
		"For the paper sizes, see .",
		"Open the Printers page.",
		"Press .",
		"Add printer",
		"Add",
		"More options",
		"Choose a tray.",
		"The Pro model has three.",
		"A4",
		"210 × 297 mm",
	}
	if !reflect.DeepEqual(keys, wantKeys) {
		t.Errorf("keys = %q\nwant %q", keys, wantKeys)
	}
	if !reflect.DeepEqual(texts, wantTexts) {
		t.Errorf("texts = %q\nwant %q", texts, wantTexts)
	}
	byKey := map[string]Segment{}
	for _, s := range segs {
		byKey[s.Key] = s
	}
	for key, want := range map[string]string{
		"/html/body/p[1]#1": `Welcome to <x id="1" ctype="x-xml-variable" original_markup="&lt;MadCap:variable name=&quot;General.ProductName&quot; /&gt;"/>.`,
		"/html/body/p[2]":   `Keep the <g id="1" ctype="bold">power cable</g> away from water & heat.`,
		"/html/body/p[3]":   `For the paper sizes, see <x id="1" ctype="x-xml-xref" original_markup="&lt;MadCap:xref href=&quot;Paper.htm&quot;&gt;"/>.`,
	} {
		if got := byKey[key].RichText; got != want {
			t.Errorf("%s rich text = %s\nwant %s", key, got, want)
		}
	}
}

func TestFlare_OtherFileTypesSegments(t *testing.T) {
	for name, want := range map[string][]string{
		"warning.flsnp": {"/html/body/p=Unplug the printer before you open it."},
		// A paragraph that is one variable gives nothing.
		"page.flmsp": {"/html/body/div/p[2]#1=Questions?", "/html/body/div/p[2]#2=Write to the help desk."},
		// A title Flare fills in from the topic gives nothing.
		"contents.fltoc": {"/CatapultToc/TocEntry/@Title=Getting started", "/CatapultToc/TocEntry/TocEntry[2]/@Title=Paper & ink"},
		"guide.flbrs":    {"/CatapultToc/TocEntry/@Title=Printer guide"},
		// A date variable's text is a date format.
		"general.flvar": {"/CatapultVariableSet/Variable[1]=Acme Printer", "/CatapultVariableSet/Variable[2]=Prints & scans", "/CatapultVariableSet/Variable[3]=Pro"},
		"terms.flglo":   {"/CatapultGlossary/GlossaryEntry/Terms/Term=Duplex", "/CatapultGlossary/GlossaryEntry/Definition=Printing on both sides of the paper."},
		"answers.flmco": {
			"/MicroContentSet/MicroContent/MicroContentPhrase=Paper jam",
			"/MicroContentSet/MicroContent/MicroContentResponse/html/body/p=Open the back door and pull the paper out slowly.",
		},
		// A frame's paragraph of one variable gives nothing.
		"print.flpgl": {
			"/PageStyles/Page/Frame[1]/Content/html/body/p=Acme Printer® User Guide",
			"/PageStyles/Page/Frame[3]/Content/html/body/p[1]=Page  of",
		},
		// A value of format codes alone gives nothing.
		"skin.fllng": {
			"/Stylesheet/Styles/Style[1]/Properties/Property=Home",
			"/Stylesheet/Styles/Style[2]/Properties/Property=No results found.",
			`/Stylesheet/Styles/Style[3]/Properties/Property[2]="" on page`,
		},
		// Only the PDF's metadata: not the target's comment, not the author.
		"print.fltar": {
			"/CatapultTarget/DocumentProperties/@Title=Printer Guide",
			"/CatapultTarget/DocumentProperties/@Subject=Setting up the printer",
		},
	} {
		segs, err := Flare{}.Parse(readFlareFixture(t, name))
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		var got []string
		for _, s := range segs {
			got = append(got, s.Key+"="+s.Text)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s segments = %q\nwant %q", name, got, want)
		}
	}
}

// Flare opens a file only when nothing but its text changed: an export
// without translations is the uploaded file, byte for byte.
func TestFlare_ExportWithoutTranslationsIsByteIdentical(t *testing.T) {
	for _, name := range flareFixtures {
		src := readFlareFixture(t, name)
		out, err := Flare{}.Reconstruct(src, map[string]string{})
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if string(out) != string(src) {
			t.Errorf("%s changed: %s", name, firstDiff(string(src), string(out)))
		}
	}
}

// The German export of every fixture is its golden: no options, the default
// options and the default options read back from JSON all give it.
func TestFlare_TranslatedExportMatchesGoldens(t *testing.T) {
	def := DefaultFlareOptions()
	raw, err := json.Marshal(def)
	if err != nil {
		t.Fatal(err)
	}
	var decoded XMLOptions
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	for _, name := range flareFixtures {
		src := readFlareFixture(t, name)
		dot := strings.LastIndexByte(name, '.')
		want := string(readFlareFixture(t, name[:dot]+".de"+name[dot:]))
		for label, opts := range map[string]*XMLOptions{"nil": nil, "default": &def, "default via JSON": &decoded} {
			p := Flare{Options: opts}
			segs, err := p.Parse(src)
			if err != nil {
				t.Fatalf("%s/%s: %v", name, label, err)
			}
			if got := flareGerman(t, p, src, htmlFeed(segs, guillemets)); got != want {
				t.Errorf("%s/%s export differs from the golden: %s", name, label, firstDiff(want, got))
			}
		}
	}
}

// A topic's own language outranks the project's in Flare, so the export
// names the target language where the file names one, and only there.
func TestFlare_ExportSetsTheLanguage(t *testing.T) {
	topic := readFlareFixture(t, "topic.htm")
	if got := flareGerman(t, Flare{}, topic, nil); !strings.Contains(got, ` xml:lang="de-de" MadCap:conditions="Default.Online">`) {
		t.Errorf("the topic's language was not set:\n%s", got[:200])
	}
	// A template page names no language, and gets none.
	page := readFlareFixture(t, "page.flmsp")
	if got := flareGerman(t, Flare{}, page, nil); got != string(page) {
		t.Errorf("a file without a language changed: %s", firstDiff(string(page), got))
	}
	// An <html> below the root is not the file's language.
	answers := `<MicroContentSet><MicroContent><MicroContentResponse><html xml:lang="en-us"><body><p>Hello</p></body></html></MicroContentResponse></MicroContent></MicroContentSet>`
	if got := flareGerman(t, Flare{}, []byte(answers), nil); got != answers {
		t.Errorf("a nested html changed its language: %s", got)
	}
	// Without the job's languages the file keeps its own.
	out, err := Flare{}.Reconstruct(topic, map[string]string{"/html/head/title": "Drucker einrichten"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), `xml:lang="en-us"`) || !strings.Contains(string(out), "<title>Drucker einrichten</title>") {
		t.Errorf("Reconstruct without languages:\n%s", out[:300])
	}
}

// The project file, a language skin and a target name their language too; a
// target that names none inherits the project's and gets none.
func TestFlare_ExportSetsTheLanguageOfProjectSkinAndTarget(t *testing.T) {
	project := `<?xml version="1.0" encoding="utf-8"?>
<CatapultProject Version="1" xml:lang="en-us" MasterToc="/Project/TOCs/Main.fltoc">
</CatapultProject>`
	if got := flareGerman(t, Flare{}, []byte(project), nil); got != strings.Replace(project, "en-us", "de-de", 1) {
		t.Errorf("project file:\n%s", got)
	}
	for _, name := range []string{"skin.fllng", "print.fltar"} {
		if got := flareGerman(t, Flare{}, readFlareFixture(t, name), nil); !strings.Contains(got, `="de-de"`) || strings.Contains(got, "en-us") {
			t.Errorf("%s kept its language:\n%s", name, got)
		}
	}
	inherits := `<CatapultTarget Version="2" Type="HTML5"><DocumentProperties Title="Help" /></CatapultTarget>`
	if got := flareGerman(t, Flare{}, []byte(inherits), nil); got != inherits {
		t.Errorf("a target without a language changed: %s", got)
	}

	lang, ok := FlareProjectLanguage([]byte("\xEF\xBB\xBF" + project))
	if !ok || lang != "en-us" {
		t.Errorf("FlareProjectLanguage = %q, %v; want en-us, true", lang, ok)
	}
	if lang, ok := FlareProjectLanguage([]byte(`<CatapultProject Version="1" />`)); !ok || lang != "" {
		t.Errorf("a project without a language = %q, %v; want \"\", true", lang, ok)
	}
	if _, ok := FlareProjectLanguage(readFlareFixture(t, "print.fltar")); ok {
		t.Error("a target was read as a project file")
	}
}

// A target's PDF metadata is read whatever the file configuration lists.
func TestFlare_TargetMetadataIgnoresTheConfiguration(t *testing.T) {
	none := DefaultFlareOptions()
	none.Attributes = nil
	segs, err := Flare{Options: &none}.Parse(readFlareFixture(t, "print.fltar"))
	if err != nil {
		t.Fatal(err)
	}
	if keys, _ := flareKeysAndTexts(segs); !reflect.DeepEqual(keys, []string{"/CatapultTarget/DocumentProperties/@Title", "/CatapultTarget/DocumentProperties/@Subject"}) {
		t.Errorf("keys = %q", keys)
	}
}

// A format code such as {pageref} is a tag in a language skin only: in a
// topic, braces are the writer's text.
func TestFlare_FormatCodesAreTagsInLanguageSkinsOnly(t *testing.T) {
	topic := `<html xmlns:MadCap="http://www.madcapsoftware.com/Schemas/MadCap.xsd"><body><p>Type {name} and press Enter.</p></body></html>`
	segs, err := Flare{}.Parse([]byte(topic))
	if err != nil {
		t.Fatal(err)
	}
	if len(segs) != 1 || segs[0].Text != "Type {name} and press Enter." || segs[0].RichText != "" {
		t.Errorf("topic segments = %+v", segs)
	}
	skin := `<Stylesheet xml:lang="en-us"><Styles><Style Name="X"><Properties><Property Name="CrossReferenceFormat">see {paratext} on page {pageref} below</Property></Properties></Style></Styles></Stylesheet>`
	segs, err = Flare{}.Parse([]byte(skin))
	if err != nil {
		t.Fatal(err)
	}
	if len(segs) != 1 || segs[0].Text != "see  on page  below" || strings.Count(segs[0].RichText, `ctype="x-pattern"`) != 2 {
		t.Errorf("skin segments = %+v", segs)
	}
}

// A variable stores its text a second time in EvaluatedDefinition. The copy
// follows the translation when it was the definition's text, and stays as
// Flare wrote it when the definition holds another variable.
func TestFlare_VariableCachedValueFollowsTheTranslation(t *testing.T) {
	src := readFlareFixture(t, "general.flvar")
	got := flareGerman(t, Flare{}, src, map[string]string{
		"/CatapultVariableSet/Variable[1]": "Acme Drucker",
		"/CatapultVariableSet/Variable[2]": `Druckt & scannt "alles" <schnell>`,
		"/CatapultVariableSet/Variable[3]": "Profi",
	})
	for _, want := range []string{
		`EvaluatedDefinition="Acme Drucker">Acme Drucker</Variable>`,
		`EvaluatedDefinition="Druckt &amp; scannt &quot;alles&quot; &lt;schnell&gt;">Druckt &amp; scannt "alles" &lt;schnell&gt;</Variable>`,
		`EvaluatedDefinition="Acme Printer Pro"><MadCap:variable name="General.ProductName" /> Profi</Variable>`,
		`EvaluatedDefinition="yyyy">yyyy</Variable>`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("export lacks %s\n%s", want, got)
		}
	}
	// An untranslated variable keeps both.
	if got := flareGerman(t, Flare{}, src, map[string]string{"/CatapultVariableSet/Variable[2]": "Druckt"}); !strings.Contains(got, `EvaluatedDefinition="Acme Printer">Acme Printer</Variable>`) {
		t.Errorf("an untranslated variable changed:\n%s", got)
	}
}

// A translation keeps its tags where the translator put them, and its
// special characters are escaped in text and in attribute values.
func TestFlare_TranslationMovesTagsAndEscapes(t *testing.T) {
	src := readFlareFixture(t, "topic.htm")
	got := flareGerman(t, Flare{}, src, map[string]string{
		"/html/body/p[1]#1":            `<x id="1"/> heißt Sie willkommen.`,
		"/html/body/p[2]":              `Wasser & Hitze: <g id="1">Netzkabel</g> fernhalten.`,
		"/html/body/ol/li[2]/img/@alt": `Drucker "hinzufügen" <neu>`,
		"/html/body/h1/keyword/@term":  "Drucker;Einrichtung",
	})
	for _, want := range []string{
		`<p><MadCap:variable name="General.ProductName" /> heißt Sie willkommen. This guide takes five minutes.</p>`,
		`<p class="note" MadCap:conditions="Default.Print">Wasser &amp; Hitze: <b>Netzkabel</b> fernhalten.</p>`,
		`<img src="../Resources/Images/add.png" alt="Drucker &quot;hinzufügen&quot; &lt;neu&gt;" title="Add" />`,
		`<h1>Install the printer<MadCap:keyword term="Drucker;Einrichtung" /></h1>`,
		// Flare writes a cross-reference's text again from the topic it points to.
		`<MadCap:xref href="Paper.htm">"Paper sizes" on page 4</MadCap:xref>`,
		`<p><MadCap:xref href="Safety.htm">See "Safety"</MadCap:xref></p>`,
		`<pre>lpadmin -p office -E</pre>`,
		`<p translate="no">ACME-PRN-2000</p>`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("export lacks %s\n%s", want, got)
		}
	}
}

// A file configuration's options replace the defaults.
func TestFlare_OptionsChangeWhatIsRead(t *testing.T) {
	src := readFlareFixture(t, "topic.htm")
	o := DefaultFlareOptions()
	o.SkipElements = []string{"table", "head"}
	o.Attributes = map[string][]string{"img": {"alt"}}
	segs, err := Flare{Options: &o}.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	keys, _ := flareKeysAndTexts(segs)
	joined := strings.Join(keys, "\n")
	for _, gone := range []string{"/html/head/title", "/html/body/table/tr/td[1]", "/@title", "/@term"} {
		if strings.Contains(joined, gone) {
			t.Errorf("%s is still read with options that leave it out:\n%s", gone, joined)
		}
	}
	// <pre> is no longer skipped, and alt still is translated.
	for _, kept := range []string{"/html/body/pre", "/html/body/ol/li[2]/img/@alt"} {
		if !strings.Contains(joined, kept) {
			t.Errorf("%s is not read:\n%s", kept, joined)
		}
	}
}

// What only Flare does holds under any options: a value of system tokens
// and a block that is one cross-reference give no segment.
func TestFlare_TokensAndLoneCrossReferencesGiveNoSegment(t *testing.T) {
	o := DefaultFlareOptions()
	o.Attributes = map[string][]string{XMLAnyElement: {"Title"}}
	toc := `<CatapultToc><TocEntry Title="[%=System.LinkedTitle%]" /><TocEntry Title=" [%=System.LinkedHeader%] [%=Custom.Part%]" /><TocEntry Title="Part [%=Custom.Part%]" /></CatapultToc>`
	segs, err := Flare{Options: &o}.Parse([]byte(toc))
	if err != nil {
		t.Fatal(err)
	}
	if keys, texts := flareKeysAndTexts(segs); len(segs) != 1 || keys[0] != "/CatapultToc/TocEntry[3]/@Title" || texts[0] != "Part " {
		t.Errorf("segments = %q %q, want only the title with text", keys, texts)
	}
	// The same file read as generic XML keeps the token-only titles.
	plain, err := XML{Options: &o}.Parse([]byte(toc))
	if err != nil {
		t.Fatal(err)
	}
	if len(plain) != 3 {
		t.Errorf("generic XML read %d titles, want 3", len(plain))
	}

	topic := `<html xmlns:MadCap="http://www.madcapsoftware.com/Schemas/MadCap.xsd"><body>` +
		`<p><MadCap:xref href="A.htm">See "A"</MadCap:xref></p>` +
		`<p><b><MadCap:xref href="B.htm">See "B"</MadCap:xref></b></p>` +
		`<p>Read <MadCap:xref href="C.htm">"C"</MadCap:xref> first.</p></body></html>`
	segs, err = Flare{}.Parse([]byte(topic))
	if err != nil {
		t.Fatal(err)
	}
	if keys, texts := flareKeysAndTexts(segs); len(segs) != 1 || keys[0] != "/html/body/p[3]" || texts[0] != "Read  first." {
		t.Errorf("segments = %q %q, want only the sentence around a cross-reference", keys, texts)
	}
}

// A system token inside a text is a protected tag that shows its code, in
// element text and in a translated attribute. The export writes the source's
// token where the translation puts the tag, whatever the tag says.
func TestFlare_TokensInsideTextAreTags(t *testing.T) {
	src := []byte(`<html xmlns:MadCap="http://www.madcapsoftware.com/Schemas/MadCap.xsd"><body>` +
		`<p>Read part [%=Custom.Part%] of [%=System.Title%] first. It is short.</p>` +
		`<p>[%=System.Title%]</p>` +
		`<pre>echo [%=Custom.Part%]</pre>` +
		`<p><![CDATA[Keep [%=Custom.Part%]]]> here.</p>` +
		`<img alt="Step [%=Custom.Part%] &amp; more" src="a.png" /></body></html>`)
	segs, err := Flare{}.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	byKey := map[string]Segment{}
	for _, s := range segs {
		byKey[s.Key] = s
	}
	part := `<x id="1" ctype="x-pattern" original_markup="[%=Custom.Part%]"/>`
	title := `<x id="2" ctype="x-pattern" original_markup="[%=System.Title%]"/>`
	for key, want := range map[string]Segment{
		"/html/body/p[1]#1":   {Text: "Read part  of  first.", RichText: "Read part " + part + " of " + title + " first."},
		"/html/body/p[1]#2":   {Text: "It is short."},
		"/html/body/p[3]":     {Text: "Keep [%=Custom.Part%] here."},
		"/html/body/img/@alt": {Text: "Step  & more", RichText: "Step " + part + " & more"},
	} {
		got, ok := byKey[key]
		if !ok || got.Text != want.Text || got.RichText != want.RichText {
			t.Errorf("%s = %q %q, want %q %q", key, got.Text, got.RichText, want.Text, want.RichText)
		}
	}
	// A text that is only a token, and preformatted text, give no segment.
	if len(segs) != 4 {
		keys, _ := flareKeysAndTexts(segs)
		t.Errorf("got %d segments, want 4: %q", len(segs), keys)
	}

	// A token next to a CDATA section in the same text is still a tag.
	mixed, err := Flare{}.Parse([]byte(`<html xmlns:MadCap="http://www.madcapsoftware.com/Schemas/MadCap.xsd"><body>` +
		`<p>Part [%=Custom.Part%] and <![CDATA[a [%=System.Title%] b]]> here.</p></body></html>`))
	if err != nil {
		t.Fatal(err)
	}
	if len(mixed) != 1 || mixed[0].Text != "Part  and a [%=System.Title%] b here." ||
		mixed[0].RichText != "Part "+part+" and a [%=System.Title%] b here." {
		t.Errorf("token before a CDATA section = %+v, want a tag before it and the CDATA text as it is", mixed)
	}

	got := flareGerman(t, Flare{}, src, map[string]string{
		"/html/body/p[1]#1":   `Lesen Sie zuerst <x id="2"/>, Teil <x id="1"/>.`,
		"/html/body/img/@alt": `Schritt <x id="1" ctype="x-pattern" original_markup="[%=Broken%]"/> & mehr`,
	})
	for _, want := range []string{
		`<p>Lesen Sie zuerst [%=System.Title%], Teil [%=Custom.Part%]. It is short.</p>`,
		`<p>[%=System.Title%]</p>`,
		`<pre>echo [%=Custom.Part%]</pre>`,
		`alt="Schritt [%=Custom.Part%] &amp; mehr"`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("export lacks %s\n%s", want, got)
		}
	}
}

// A topic's segments name the topic's title as their context, except the
// title itself.
func TestFlare_TopicTitleIsTheContext(t *testing.T) {
	segs, err := Flare{}.Parse(readFlareFixture(t, "topic.htm"))
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range segs {
		want := "Install the printer"
		if s.Key == "/html/head/title" {
			want = ""
		}
		if s.Context != want {
			t.Errorf("%s context = %q, want %q", s.Key, s.Context, want)
		}
	}
	// A topic without a head title has no context, and generic XML of the
	// same shape keeps its own rule.
	bare := []byte(`<html xmlns:MadCap="http://www.madcapsoftware.com/Schemas/MadCap.xsd"><body><p>Open it.</p></body></html>`)
	if segs, err := (Flare{}).Parse(bare); err != nil || len(segs) != 1 || segs[0].Context != "" {
		t.Errorf("a topic without a title = %v %v, want one segment without context", segs, err)
	}
	titled := []byte(`<html><head><title>Guide</title></head><body><p>Open it.</p></body></html>`)
	if segs, err := (XML{}).Parse(titled); err != nil || len(segs) != 2 || segs[1].Context != "" {
		t.Errorf("generic XML = %v %v, want the paragraph without the head's title", segs, err)
	}
}

func TestFlare_SentenceBlocksMatchParse(t *testing.T) {
	src := readFixture(t, flareTopicPath)
	blocks, err := Flare{}.SentenceBlocks(src)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, b := range blocks {
		got = append(got, strings.Join(b.Keys, "|"))
	}
	want := []string{"/html/body/p[1]#1|/html/body/p[1]#2", "/html/body/dropDown/dropDownBody/p#1|/html/body/dropDown/dropDownBody/p#2"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("blocks = %q, want %q", got, want)
	}
}

func TestFlare_MalformedFile(t *testing.T) {
	if _, err := (Flare{}).Parse([]byte(`<html xmlns:MadCap="http://www.madcapsoftware.com/Schemas/MadCap.xsd"><body><p>Open</body></html>`)); err == nil {
		t.Error("a file with an unclosed element was read")
	}
}

func FuzzFlareParse(f *testing.F) {
	for _, name := range flareFixtures {
		f.Add(readFlareFixture(f, name))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		p := Flare{}
		segs, err := p.Parse(data)
		if err != nil {
			return
		}
		if _, err := p.ReconstructForLang(context.Background(), data, htmlFeed(segs, guillemets), ExportLangs{Target: "de-DE"}); err != nil {
			t.Fatalf("a parsed file did not export: %v", err)
		}
	})
}
