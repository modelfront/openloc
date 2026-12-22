package inlinetag

import (
	"reflect"
	"testing"
)

func TestSplit_TextAndLabels(t *testing.T) {
	src := `Click <g id="1" ctype="bold">Save</g> now<x id="2" ctype="lb"/>`
	chips, tbl := Encode(src)
	got := Split(chips, tbl)
	want := []Piece{
		{Text: "Click "}, {Text: "<1>", Label: true}, {Text: "Save"},
		{Text: "</1>", Label: true}, {Text: " now"}, {Text: "{2}", Label: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Split(%q):\n got %#v\nwant %#v", chips, got, want)
	}
}

func TestSplit_UnknownLabelStaysText(t *testing.T) {
	_, tbl := Encode(`<g id="1">a</g>`)
	got := Split("x <7> y <1>", tbl)
	want := []Piece{{Text: "x <7> y "}, {Text: "<1>", Label: true}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
}

func TestSplit_NoTagsIsOnePiece(t *testing.T) {
	_, tbl := Encode("plain")
	if got := Split("a <b> c", tbl); !reflect.DeepEqual(got, []Piece{{Text: "a <b> c"}}) {
		t.Fatalf("got %#v", got)
	}
}

func TestSameTags(t *testing.T) {
	src := `<g id="1" ctype="bold">Save</g> the <g id="2" ctype="italic">file</g>{3}`
	rich := `<g id="1" ctype="bold">Save</g> the <g id="2" ctype="italic">file</g><x id="3"/>`
	chips, tbl := Encode(rich)
	if chips != `<1>Save</1> the <2>file</2>{3}` {
		t.Fatalf("unexpected encoding %q (source %q)", chips, src)
	}
	cases := []struct {
		name, target string
		want         bool
	}{
		{"same tags reordered", `Die <2>Datei</2> <1>speichern</1>{3}`, true},
		{"paired tag split around another", `<1>Die </1><2>Datei</2><1> speichern</1>{3}`, true},
		{"paired tag missing", `Die <2>Datei</2> speichern{3}`, false},
		{"closing half deleted", `<1>Die <2>Datei</2> speichern{3}`, false},
		{"closing before opening", `</1>Die<1> <2>Datei</2>{3}`, false},
		{"standalone missing", `<1>Die</1> <2>Datei</2>`, false},
		{"standalone duplicated", `<1>Die</1> <2>Datei</2>{3}{3}`, false},
		{"no tags at all", `Die Datei speichern`, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := SameTags(chips, c.target, tbl); got != c.want {
				t.Errorf("SameTags(%q) = %v, want %v", c.target, got, c.want)
			}
		})
	}
}

func TestSameTags_PlainSegment(t *testing.T) {
	chips, tbl := Encode("Hello")
	if !SameTags(chips, "Hallo <1>", tbl) {
		t.Error("a segment without tags has no labels to break: text that looks like a label is text")
	}
}

// A chip that shows a protected code of the file. A code nothing closes, such
// as <br>, must be there as often as in the source; a code with both halves in
// the source keeps them in order, as a numbered pair does.
func TestSameTags_ProtectedCodes(t *testing.T) {
	const (
		br    = `<x id="1" ctype="x-pattern" original_markup="&lt;br&gt;"/>`
		br2   = `<x id="2" ctype="x-pattern" original_markup="&lt;br&gt;"/>`
		endP  = `<x id="1" ctype="x-pattern" original_markup="&lt;/p&gt;"/>`
		b     = `<x id="1" ctype="x-pattern" original_markup="&lt;b&gt;"/>`
		endB  = `<x id="2" ctype="x-pattern" original_markup="&lt;/b&gt;"/>`
		b2    = `<x id="3" ctype="x-pattern" original_markup="&lt;b&gt;"/>`
		endB2 = `<x id="4" ctype="x-pattern" original_markup="&lt;/b&gt;"/>`
		a     = `<x id="1" ctype="x-pattern" original_markup="&lt;a href=&quot;#&quot;&gt;"/>`
		endA  = `<x id="2" ctype="x-pattern" original_markup="&lt;/a&gt;"/>`
	)
	cases := []struct {
		name, rich, chips, target string
		want                      bool
	}{
		{"kept", "One" + br + "two", "One<br>two", "Eins<br>zwei neu", true},
		{"removed", "One" + br + "two", "One<br>two", "Eins zwei", false},
		{"added", "One" + br + "two", "One<br>two", "Eins<br><br>zwei", false},
		{"one of two removed", "A" + br + "B" + br2 + "C", "A<br>B<br>C", "A<br>B C", false},
		{"a closing code alone", "One" + endP + "two", "One</p>two", "Eins</p>zwei", true},
		{"a placeholder", `One<ph id="1">&lt;br/&gt;</ph>two`, "One<br/>two", "Eins<br/>zwei", true},
		{"next to a numbered pair", `<g id="3">One</g>` + br + "two", "<3>One</3><br>two", "<3>Eins</3><br>zwei", true},
		{"next to a broken numbered pair", `<g id="3">One</g>` + br + "two", "<3>One</3><br>two", "<3>Eins<br>zwei", false},
		{"a pair kept", b + "One" + endB + " two", "<b>One</b> two", "Zwei <b>eins</b>", true},
		{"a pair swapped", b + "One" + endB + " two", "<b>One</b> two", "</b>Eins<b> zwei", false},
		{"a pair repeated", b + "One" + endB + " two", "<b>One</b> two", "<b>Eins</b> und <b>zwei</b>", true},
		{"half of a pair removed", b + "One" + endB + " two", "<b>One</b> two", "<b>Eins zwei", false},
		{"one of two pairs removed", b + "A" + endB + b2 + "B" + endB2, "<b>A</b><b>B</b>", "<b>A</b>B", false},
		{"a pair with an attribute kept", a + "One" + endA, `<a href="#">One</a>`, `<a href="#">Eins</a>`, true},
		{"a pair with an attribute swapped", a + "One" + endA, `<a href="#">One</a>`, `</a>Eins<a href="#">`, false},
		{"halves of two pairs kept", endB + "One" + b, "</b>One<b>", "</b>Eins<b>", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			chips, tbl := Encode(c.rich)
			if chips != c.chips {
				t.Fatalf("encoded as %q, want %q", chips, c.chips)
			}
			if got := SameTags(chips, c.target, tbl); got != c.want {
				t.Errorf("SameTags(%q) = %v, want %v", c.target, got, c.want)
			}
		})
	}
}
