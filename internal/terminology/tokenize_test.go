package terminology

import (
	"fmt"
	"sort"
	"strings"
	"testing"
	"unicode/utf8"

	"openloc/internal/wordseg"
)

func TestTokenizeSourceText(t *testing.T) {
	tests := []struct {
		name   string
		text   string
		maxN   int
		expect []string
	}{
		{
			name:   "single word",
			text:   "password",
			maxN:   3,
			expect: []string{"password"},
		},
		{
			name:   "strips punctuation",
			text:   "Reset your password.",
			maxN:   2,
			expect: []string{"reset", "your", "password", "reset your", "your password", "password.", "your password."},
		},
		{
			name:   "preserves hyphens",
			text:   "Enable two-factor authentication.",
			maxN:   2,
			expect: []string{"enable", "two-factor", "authentication", "enable two-factor", "two-factor authentication", "authentication.", "two-factor authentication."},
		},
		{
			name: "handles bullet points",
			text: "• Click the 'Forgotten your password?' link",
			maxN: 3,
			expect: []string{
				"click", "the", "forgotten", "your", "password", "link",
				"click the", "the forgotten", "forgotten your", "your password", "password link",
				"click the forgotten", "the forgotten your", "forgotten your password", "your password link",
			},
		},
		{
			name:   "deduplicates",
			text:   "the the the",
			maxN:   2,
			expect: []string{"the", "the the"},
		},
		{
			name:   "preserves accented chars",
			text:   "Über die Straße",
			maxN:   2,
			expect: []string{"über", "die", "straße", "über die", "die straße"},
		},
		{
			name:   "maxN=1 only unigrams",
			text:   "email address reset",
			maxN:   1,
			expect: []string{"email", "address", "reset"},
		},
		// 6.5: CJK full-width punctuation should be stripped
		{
			name: "strips CJK full-width punctuation",
			text: "数据库，管理。系统",
			maxN: 2,
			expect: []string{"数据库", "管理", "系统", "数据库 管理", "管理 系统",
				// The segmenter's runs of up to maxN words across
				// punctuation, cut from the text as written, and the one
				// whose full-width comma folds to ",".
				"数据库，管理", "管理。系统", "数据库,管理"},
		},
		// 6.5: CJK full-width colon and parentheses
		{
			name:   "strips CJK brackets and colons",
			text:   "设置（高级）：完成",
			maxN:   1,
			expect: []string{"设置", "高级", "完成"},
		},
		// A term with punctuation is a token as written, at any place in the
		// sentence; CJK punctuation still splits.
		{
			name:   "keeps punctuation that terms hold",
			text:   "Our R&D team (Acme Inc.) uses Node.js.",
			maxN:   1,
			expect: []string{"our", "r", "d", "team", "acme", "inc", "uses", "node", "js", "r&d", "inc.", "node.js.", "node.js"},
		},
		// A possessive/contraction apostrophe glues the word together — the
		// tokenizer must NOT split it into a bare "s"/"t" fragment (which would
		// spuriously match single-letter terms). Keep in sync with the
		// word-boundary rule in internal/qa/checker.go.
		{
			name:   "keeps an intra-word apostrophe (possessive)",
			text:   "a company's quality",
			maxN:   1,
			expect: []string{"a", "company's", "quality"},
		},
		{
			name:   "keeps an intra-word apostrophe (contraction)",
			text:   "I don't know",
			maxN:   1,
			expect: []string{"i", "don't", "know"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := tokenizeSourceText(t.Context(), tc.text, tc.maxN)
			if len(got) != len(uniq(got)) {
				t.Fatalf("duplicate keys: %v", got)
			}
			sort.Strings(got)
			sort.Strings(tc.expect)

			if len(got) != len(tc.expect) {
				t.Fatalf("expected %d tokens, got %d\nexpected: %v\ngot:      %v", len(tc.expect), len(got), tc.expect, got)
			}
			for i := range got {
				if got[i] != tc.expect[i] {
					t.Errorf("token[%d]: expected %q, got %q", i, tc.expect[i], got[i])
				}
			}
		})
	}
}

func uniq(ss []string) map[string]bool {
	m := make(map[string]bool, len(ss))
	for _, s := range ss {
		m[s] = true
	}
	return m
}

// A Japanese source sentence has no spaces: the segmenter's words make the
// keys, so the term ウィンドウ is found. 窓 is not a word of the sentence.
func TestTokenize_JapaneseSourceFindsTheWord(t *testing.T) {
	got := uniq(tokenizeSourceText(t.Context(), "ここをクリックして新しいウィンドウを開く", 4))
	for _, want := range []string{"ウィンドウ", "新しいウィンドウ", "クリック", "開く"} {
		if !got[want] {
			t.Errorf("no key %q in %v", want, got)
		}
	}
	for _, not := range []string{"窓", "ウィンド", "ィンドウ"} {
		if got[not] {
			t.Errorf("unexpected key %q", not)
		}
	}
}

