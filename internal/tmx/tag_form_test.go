package tmx

import (
	"bytes"
	"testing"
)

// The same tags in another stored form are one tag form.
func TestTagFormIgnoresHowATagIsStored(t *testing.T) {
	groups := map[string][]string{
		"a pair without markup": {
			`Draft <g id="1">now</g>`,
			`Draft <bpt i="1"></bpt>now<ept i="1"></ept>`,
			`Draft <bpt i="1"/>now<ept i="1"/>`,
		},
		"a pair that stands for an element": {
			`Draft <g id="1" ctype="bold">now</g>`,
			`Draft <bpt i="1">&lt;b&gt;</bpt>now<ept i="1">&lt;/b&gt;</ept>`,
			`Draft <bpt i="1">&#60;b&#62;</bpt>now<ept i="1">&#60;/b&#62;</ept>`,
		},
		"a placeholder": {
			`Line<x id="2"/>break`,
			`Line<x id="2"></x>break`,
			`Line<ph x="2"></ph>break`,
			`Line<ph x="2"/>break`,
		},
		"escaped text beside a tag": {
			`Tom &amp; <g id="1">Jerry's</g>`,
			`Tom &amp; <bpt i="1"/>Jerry&apos;s<ept i="1"/>`,
		},
		"no tags": {
			``,
			`Draft <strong>now</strong>`,
			`<em>Draft</em> now`,
		},
	}
	for name, forms := range groups {
		want := TagForm(forms[0])
		for _, f := range forms[1:] {
			if got := TagForm(f); got != want {
				t.Errorf("%s: TagForm(%q) = %q, want %q as for %q", name, f, got, want, forms[0])
			}
		}
	}
	if got := TagForm(`Draft <strong>now</strong>`); got != "" {
		t.Errorf("editor formatting alone = %q, want no tag form", got)
	}
}

// Another id, another place, other markup or another kind of tag is another
// tag form, and so is text TMX cannot write.
func TestTagFormKeepsWhatATagIs(t *testing.T) {
	forms := []string{
		``,
		`Draft <g id="1">now</g>`,
		`Draft <g id="2">now</g>`,
		`<g id="1">Draft</g> now`,
		`Draft <g id="1" ctype="bold">now</g>`,
		`Draft <g id="1" ctype="italic">now</g>`,
		`Draft <x id="1"/>now`,
		`Draft <bpt i="1"/>now`,
		`Draft <bx id="1"/>now`,
		`Draft <g id="1">now`,
	}
	seen := map[string]string{}
	for _, f := range forms {
		k := TagForm(f)
		if other, ok := seen[k]; ok {
			t.Errorf("TagForm(%q) = TagForm(%q) = %q, want them apart", f, other, k)
		}
		seen[k] = f
	}
}

// What an export writes for an entry reads back as the entry's own tag form.
func TestTagFormSurvivesExportAndImport(t *testing.T) {
	stored := []string{
		`Click <g id="1">here</g>`,
		`Click <g id="1" ctype="x-html-span" original_markup="&lt;span class=&quot;a&quot;&gt;">here</g> or <x id="2" ctype="lb"/>there`,
		`Click <bpt i="1">&lt;mq:rxt displaytext=&quot;b&quot;&gt;</bpt>here<ept i="1">&lt;/mq:rxt&gt;</ept>`,
		`Click <strong>here</strong>`,
		`Click <g id="1"><strong>here</strong></g>`,
	}
	for _, rich := range stored {
		var buf bytes.Buffer
		entry := Entry{SourceLang: "en", TargetLang: "de", SourceText: segText(rich), TargetText: "Klick", SourceRichText: rich}
		if err := Export(&buf, "en", []Entry{entry}); err != nil {
			t.Fatal(err)
		}
		back, err := ParseEntries(&buf)
		if err != nil || len(back) != 1 {
			t.Fatalf("export of %q reads back as %d entries (%v)", rich, len(back), err)
		}
		if got, want := TagForm(back[0].SourceRichText), TagForm(rich); got != want {
			t.Errorf("stored %q\n exported and read back as %q\n tag form %q, want %q", rich, back[0].SourceRichText, got, want)
		}
	}
}
