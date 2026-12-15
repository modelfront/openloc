package qa

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"openloc/internal/langcode"
)

// checkPunctuation compares the sentence-final mark and the leading bullet or
// inverted mark of source and target. Final marks compare by meaning, so a
// Japanese "。" matches an English ".".
func checkPunctuation(p CheckAllParams, severity string) *Issue {
	source := strings.TrimSpace(p.Source)
	target := strings.TrimSpace(p.Target)
	if source == "" || target == "" {
		return nil
	}
	sourceLang := baseLang(p.SourceLanguage)
	targetLang := baseLang(p.TargetLanguage)

	var issues []string

	srcEnd := lastMark(source, sourceLang)
	tgtEnd := lastMark(target, targetLang)
	if !sameMark(srcEnd, tgtEnd) {
		switch {
		case tgtEnd.class == 0 && dropsEndMark(targetLang, srcEnd.class),
			srcEnd.class == 0 && dropsEndMark(sourceLang, tgtEnd.class):
			// Thai and Lao end a sentence without a mark, on either side.
		case tgtEnd.class == 0:
			issues = append(issues, fmt.Sprintf("missing trailing %q", srcEnd.named()))
		case srcEnd.class == 0:
			issues = append(issues, fmt.Sprintf("unexpected trailing %q", tgtEnd.named()))
		default:
			src, tgt := srcEnd.spelled(), tgtEnd.spelled()
			if srcEnd.ascii() && tgtEnd.ascii() && srcEnd.text != tgtEnd.text {
				src, tgt = srcEnd.named(), tgtEnd.named()
			}
			issues = append(issues, fmt.Sprintf("trailing punctuation: source %q vs target %q", src, tgt))
		}
	}

	if srcStart := firstPunct(source); srcStart != "" && firstPunct(target) == "" {
		issues = append(issues, fmt.Sprintf("missing leading %q", srcStart))
	}

	if len(issues) == 0 {
		return nil
	}

	return &Issue{
		CheckType: "punctuation",
		Severity:  severity,
		Message:   fmt.Sprintf("Punctuation mismatch — %s", strings.Join(issues, "; ")),
	}
}

// endMark is the mark that ends a segment: the character as written and the
// ASCII mark it means. class 0 is no mark. endsAny is a full stop that also
// ends a question or exclamation.
type endMark struct {
	text    string
	class   rune
	endsAny bool
}

// endMarkClass maps each sentence-final mark to the ASCII mark it means.
// Escaped: U+0589 Armenian full stop; U+06D4 Urdu full stop, U+061F and
// U+061B Arabic question mark and semicolon; U+037E Greek question mark;
// U+0964 and U+0965 danda and double danda; U+1362, U+1367, U+1364, U+1365
// and U+1366 Ethiopic full stop, question mark, semicolon, colon and preface
// colon; U+17D4, U+17D5 and U+17D6 Khmer full stop, end of section and colon;
// U+104B Burmese full stop.
var endMarkClass = map[rune]rune{
	'.': '.', '。': '.', '｡': '.', '．': '.', '\u0589': '.', '\u06d4': '.',
	'\u0964': '.', '\u0965': '.', '\u1362': '.', '\u17d4': '.', '\u17d5': '.', '\u104b': '.',
	'!': '!', '！': '!',
	'?': '?', '？': '?', '\u061f': '?', '\u037e': '?', '\u1367': '?',
	':': ':', '：': ':', '\u1365': ':', '\u1366': ':', '\u17d6': ':',
	';': ';', '；': ';', '\u061b': ';', '\u1364': ';',
	'…': '…',
}

// lastMark reads the mark that ends s, written in base language lang. Three
// dots are an ellipsis, and in Greek ";" is the question mark. text is the
// last character as written.
func lastMark(s, lang string) endMark {
	r, _ := utf8.DecodeLastRuneInString(s)
	class := endMarkClass[r]
	switch {
	case strings.HasSuffix(s, "..."):
		class = '…'
	case r == ';' && lang == "el":
		class = '?'
	}
	if class == 0 {
		return endMark{}
	}
	return endMark{text: string(r), class: class, endsAny: endsAnySentence(r, lang)}
}

// named is the mark as a finding names it. A finding's message is its ignore
// key, so an ASCII mark stays as written ("..." reads "."); a message that
// would then name one character on both sides uses spelled instead.
func (m endMark) named() string {
	if m.ascii() {
		return m.text
	}
	return m.spelled()
}

// spelled names the mark by what it means where the character alone would
// mislead: three dots read "...", and a Greek question mark or an Armenian
// full stop says what it is.
func (m endMark) spelled() string {
	switch {
	case m.class == '…' && m.text == ".":
		return "..."
	case m.class == '?' && (m.text == ";" || m.text == "\u037e"):
		return "; (Greek question mark)"
	case m.text == armenianFullStop:
		return armenianFullStop + " (Armenian full stop)"
	}
	return m.text
}

func (m endMark) ascii() bool {
	return m.text != "" && m.text[0] < utf8.RuneSelf
}

// armenianFullStop looks like a colon, so a finding names it.
const armenianFullStop = "\u0589"

// endsAnySentence reports whether r, in base language lang, ends a question or
// exclamation as well as a statement. Armenian puts "՞" on a word, Burmese
// ends a question with a particle and Japanese with "か", and each closes the
// sentence with its full stop.
func endsAnySentence(r rune, lang string) bool {
	return string(r) == armenianFullStop || r == '\u104b' || (lang == "ja" && (r == '。' || r == '｡'))
}

// sameMark reports whether two end marks mean the same.
func sameMark(a, b endMark) bool {
	return a.class == b.class ||
		(a.endsAny && endsSentence(b.class)) ||
		(b.endsAny && endsSentence(a.class))
}

// endsSentence reports whether class is a full stop, exclamation or question mark.
func endsSentence(class rune) bool {
	return class == '.' || class == '!' || class == '?'
}

// dropsEndMark reports whether a sentence in base language lang may end
// without a mark of the given class, where the other side has one.
func dropsEndMark(lang string, class rune) bool {
	return (lang == "th" || lang == "lo") && endsSentence(class)
}

func baseLang(code string) string {
	return langcode.BaseLang(langcode.Normalize(code))
}

var leadingPunct = map[rune]bool{
	'•': true, '–': true, '—': true, '-': true,
	'¿': true, '¡': true,
}

func firstPunct(s string) string {
	if s == "" {
		return ""
	}
	for _, r := range s {
		if leadingPunct[r] {
			return string(r)
		}
		break
	}
	return ""
}
