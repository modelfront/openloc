package parser

import (
	"strings"
	"testing"
)

// A source with entity-escaped HTML and no inline elements gets chips on
// import; the export writes the chips back as the same escaped HTML, never as
// <g>/<x> elements the file did not have.
func TestXLIFF_EscapedHTMLSourceExportsEscapedHTML(t *testing.T) {
	cases := []struct {
		name, unit, key string
	}{
		{
			name: "plain trans-unit",
			unit: `<trans-unit id="1"><source>Hello &lt;b class="x"&gt;world&lt;/b&gt;&lt;br/&gt;Tom &amp; end</source></trans-unit>`,
			key:  "1",
		},
		{
			name: "existing target",
			unit: `<trans-unit id="1"><source>Hello &lt;b class="x"&gt;world&lt;/b&gt;&lt;br/&gt;Tom &amp; end</source>` +
				`<target>old &lt;b class="x"&gt;x&lt;/b&gt;</target></trans-unit>`,
			key: "1",
		},
		{
			name: "seg-source mrk",
			unit: `<trans-unit id="1"><source>x</source><seg-source><mrk mtype="seg" mid="1">Hello &lt;b class="x"&gt;world&lt;/b&gt;&lt;br/&gt;Tom &amp; end</mrk></seg-source>` +
				`<target><mrk mtype="seg" mid="1"/></target></trans-unit>`,
			key: "1",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			orig := []byte(`<?xml version="1.0" encoding="utf-8"?>
<xliff version="1.2"><file source-language="en" target-language="de" datatype="plaintext" original="t.txt"><body>` +
				tc.unit + `</body></file></xliff>`)
			segs, err := XLIFF{}.Parse(orig)
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			if len(segs) != 1 || segs[0].Key != tc.key || !strings.Contains(segs[0].RichText, `<g id="1"`) {
				t.Fatalf("want one segment %q with chips, got %+v", tc.key, segs)
			}
			// The translator's text: the source's chips around German words.
			translated := strings.NewReplacer("Hello", "Hallo", ">world<", ">Welt<", " end", " Ende").Replace(segs[0].RichText)
			out, err := XLIFF{}.Reconstruct(orig, map[string]string{tc.key: translated})
			if err != nil {
				t.Fatalf("reconstruct: %v", err)
			}
			target := string(out[strings.Index(string(out), "<target"):])
			if !strings.Contains(target, "Hallo &lt;b class=") || strings.Contains(target, "<g ") || strings.Contains(target, "<x ") {
				t.Errorf("target is not the source's escaped HTML:\n%s", target)
			}
			// Importing the export again gives the same chips and text back.
			again, err := XLIFF{}.Parse(out)
			if err != nil {
				t.Fatalf("re-parse: %v", err)
			}
			if again[0].TargetRichText != translated || again[0].Target != "Hallo Welt\nTom & Ende" {
				t.Errorf("re-imported target = %q / %q, want %q", again[0].Target, again[0].TargetRichText, translated)
			}
		})
	}
}

// A tag the translator typed that the source lacks is escaped as text, so
// the customer's tool never sees markup it did not send.
func TestXLIFF_EscapedHTMLSourceEscapesForeignTag(t *testing.T) {
	orig := []byte(`<?xml version="1.0" encoding="utf-8"?>
<xliff version="1.2"><file source-language="en" target-language="de" datatype="plaintext" original="t.txt"><body>` +
		`<trans-unit id="1"><source>Hello &lt;b&gt;world&lt;/b&gt;</source></trans-unit></body></file></xliff>`)
	out, err := XLIFF{}.Reconstruct(orig, map[string]string{"1": "Hallo <script>x</script>"})
	if err != nil {
		t.Fatalf("reconstruct: %v", err)
	}
	if want := `<target>Hallo &amp;lt;script&amp;gt;x&amp;lt;/script&amp;gt;</target>`; !strings.Contains(string(out), want) {
		t.Errorf("export lacks %s\n got %s", want, out)
	}
}
