package langcode

import (
	"reflect"
	"testing"
)

func TestNumberWords_Find(t *testing.T) {
	cases := []struct {
		lang, text string
		want       []int
	}{
		{"en", "Our team of twelve experts", []int{12}},
		{"en", "Twenty-One rooms and a thirtieth birthday", []int{21, 30}},
		{"en", "twenty one rooms", []int{21}},
		{"en", "We often meet at seventeen", []int{17}},   // "ten" in "often" is no number
		{"en", "twenty, one", []int{20, 1}},               // a comma ends a number
		{"en", "three hundred twelve", []int{300, 12}},    // above 100 only round hundreds and thousands
		{"es", "noventa y nueve habitaciones", []int{99}}, // the longest phrase wins
		{"es", "una noche, dos mil huéspedes", []int{1, 2000}},
		{"de", "ein­und­zwanzig Zimmer", []int{21}}, // soft hyphens in the text
		{"de", "EINUNDZWANZIG", []int{21}},
		{"fr", "vingt et un, vingt-et-un", []int{21, 21}},
		{"fr-be", "septante", []int{70}},
		{"ro", "şase camere", []int{6}}, // cedilla ş is comma-below ș
		{"ru", "две ночи", []int{2}},
		{"nb", "tolv rom", []int{12}},       // Bokmål falls back to Norwegian
		{"fil", "labíng-dalawá", []int{12}}, // "fil" is normalized to "tl"
		{"en", "", nil},
	}
	for _, tc := range cases {
		w := NumberWordsFor(tc.lang)
		if w == nil {
			t.Errorf("%s: no number words", tc.lang)
			continue
		}
		if got := w.Find(tc.text); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s %q: got %v, want %v", tc.lang, tc.text, got, tc.want)
		}
	}
}

// A phrase CLDR gives more than one value yields each of them.
func TestNumberWords_PhraseWithSeveralValues(t *testing.T) {
	if got := NumberWordsFor("hr").Find("šesti"); !reflect.DeepEqual(got, []int{6, 600}) {
		t.Errorf("got %v, want [6 600]", got)
	}
}

// Languages written without spaces between words, and languages CLDR has
// no spell-out rules for, have no number words; a nil table finds nothing.
func TestNumberWordsFor_None(t *testing.T) {
	for _, code := range []string{"zh-hans", "ja", "th", "xx", ""} {
		if w := NumberWordsFor(code); w != nil {
			t.Errorf("%q: want no number words", code)
		}
	}
	var none *NumberWords
	if got := none.Find("twelve"); got != nil {
		t.Errorf("nil table: got %v", got)
	}
}
