package parser

import (
	"bytes"
	"reflect"
	"strings"
	"testing"
)

// limitXML reads a limit of the given kind and name on top of the defaults.
func limitXML(kind, name string) XML {
	return XML{Options: (*XMLOptions)(nil).WithLimit(XMLLimit{Kind: kind, Name: name})}
}

type limitSeg struct {
	Text  string
	Limit int
}

func limitSegs(t *testing.T, p XML, src string) []limitSeg {
	t.Helper()
	segments, err := p.Parse([]byte(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	out := make([]limitSeg, len(segments))
	for i, s := range segments {
		out[i] = limitSeg{Text: s.Text, Limit: s.MaxLength}
	}
	return out
}

func TestXMLLimitAttribute(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want []limitSeg
	}{
		{
			name: "on the element that holds the text",
			src:  `<strings><string maxlen="30">Save</string><string>Cancel</string></strings>`,
			want: []limitSeg{{"Save", 30}, {"Cancel", 0}},
		},
		{
			name: "on the nearest parent that has it",
			src: `<strings maxlen="100"><group maxlen="40"><string>Save</string></group>` +
				`<group><string>Cancel</string></group></strings>`,
			want: []limitSeg{{"Save", 40}, {"Cancel", 100}},
		},
		{
			name: "the element's own value wins over a parent's",
			src:  `<strings maxlen="100"><string maxlen="12">Save</string></strings>`,
			want: []limitSeg{{"Save", 12}},
		},
		{
			name: "a value that is not a whole number above 0 is no limit",
			src: `<strings><string maxlen="0">Zero</string><string maxlen="-5">Negative</string>` +
				`<string maxlen="12.5">Fraction</string><string maxlen="many">Words</string>` +
				`<string maxlen=" 20 ">Spaces</string></strings>`,
			want: []limitSeg{{"Zero", 0}, {"Negative", 0}, {"Fraction", 0}, {"Words", 0}, {"Spaces", 20}},
		},
		{
			name: "a bad value on the element hides a parent's",
			src:  `<strings maxlen="100"><string maxlen="none">Save</string></strings>`,
			want: []limitSeg{{"Save", 0}},
		},
		{
			name: "an empty value on the element hides a parent's",
			src: `<strings maxlen="100"><string maxlen="">Save</string><string maxlen="  ">Cancel</string>` +
				`<group maxlen=""><string>Open</string></group></strings>`,
			want: []limitSeg{{"Save", 0}, {"Cancel", 0}, {"Open", 0}},
		},
		{
			name: "on the element around a sole wrapper",
			src:  `<strings><string maxlen="9"><b>Save</b></string></strings>`,
			want: []limitSeg{{"Save", 9}},
		},
		{
			name: "a namespace prefix in the name is ignored",
			src:  `<strings xmlns:l="urn:x"><string l:maxlen="7">Save</string></strings>`,
			want: []limitSeg{{"Save", 7}},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := limitSegs(t, limitXML(XMLLimitAttribute, "maxlen"), c.src); !reflect.DeepEqual(got, c.want) {
				t.Errorf("segments = %v, want %v", got, c.want)
			}
		})
	}
	t.Run("a prefixed name in the options matches by its local part", func(t *testing.T) {
		got := limitSegs(t, limitXML(XMLLimitAttribute, "l:maxlen"), `<strings><string maxlen="7">Save</string></strings>`)
		if want := []limitSeg{{"Save", 7}}; !reflect.DeepEqual(got, want) {
			t.Errorf("segments = %v, want %v", got, want)
		}
	})
}