// Inside a no-space run, every run of 1 to 8 words is a key; 9 is too many.
func TestTokenize_TightRunsUpToEightWords(t *testing.T) {
	text := "患者は医師の指示に従って薬を服用する。"
	toks := wordseg.Tokens(t.Context(), text)
	if len(toks) < 10 {
		t.Fatalf("the segmenter gives %d words, the test needs at least 10", len(toks))
	}
	for _, tok := range toks[1:] {
		if !tok.Tight {
			t.Fatalf("%q is not tight against the word before it", text[tok.Start:tok.End])
		}
	}
	got := uniq(tokenizeSourceText(t.Context(), text, 4))
	key := func(i, j int) string { return text[toks[i].Start:toks[j].End] }
	for i := range toks {
		for j := i; j < len(toks) && j-i+1 <= 9; j++ {
			n := j - i + 1
			if want := n <= 8; got[key(i, j)] != want {
				t.Errorf("key %q (%d words): present %v, want %v", key(i, j), n, got[key(i, j)], want)
			}
		}
	}
}

// A Latin word glued to Japanese is a word of its own, and joins the words
// before it as today (up to four, with the space between).
func TestTokenize_LatinWordGluedToJapanese(t *testing.T) {
	got := uniq(tokenizeSourceText(t.Context(), "Open Microsoft Windowsを開く", 4))
	for _, want := range []string{"windows", "microsoft windows", "open microsoft windows", "windowsを", "windowsを開く"} {
		if !got[want] {
			t.Errorf("no key %q in %v", want, got)
		}
	}
}

// A key is cut from the text as written and lowercased (the database compares
// lower(source_term)); one that NFKC folds to something else gives its folded
// form too, so half-width and full-width text finds a term written normally.
func TestTokenize_KeysAsWrittenAndFolded(t *testing.T) {
	for text, want := range map[string][]string{
		"ｳｨﾝﾄﾞｳを閉じる":   {"ｳｨﾝﾄﾞｳ", "ウィンドウ"},
		"Ｗｉｎｄｏｗｓ を開く":  {"ｗｉｎｄｏｗｓ", "windows"},
		"Open Ｗｉｎｄｏｗｓ": {"open ｗｉｎｄｏｗｓ", "open windows", "windows"},
	} {
		got := uniq(tokenizeSourceText(t.Context(), text, 4))
		for _, key := range want {
			if !got[key] {
				t.Errorf("%q: no key %q in %v", text, key, got)
			}
		}
	}
}

// One huge Korean word makes a few keys, not one per syllable: a stem drops
// at most four trailing syllables, and only the first 20,000 characters of a
// text make keys. A term before it is still found.
func TestTokenize_LongHangulWordStaysLinear(t *testing.T) {
	for _, n := range []int{2_000, 50_000} {
		t.Run(fmt.Sprintf("%d syllables", n), func(t *testing.T) {
			text := "새 윈도우를 " + strings.Repeat("가나다라", n/4)
			keys := tokenizeSourceText(t.Context(), text, 4)
			if len(keys) > 30 {
				t.Errorf("%d keys, want at most 30", len(keys))
			}
			for _, k := range keys {
				if c := utf8.RuneCountInString(k); c > maxKeyRunes {
					t.Fatalf("a key of %d characters, want at most %d", c, maxKeyRunes)
				}
			}
			if got := uniq(keys); !got["윈도우"] || !got["새 윈도우"] {
				t.Errorf("no key 윈도우 or 새 윈도우 among %d keys", len(keys))
			}
		})
	}
}

// Korean puts a particle right after a word: a key that ends in Hangul also
// gives the keys without its trailing syllables, so 윈도우를 finds 윈도우. The
// start stays strict: 도우 is no key.
func TestTokenize_KoreanPrefixKeys(t *testing.T) {
	got := uniq(tokenizeSourceText(t.Context(), "새 윈도우를 여세요", 4))
	for _, want := range []string{"윈도우를", "윈도우", "새 윈도우를", "새 윈도우"} {
		if !got[want] {
			t.Errorf("no key %q in %v", want, got)
		}
	}
	for _, not := range []string{"도우", "우를", "새 "} {
		if got[not] {
			t.Errorf("unexpected key %q", not)
		}
	}
	if got := uniq(tokenizeSourceText(t.Context(), "Windows를 설치하세요", 4)); !got["windows"] {
		t.Errorf("no key windows in %v", got)
	}
}

// A super- or subscript digit or a fraction is a boundary for the whole-word
// rule ("CO" is whole in "CO₂"), so the lookup also has a key for the word in
// front of it, beside the key that keeps it (a glossary may hold "CO₂").
func TestTokenize_NumberSignsEndAWord(t *testing.T) {
	for text, want := range map[string][]string{
		"Install CO₂ sensors": {"co", "co₂", "install co"},
		"Gerät¹ prüfen":       {"gerät", "gerät¹", "gerät prüfen"},
		"Add ½ cup":           {"add", "cup", "½"},
		"R&D² budget":         {"r&d", "r&d budget", "r&d²"},
		"Install Node.js¹":    {"node.js", "install node.js"},
	} {
		got := uniq(tokenizeSourceText(t.Context(), text, 4))
		for _, key := range want {
			if !got[key] {
				t.Errorf("%q: no key %q in %v", text, key, got)
			}
		}
	}
}
