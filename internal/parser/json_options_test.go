package parser

import (
	"slices"
	"strings"
	"testing"
)

// A Flutter .arb file: messages, then the @ metadata that describes them.
const arbSource = `{
  "@@locale": "en",
  "title": "Hello {name}",
  "@title": {
    "description": "The greeting on the home page",
    "placeholders": {"name": {"type": "String", "example": "Ana"}}
  },
  "menu": {"open": "Open", "@open": {"description": "Menu entry"}}
}`

var arbOptions = &JSONOptions{ExcludeKeys: []string{`(^|\.)@`}}

func jsonSegmentKeys(t *testing.T, p Parser, src string) []string {
	t.Helper()
	segs, err := p.Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	keys := []string{}
	for _, s := range segs {
		if !slices.Contains(keys, s.Key) {
			keys = append(keys, s.Key)
		}
	}
	return keys
}

// A key a pattern matches gives no segment; the others still do.
func TestJSONOptions_ExcludeKeysLeavesOutMatchedKeys(t *testing.T) {
	got := jsonSegmentKeys(t, JSONi18n{Options: arbOptions}, arbSource)
	if want := []string{"title", "menu.open"}; !slices.Equal(got, want) {
		t.Errorf("keys = %v, want %v", got, want)
	}
	all := jsonSegmentKeys(t, JSONi18n{}, arbSource)
	if !slices.Contains(all, "@title.placeholders.name.type") || !slices.Contains(all, "@@locale") {
		t.Errorf("without options the metadata should be segments: %v", all)
	}
}

// A left-out string comes back as it was, even when a translation for its
// key exists, so a placeholder type never changes.
func TestJSONOptions_ReconstructKeepsLeftOutKeys(t *testing.T) {
	p := JSONi18n{PlainText: true, Options: arbOptions}
	out, err := p.Reconstruct([]byte(arbSource), map[string]string{
		"title":                         "Bonjour {name}",
		"menu.open":                     "Ouvrir",
		"@title.placeholders.name.type": "Chaîne",
		"@@locale":                      "fr",
	})
	if err != nil {
		t.Fatal(err)
	}
	want := strings.NewReplacer(`"Hello {name}"`, `"Bonjour {name}"`, `"Open"`, `"Ouvrir"`).Replace(arbSource)
	if string(out) != want {
		t.Errorf("export:\n%s\nwant:\n%s", out, want)
	}
}

// GetParserWith applies the key patterns with and without tag patterns, in
// both string modes.
func TestJSONOptions_GetParserWithAppliesExcludeKeys(t *testing.T) {
	for _, o := range []ParseOptions{
		{InlineHTML: true, JSON: arbOptions},
		{InlineHTML: false, JSON: arbOptions},
		{InlineHTML: true, JSON: arbOptions, TagPatterns: []TagPattern{{Pattern: `\{[a-z]+\}`}}},
		{InlineHTML: false, JSON: arbOptions, TagPatterns: []TagPattern{{Pattern: `\{[a-z]+\}`}}},
	} {
		p, err := GetParserWith("json_i18n", o)
		if err != nil {
			t.Fatal(err)
		}
		if got := jsonSegmentKeys(t, p, arbSource); !slices.Equal(got, []string{"title", "menu.open"}) {
			t.Errorf("inline %v, tag patterns %d: keys = %v", o.InlineHTML, len(o.TagPatterns), got)
		}
	}
}

// A stored file is read again with the JSON options of its filter snapshot.
func TestFileOptionsReadsJSONOptions(t *testing.T) {
	snap := []byte(`{"format":"json_i18n","options":{"inline_html":true,"json":{"exclude_keys":["^@"]}}}`)
	o, err := FileOptions(StoredFile{InlineHTML: true, FilterProfile: snap})
	if err != nil {
		t.Fatal(err)
	}
	if o.JSON == nil || !slices.Equal(o.JSON.ExcludeKeys, []string{"^@"}) {
		t.Fatalf("json options = %+v", o.JSON)
	}
}

func TestValidateJSONKeyPattern(t *testing.T) {
	for pattern, ok := range map[string]bool{`^@`: true, `(^|\.)@`: true, `(`: false, `.*`: false, `x?`: false} {
		if err := ValidateJSONKeyPattern(pattern); (err == nil) != ok {
			t.Errorf("%q: err %v, want ok %v", pattern, err, ok)
		}
	}
}