func TestXMLLimitTag(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want []limitSeg
	}{
		{
			name: "next to the text, and never a segment",
			src: `<strings><string><value>Save</value><maxlen>30</maxlen></string>` +
				`<string><maxlen>8</maxlen><value>Cancel</value></string>` +
				`<string><value>Free</value></string></strings>`,
			want: []limitSeg{{"Save", 30}, {"Cancel", 8}, {"Free", 0}},
		},
		{
			name: "every text under the parent gets it",
			src:  `<string><value>Save</value><hint>Stores the file</hint><maxlen>30</maxlen></string>`,
			want: []limitSeg{{"Save", 30}, {"Stores the file", 30}},
		},
		{
			name: "the one after the text, else the one before",
			src:  `<row><maxlen>5</maxlen><a>One</a><maxlen>10</maxlen><a>Two</a></row>`,
			want: []limitSeg{{"One", 10}, {"Two", 10}},
		},
		{
			name: "not read from another parent",
			src:  `<strings><maxlen>30</maxlen><string><value>Save</value></string></strings>`,
			want: []limitSeg{{"Save", 0}},
		},
		{
			name: "a value that is not a whole number above 0 is no limit",
			src: `<strings><string><value>Zero</value><maxlen>0</maxlen></string>` +
				`<string><value>Words</value><maxlen>none</maxlen></string>` +
				`<string><value>Empty</value><maxlen/></string>` +
				`<string><value>Spaces</value><maxlen> 20 </maxlen></string></strings>`,
			want: []limitSeg{{"Zero", 0}, {"Words", 0}, {"Empty", 0}, {"Spaces", 20}},
		},
		{
			name: "an empty or bad tag next to the text hides another one",
			src: `<rows><row><maxlen>5</maxlen><a>One</a><maxlen/></row>` +
				`<row><maxlen>5</maxlen><a>Two</a><maxlen>none</maxlen></row></rows>`,
			want: []limitSeg{{"One", 0}, {"Two", 0}},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := limitSegs(t, limitXML(XMLLimitTag, "maxlen"), c.src); !reflect.DeepEqual(got, c.want) {
				t.Errorf("segments = %v, want %v", got, c.want)
			}
		})
	}
}

// Without a limit the parser reads the tag as text, as any other element.
func TestXMLLimitTagIsTextWithoutTheOption(t *testing.T) {
	got := limitSegs(t, XML{}, `<string><value>Save</value><maxlen>30</maxlen></string>`)
	if want := []limitSeg{{"Save", 0}, {"30", 0}}; !reflect.DeepEqual(got, want) {
		t.Errorf("segments = %v, want %v", got, want)
	}
}

func TestXMLLimitKeepsOneSegment(t *testing.T) {
	const twoSentences = `<strings><string maxlen="80">Save the file. Then close it.</string>` +
		`<string>Open the file. Then read it.</string></strings>`
	split := []limitSeg{{"Save the file.", 0}, {"Then close it.", 0}, {"Open the file.", 0}, {"Then read it.", 0}}

	if got := limitSegs(t, XML{}, twoSentences); !reflect.DeepEqual(got, split) {
		t.Fatalf("without a limit: segments = %v, want %v", got, split)
	}

	segments, err := limitXML(XMLLimitAttribute, "maxlen").Parse([]byte(twoSentences))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	want := []Segment{
		{Key: "/strings/string[1]", Text: "Save the file. Then close it.", Position: 0, MaxLength: 80},
		{Key: "/strings/string[2]#1", Text: "Open the file.", Position: 1},
		{Key: "/strings/string[2]#2", Text: "Then read it.", Position: 2},
	}
	if !reflect.DeepEqual(segments, want) {
		t.Errorf("with a limit: segments = %+v, want %+v", segments, want)
	}

	// A value that gives no limit splits as a text without one.
	bad := strings.Replace(twoSentences, `maxlen="80"`, `maxlen="none"`, 1)
	if got := limitSegs(t, limitXML(XMLLimitAttribute, "maxlen"), bad); !reflect.DeepEqual(got, split) {
		t.Errorf("bad value: segments = %v, want %v", got, split)
	}

	tag := `<string><value>Save the file. Then close it.</value><maxlen>80</maxlen></string>`
	if got := limitSegs(t, limitXML(XMLLimitTag, "maxlen"), tag); !reflect.DeepEqual(got, []limitSeg{{"Save the file. Then close it.", 80}}) {
		t.Errorf("tag: segments = %v", got)
	}
}

