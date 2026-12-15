package parser

import (
	"slices"
	"testing"
)

type noTranslateSeg struct {
	key         string
	noTranslate bool
}

func noTranslateSegs(t *testing.T, p XLIFF, doc string) []noTranslateSeg {
	t.Helper()
	segs, err := p.Parse([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	out := make([]noTranslateSeg, len(segs))
	for i, s := range segs {
		out[i] = noTranslateSeg{s.Key, s.NoTranslate}
	}
	return out
}

// A unit marked translate="no" is left out of a parse, and returned, marked,
// when the parser keeps such units. A kept unit takes its id like any other,
// so a later unit with the same id in another file is keyed by its file.
func TestXLIFFKeepNoTranslate(t *testing.T) {
	v12 := `<?xml version="1.0" encoding="UTF-8"?>
<xliff version="1.2" xmlns="urn:oasis:names:tc:xliff:document:1.2">
  <file original="a" source-language="en" target-language="de" datatype="plaintext"><body>
    <trans-unit id="1"><source>One</source><target>Eins</target></trans-unit>
    <trans-unit id="2" translate="no"><source>Two</source><target>Zwei</target></trans-unit>
    <trans-unit id="3"><source>Three</source><target>Drei</target></trans-unit>
  </body></file>
</xliff>`
	// The group's translate="no" reaches u2; u3 turns it back on; the id u1
	// is taken in the first file by a unit that is not translatable.
	v2 := `<?xml version="1.0" encoding="UTF-8"?>
<xliff version="2.0" xmlns="urn:oasis:names:tc:xliff:document:2.0" srcLang="en" trgLang="de">
  <file id="f1">
    <unit id="u1" translate="no"><segment><source>One</source><target>Eins</target></segment></unit>
    <group id="g" translate="no">
      <unit id="u2"><segment><source>Two</source><target>Zwei</target></segment></unit>
      <unit id="u3" translate="yes"><segment><source>Three</source><target>Drei</target></segment></unit>
    </group>
  </file>
  <file id="f2">
    <unit id="u1"><segment><source>Four</source><target>Vier</target></segment></unit>
  </file>
</xliff>`
	for _, tc := range []struct {
		name string
		doc  string
		keep bool
		want []noTranslateSeg
	}{
		{"1.2 default", v12, false, []noTranslateSeg{{"1", false}, {"3", false}}},
		{"1.2 kept", v12, true, []noTranslateSeg{{"1", false}, {"2", true}, {"3", false}}},
		{"2.0 default", v2, false, []noTranslateSeg{{"u3", false}, {"u1", false}}},
		{"2.0 kept", v2, true, []noTranslateSeg{{"u1", true}, {"u2", true}, {"u3", false}, {"f2/u1", false}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := noTranslateSegs(t, XLIFF{KeepNoTranslate: tc.keep}, tc.doc); !slices.Equal(got, tc.want) {
				t.Errorf("segments = %+v, want %+v", got, tc.want)
			}
		})
	}
}
