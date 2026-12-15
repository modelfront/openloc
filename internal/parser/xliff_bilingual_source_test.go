package parser

import (
	"os"
	"strings"
	"testing"

	pt "openloc/internal/parser/pptxtest"
)

// The XLIFF re-import refuses a file whose sources are not the task's
// (internal/file checkReimportMatchesFile). That is safe only while a
// bilingual export, read back by the XLIFF parser, gives every segment the
// source text it was stored with, up to whitespace. A line break comes back
// as nothing (an empty <x ctype="lb"/>), so the check ignores whitespace
// entirely. This pins it per format.
func TestBilingualXLIFF_SourceTextSurvivesRoundTrip(t *testing.T) {
	read := func(p string) []byte {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	cases := []struct {
		name, format string
		content      []byte
	}{
		{"txt", "txt", []byte("Hello world. Second sentence here!\nLine with  double  spaces & <angle> \"quotes\".\n")},
		{"markdown", "markdown", []byte("# Title *bold*\n\nSome `code` and [link](http://example.com) text. Another sentence.\n\n- item **one**\n")},
		{"json_i18n", "json_i18n", []byte(`{"a":"Hello {name}, you have <b>{count}</b> messages.","b":"Click <a href=\"/x\">here</a>. Then %s and %1$d."}`)},
		{"po", "po", []byte("msgid \"\"\nmsgstr \"\"\n\"Content-Type: text/plain; charset=UTF-8\\n\"\n\nmsgid \"Hello %s, <b>bold</b>\"\nmsgstr \"\"\n\nmsgid \"Line\\nbreak\"\nmsgstr \"\"\n")},
		{"apple_strings", "apple_strings", []byte("\"k1\" = \"Hello %@, you have %d items\";\n\"k2\" = \"Quote \\\"x\\\"\";\n")},
		{"android_xml", "android_xml", []byte(`<resources><string name="a">Hello %1$s &amp; <b>world</b></string><string name="b">It\'s here</string></resources>`)},
		{"xml", "xml", []byte(`<root><p>Hello <b>bold</b> world. Second.</p><p>Plain &amp; simple</p></root>`)},
		{"html line break", "html", []byte(`<p>Quarterly<br>Results</p><p>One<br/>two<br>three.</p>`)},
		{"json line break", "json_i18n", []byte(`{"a":"Quarterly<br>Results","b":"Line one<br/>Line two"}`)},
		{"pptx line break", "pptx", pt.Build(pt.Deck{Slides: []pt.Slide{{Shapes: pt.TextBox(2,
			pt.P(pt.R("", "Quarterly"), pt.Br(), pt.R("", "Results")),
			pt.P(pt.R("", "Plain title")),
		)}}})},
		{"html help page", "html", read("testdata/html/help-page.html")},
		{"html options", "html", read("testdata/html/options.html")},
		{"xliff", "xliff", read("testdata/meta.xlf")},
		{"sdlxliff", "xliff", read("testdata/meta.sdlxliff")},
		{"memoQ", "xliff", read("testdata/meta.mqxliff")},
		{"Phrase", "xliff", read("testdata/meta.mxliff")},
		{"sdlxliff tags only", "xliff", read("testdata/tag_only.sdlxliff")},
		{"xcode", "xliff", read("testdata/xcode_export.xliff")},
		{"st4", "xliff", read("testdata/st4_reference.xlf")},
	}
	xliff, err := GetParser("xliff")
	if err != nil {
		t.Fatal(err)
	}
	dropSpace := func(s string) string { return strings.Join(strings.Fields(s), "") }
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p, err := GetParser(c.format)
			if err != nil {
				t.Fatal(err)
			}
			stored, err := p.Parse(c.content)
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			if len(stored) == 0 {
				t.Fatal("sample has no segments")
			}
			export := make([]BilingualSegment, 0, len(stored))
			for _, s := range stored {
				export = append(export, BilingualSegment{Key: s.Key, SourceText: s.Text, SourceRichText: s.RichText})
			}
			out, err := SerializeBilingualXLIFF("sample", "en", "fr", export)
			if err != nil {
				t.Fatalf("serialize: %v", err)
			}
			back, err := xliff.Parse(out)
			if err != nil {
				t.Fatalf("read back: %v", err)
			}
			byKey := make(map[string]string, len(back))
			for _, s := range back {
				byKey[s.Key] = s.Text
			}
			for _, s := range stored {
				got, ok := byKey[s.Key]
				if !ok {
					t.Errorf("unit %q missing from the export", s.Key)
					continue
				}
				if dropSpace(got) != dropSpace(s.Text) {
					t.Errorf("unit %q: source %q came back as %q", s.Key, s.Text, got)
				}
			}
		})
	}
}