func TestXMLLimitExportKeepsTheLimitBytes(t *testing.T) {
	cases := []struct {
		name  string
		p     XML
		src   string
		keeps []string
		want  string
	}{
		{
			name: "attribute",
			p:    limitXML(XMLLimitAttribute, "maxlen"),
			src: "<?xml version=\"1.0\"?>\n<strings>\n  <string id='a' maxlen = \"30\">Save the file. Then close it.</string>\n" +
				"  <string maxlen='x'>Cancel</string>\n</strings>\n",
			want: "<?xml version=\"1.0\"?>\n<strings>\n  <string id='a' maxlen = \"30\">T: Save the file. Then close it.</string>\n" +
				"  <string maxlen='x'>T: Cancel</string>\n</strings>\n",
		},
		{
			name: "tag",
			p:    limitXML(XMLLimitTag, "maxlen"),
			src: "<strings>\n  <string><value>Save</value><maxlen> 30 </maxlen></string>\n" +
				"  <string><maxlen><![CDATA[8]]></maxlen><value>Cancel</value></string>\n</strings>\n",
			want: "<strings>\n  <string><value>T: Save</value><maxlen> 30 </maxlen></string>\n" +
				"  <string><maxlen><![CDATA[8]]></maxlen><value>T: Cancel</value></string>\n</strings>\n",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			untouched, err := c.p.Reconstruct([]byte(c.src), nil)
			if err != nil {
				t.Fatalf("reconstruct without translations: %v", err)
			}
			if !bytes.Equal(untouched, []byte(c.src)) {
				t.Errorf("without translations the export changed the file:\n%s", untouched)
			}
			_, out := xmlParseAndExport(t, c.p, []byte(c.src))
			if string(out) != c.want {
				t.Errorf("export =\n%s\nwant\n%s", out, c.want)
			}
		})
	}
}

func TestFileXMLLimit(t *testing.T) {
	for raw, want := range map[string]*XMLLimit{
		"":     nil,
		"null": nil,
		`{}`:   {},
		`{"kind":"attribute","name":" its:maxlen "}`: {Kind: XMLLimitAttribute, Name: "maxlen"},
	} {
		got, err := FileXMLLimit([]byte(raw))
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("FileXMLLimit(%q) = %v, %v; want %v", raw, got, err, want)
		}
	}
	if _, err := FileXMLLimit([]byte(`[`)); err == nil {
		t.Error("broken JSON must be an error")
	}
}

// A stored file is read with the uploader's answer; without one, with the
// limit of its filter profile snapshot. An answer of "no limit" wins over the
// profile's.
func TestFileOptionsXMLLimit(t *testing.T) {
	profile := []byte(`{"options":{"xml":{"inline_elements":[],"no_translate":[],"ref_elements":[],"ref_attributes":[],"skip_elements":["code"],"limit":{"kind":"tag","name":"cap"}}}}`)
	for name, c := range map[string]struct {
		file StoredFile
		want XMLLimit
	}{
		"the profile's limit":         {StoredFile{FilterProfile: profile}, XMLLimit{Kind: XMLLimitTag, Name: "cap"}},
		"the answer over the profile": {StoredFile{FilterProfile: profile, XMLLimit: []byte(`{"kind":"attribute","name":" ui:maxlen "}`)}, XMLLimit{Kind: XMLLimitAttribute, Name: "maxlen"}},
		"no limit over the profile":   {StoredFile{FilterProfile: profile, XMLLimit: []byte(`{"kind":"","name":""}`)}, XMLLimit{}},
		"a null answer is no answer":  {StoredFile{FilterProfile: profile, XMLLimit: []byte(`null`)}, XMLLimit{Kind: XMLLimitTag, Name: "cap"}},
	} {
		t.Run(name, func(t *testing.T) {
			o, err := FileOptions(c.file)
			if err != nil {
				t.Fatal(err)
			}
			if o.XML == nil || o.XML.Limit != c.want {
				t.Fatalf("xml options = %+v, want the limit %+v", o.XML, c.want)
			}
			// The answer changes the limit only: the profile's other options stay.
			if len(o.XML.SkipElements) != 1 || o.XML.SkipElements[0] != "code" {
				t.Errorf("skip elements = %v, want the profile's", o.XML.SkipElements)
			}
		})
	}

	// An answer on a file without a profile snapshot starts from the defaults.
	o, err := FileOptions(StoredFile{XMLLimit: []byte(`{"kind":"attribute","name":"maxlen"}`)})
	if err != nil {
		t.Fatal(err)
	}
	want := DefaultXMLOptions()
	want.Limit = XMLLimit{Kind: XMLLimitAttribute, Name: "maxlen"}
	if o.XML == nil || !reflect.DeepEqual(*o.XML, want) {
		t.Errorf("xml options = %+v, want the defaults with the limit", o.XML)
	}

	if _, err := FileOptions(StoredFile{XMLLimit: []byte(`{"kind":`)}); err == nil {
		t.Error("a stored answer that is not JSON must be an error")
	}
}
