package wordseg

import (
	"context"
	"strings"
	"unicode/utf8"
)

// Token is one word of a text, as a byte range of the original text.
type Token struct {
	Start, End int
	// Tight: the token touches the one before it, and the joint has a
	// no-space letter on one side (新しい|ウィンドウ, Windows|を), so the two
	// may form one term with nothing between them.
	Tight bool
}

// Tokens returns the words of a text that holds a no-space letter: the pieces
// between the segmenter's boundaries that hold a letter or a number. It
// returns nil for text without such a letter, and when the segmenter fails or
// ctx ends before it runs.
func Tokens(ctx context.Context, text string) []Token {
	f := Fold(text)
	if !needsSegmenter(f.Text) {
		return nil
	}
	bounds, ok := boundaries(ctx, f.Text)
	if !ok {
		return nil
	}
	var toks []Token
	prev, prevEnd := 0, -1 // the last boundary between fold units; the last token's folded end
	for _, b := range bounds[1:] {
		if !f.edge(b) {
			continue
		}
		piece := f.Text[prev:b]
		if strings.IndexFunc(piece, isLetterOrNumber) >= 0 {
			toks = append(toks, Token{Start: f.Orig(prev), End: f.Orig(b), Tight: prev == prevEnd && tightJoint(f.Text, prev)})
			prevEnd = b
		}
		prev = b
	}
	return toks
}

// tightJoint reports a no-space letter right before or right after folded
// offset p.
func tightJoint(folded string, p int) bool {
	before, _ := utf8.DecodeLastRuneInString(folded[:p])
	after, _ := utf8.DecodeRuneInString(folded[p:])
	return IsNoSpace(before) || IsNoSpace(after)
}
