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
