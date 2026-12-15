package wordseg

import (
	"cmp"
	"slices"
	"testing"
)

// Many keys in one pass find what one Find per key finds, in text order and,
// at one position, longest first.
func TestFindKeys_ManyKeysAsFindPerKey(t *testing.T) {
	texts := []string{
		"機械翻訳エンジンで翻訳する。新しいウィンドウを開く。",
		"Open the E-Mail-Adresse settings, then the email address field (E-Mail).",
		"請點擊這裡打開新窗口，然後打開窗口設置。",
		// A key that overlaps itself: like Find, the next occurrence starts
		// after the previous one ends.
		"Sing na-na-na-na now",
	}
	needles := []string{"翻訳", "機械翻訳", "エンジン", "ウィンドウ", "e-mail", "E-Mail-Adresse", "email address", "窗口", "新窗口", "settings", "na-na"}
	for _, text := range texts {
		var want []KeyMatch
		for _, n := range needles {
			for _, r := range FindWholeWords(t.Context(), text, n) {
				want = append(want, KeyMatch{Key: Fold(n).Text, Range: r})
			}
		}
		slices.SortStableFunc(want, func(a, b KeyMatch) int {
			return cmp.Or(cmp.Compare(a.Start, b.Start), cmp.Compare(b.End, a.End), cmp.Compare(a.Key, b.Key))
		})
		got := Prepare(t.Context(), text).FindKeys(NewKeys(needles))
		if !slices.Equal(got, want) {
			t.Errorf("FindKeys in %q =\n  %v\nwant\n  %v", text, got, want)
		}
		if len(want) == 0 {
			t.Errorf("no key found in %q: the case tests nothing", text)
		}
	}
}

// Needles that fold to the same text are one key; empty ones are dropped.
func TestNewKeys_FoldsAndDedupes(t *testing.T) {
	got := Prepare(t.Context(), "Open the gate.").FindKeys(NewKeys([]string{"Gate", "ｇａｔｅ", "gate", ""}))
	want := []KeyMatch{{Key: "gate", Range: Range{9, 13}}}
	if !slices.Equal(got, want) {
		t.Errorf("FindKeys = %v, want %v", got, want)
	}
	if got := Prepare(t.Context(), "Open the gate.").FindKeys(nil); got != nil {
		t.Errorf("FindKeys(nil) = %v, want nil", got)
	}
}
