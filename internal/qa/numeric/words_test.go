package numeric

import (
	"strings"
	"testing"
)

// A number written in words on one side and in digits on the other is the
// same number, in either direction, in cardinal and ordinal forms.
func TestRun_SpelledOutNumbersMatchDigits(t *testing.T) {
	cases := []pairCase{
		{"source words, target digits", "Our team of twelve experts is ready to help.", "Nuestro equipo de 12 expertos está listo para ayudarle.", "en", "es"},
		{"source digits, target words", "Our team of 12 experts is ready to help.", "Nuestro equipo de doce expertos está listo para ayudarle.", "en", "es"},
		{"capitalized at the start", "Twelve experts are ready.", "12 expertos están listos.", "en", "es"},
		{"hyphenated compound", "Twenty-one rooms", "21 habitaciones", "en", "es"},
		{"compound with a space", "Twenty one rooms", "21 habitaciones", "en", "es"},
		{"Spanish compound with y", "Hay 99 habitaciones", "There are ninety-nine rooms", "es", "en"},
		{"German compound word", "21 rooms", "einundzwanzig Zimmer", "en", "de"},
		{"French compound, old spelling", "21 rooms", "vingt et un chambres", "en", "fr"},
		{"French compound, new spelling", "21 rooms", "vingt-et-un chambres", "en", "fr"},
		{"Spanish feminine", "1 night", "una noche", "en", "es"},
		{"German article as one", "1 house", "ein Haus", "en", "de"},
		{"Russian feminine", "2 nights", "две ночи", "en", "ru"},
		{"round hundreds", "three hundred guests", "300 Gäste", "en", "de"},
		{"round thousands", "2000 guests", "dos mil huéspedes", "en", "es"},
		{"English ordinal word", "the twelfth floor", "la planta 12", "en", "es"},
		{"Spanish ordinal word", "12th floor", "duodécimo piso", "en", "es"},
		{"regional target falls back to its language", "twelve experts", "12 expertos", "en", "es-mx"},
		{"Norwegian Bokmål", "12 rooms", "tolv rom", "en", "nb"},
		{"next to other numbers", "Room 4 for twelve guests", "Habitación 4 para 12 huéspedes", "en", "es"},
		{"thousands grouped with a space", "two thousand guests", "2\u202f000 invités", "en", "fr"},
		{"ten thousand grouped with a space", "ten thousand guests", "10 000 invités", "en", "fr"},
		{"thousands grouped with an apostrophe", "2'000 Gäste", "two thousand guests", "de-ch", "en"},
		{"language without CLDR locale data", "2 rooms", "marluk inissiat", "en", "kl"},
	}
	for _, tc := range cases {
		if got := Run(tc.source, tc.target, tc.sl, tc.tl, allChecks); len(got) != 0 {
			t.Errorf("%s: %q → %q: want no findings, got %+v", tc.name, tc.source, tc.target, got)
		}
	}
}

// Words only ever stand in for a number of the other side: a different
// value is still found, and a word that is part of a longer word is no
// number at all.
func TestRun_SpelledOutNumbersKeepRealErrors(t *testing.T) {
	cases := []struct {
		pairCase
		checkType string
		message   string
	}{
		{pairCase{"different value in words", "Our team of twelve experts", "Nuestro equipo de 13 expertos", "en", "es"}, "number_added", "13"},
		{pairCase{"different value in digits", "Our team of 12 experts", "Nuestro equipo de trece expertos", "en", "es"}, "number_consistency", "12"},
		{pairCase{"number inside a longer word", "We often meet", "Nos reunimos 10 veces", "en", "es"}, "number_added", "10"},
		{pairCase{"word of another language", "zwölf Experten", "12 experts", "en", "es"}, "number_added", "12"},
		{pairCase{"one of two numbers spelled out", "twelve experts in 3 offices", "12 expertos en 4 oficinas", "en", "es"}, "number_added", "source: 4"},
	}
	for _, tc := range cases {
		got := find(Run(tc.source, tc.target, tc.sl, tc.tl, allChecks), tc.checkType)
		if got == nil || !strings.Contains(got.Message, tc.message) {
			t.Errorf("%s: %q → %q: want a %s finding with %q, got %+v", tc.name, tc.source, tc.target, tc.checkType, tc.message, got)
		}
	}
}

// A number in words is never itself a finding: "ein" is also the German
// article, so a word with nothing to stand in for is not missing or added.
func TestRun_SpelledOutNumbersRaiseNothingAlone(t *testing.T) {
	cases := []pairCase{
		{"article in the target", "Book 2 rooms", "Buchen Sie 2 Zimmer in einem Haus", "en", "de"},
		{"word in the source only", "one of the 3 best hotels", "entre los 3 mejores hoteles", "en", "es"},
		{"word in the target only", "among the 3 best hotels", "uno de los 3 mejores hoteles", "en", "es"},
	}
	for _, tc := range cases {
		if got := Run(tc.source, tc.target, tc.sl, tc.tl, allChecks); len(got) != 0 {
			t.Errorf("%s: %q → %q: want no findings, got %+v", tc.name, tc.source, tc.target, got)
		}
	}
}
