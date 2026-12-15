package parser

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"
)

// fileContext is what the editor's Context section shows for one segment.
type fileContext struct {
	stringID string
	notes    []string
}

func contextsOf(t *testing.T, segs []Segment, err error) map[string]fileContext {
	t.Helper()
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	out := make(map[string]fileContext, len(segs))
	for _, s := range segs {
		out[s.Text] = fileContext{stringID: s.StringID, notes: s.Notes}
	}
	return out
}

func assertContexts(t *testing.T, got, want map[string]fileContext) {
	t.Helper()
	for text, w := range want {
		g, ok := got[text]
		if !ok {
			t.Errorf("no segment %q (got %v)", text, got)
			continue
		}
		if g.stringID != w.stringID || !reflect.DeepEqual(g.notes, w.notes) {
			t.Errorf("%q: string id %q notes %q, want %q %q", text, g.stringID, g.notes, w.stringID, w.notes)
		}
	}
}

func TestFileContext_JSONKeyPathIsTheStringID(t *testing.T) {
	segs, err := JSONi18n{}.Parse([]byte(`{"login": {"title": "Sign in", "button": "Confirm"}}`))
	assertContexts(t, contextsOf(t, segs, err), map[string]fileContext{
		"Sign in": {stringID: "login.title"},
		"Confirm": {stringID: "login.button"},
	})
}

func TestFileContext_AppleStringsComments(t *testing.T) {
	src := `/*
  Localizable.strings
  Created by a developer.
*/

/* Button on the sign-in screen,
   keep it short */
"login.confirm" = "Confirm";

// Title of the settings page
/* All caps */
"settings.title" = "SETTINGS";
/* No comment provided by engineer. */
"plain" = "Plain";
/* Belongs to nobody: a blank line follows */

"after.gap" = "After gap";
`
	segs, err := AppleStrings{}.Parse([]byte(src))
	assertContexts(t, contextsOf(t, segs, err), map[string]fileContext{
		"Confirm":   {stringID: "login.confirm", notes: []string{"Button on the sign-in screen,\nkeep it short"}},
		"SETTINGS":  {stringID: "settings.title", notes: []string{"Title of the settings page", "All caps"}},
		"Plain":     {stringID: "plain"},
		"After gap": {stringID: "after.gap"},
	})
}

// A comment that closes before the end of its line must not swallow the
// entries after it.
func TestFileContext_AppleCommentClosingMidLine(t *testing.T) {
	src := `/* Header */ "same.line" = "Same line";
"after.single" = "After single";
/* Block
   ends here */ "closing.line" = "Closing line";
"after.block" = "After block";
`
	segs, err := AppleStrings{}.Parse([]byte(src))
	assertContexts(t, contextsOf(t, segs, err), map[string]fileContext{
		"After single": {stringID: "after.single"},
		"After block":  {stringID: "after.block"},
	})
}

func TestFileContext_POExtractedComments(t *testing.T) {
	src := `#. TRANSLATORS: the button that confirms
#. the payment.
# A translator's own remark, not the developer's.
#: src/pay.c:42
msgid "Confirm"
msgstr ""

#. One file, many files.
msgid "%d file"
msgid_plural "%d files"
msgstr[0] ""
msgstr[1] ""

msgid "No comment"
msgstr ""
`
	segs, err := PO{}.Parse([]byte(src))
	assertContexts(t, contextsOf(t, segs, err), map[string]fileContext{
		"Confirm":    {notes: []string{"TRANSLATORS: the button that confirms\nthe payment."}},
		"%d file":    {notes: []string{"One file, many files."}},
		"%d files":   {notes: []string{"One file, many files."}},
		"No comment": {},
	})
}

func TestFileContext_AndroidComments(t *testing.T) {
	src := `<?xml version="1.0" encoding="utf-8"?>
<!-- Strings of the app. -->

<resources>
    <!-- Button label, all caps -->
    <string name="confirm">CONFIRM</string>
    <string name="cancel">Cancel</string>

    <!-- Section: settings -->

    <string name="title">Settings</string>
    <!-- Days of the week -->
    <string-array name="days">
        <item>Monday</item>
        <!-- Short form -->
        <item>Tue</item>
    </string-array>
    <string name="inner">Hi <!-- not a note --> there</string>
    <string name="trailing">Trailing</string> <!-- about the string before, not the next -->
    <string name="next">Next</string>
</resources>`
	segs, err := AndroidXML{}.Parse([]byte(src))
	assertContexts(t, contextsOf(t, segs, err), map[string]fileContext{
		"CONFIRM":  {stringID: "confirm", notes: []string{"Button label, all caps"}},
		"Cancel":   {stringID: "cancel"},
		"Settings": {stringID: "title"},
		"Monday":   {stringID: "days[0]", notes: []string{"Days of the week"}},
		"Tue":      {stringID: "days[1]", notes: []string{"Days of the week", "Short form"}},
		"Hi there": {stringID: "inner"},
		"Trailing": {stringID: "trailing"},
		"Next":     {stringID: "next"},
	})
}

func TestFileContext_XLIFFNotesAndResourceNames(t *testing.T) {
	src := `<?xml version="1.0" encoding="UTF-8"?>
<xliff version="1.2" xmlns="urn:oasis:names:tc:xliff:document:1.2">
  <file original="app" source-language="en" target-language="fr" datatype="plaintext">
    <body>
      <trans-unit id="42" resname="login.confirm">
        <source>Confirm</source>
        <note from="developer">Button label</note>
        <note>Keep under 20 characters</note>
      </trans-unit>
      <trans-unit id="settings.title">
        <source>Settings</source>
      </trans-unit>
      <trans-unit id="7">
        <source>Numbered</source>
      </trans-unit>
      <trans-unit id="3F2504E0-4F89-11D3-9A0C-0305E82C3301">
        <source>Guid</source>
        <alt-trans><source>Guid</source><target>Guide</target><note>From the TM</note></alt-trans>
      </trans-unit>
    </body>
  </file>
</xliff>`
	segs, err := XLIFF{}.Parse([]byte(src))
	assertContexts(t, contextsOf(t, segs, err), map[string]fileContext{
		"Confirm":  {stringID: "login.confirm", notes: []string{"Button label", "Keep under 20 characters"}},
		"Settings": {stringID: "settings.title"},
		"Numbered": {},
		"Guid":     {},
	})
}

func TestFileContext_XLIFFSegmentsOfOneUnitShareItsNotes(t *testing.T) {
	src := `<?xml version="1.0" encoding="UTF-8"?>
<xliff version="1.2" xmlns="urn:oasis:names:tc:xliff:document:1.2">
  <file original="doc" source-language="en" target-language="fr" datatype="plaintext">
    <body>
      <trans-unit id="intro" resname="intro">
        <source>One. Two.</source>
        <seg-source><mrk mtype="seg" mid="1">One.</mrk> <mrk mtype="seg" mid="2">Two.</mrk></seg-source>
        <note>Welcome text</note>
      </trans-unit>
    </body>
  </file>
</xliff>`
	segs, err := XLIFF{}.Parse([]byte(src))
	assertContexts(t, contextsOf(t, segs, err), map[string]fileContext{
		"One.": {stringID: "intro", notes: []string{"Welcome text"}},
		"Two.": {stringID: "intro", notes: []string{"Welcome text"}},
	})
}

func TestFileContext_XLSXSourceCellIsTheStringID(t *testing.T) {
	content := buildXLSX(t, []string{"en", "fr"}, [][]string{{"Hello", "Bonjour"}, {"", ""}, {"Bye", ""}})
	segs, err := XLSX{}.Parse(content)
	got := contextsOf(t, segs, err)
	assertContexts(t, got, map[string]fileContext{
		"Hello": {stringID: "Sheet1!A2"},
		"Bye":   {stringID: "Sheet1!A4"},
	})
	for _, s := range segs {
		if s.Context != "" {
			t.Errorf("%q: context %q, want none", s.Text, s.Context)
		}
	}
}

// An XLIFF unit's maxwidth is a character limit only when its size-unit says
// char: XLIFF's default unit is the pixel, and a byte is no character.
func TestFileContext_XLIFFMaxLength(t *testing.T) {
	src := `<?xml version="1.0" encoding="UTF-8"?>
<xliff version="1.2" xmlns="urn:oasis:names:tc:xliff:document:1.2">
  <file original="app" source-language="en" target-language="fr" datatype="plaintext">
    <body>
      <trans-unit id="button.save" maxwidth="20" size-unit="char">
        <source>Save</source>
      </trans-unit>
      <trans-unit id="title.pixels" maxwidth="200">
        <source>Pixels</source>
      </trans-unit>
      <trans-unit id="title.bytes" maxwidth="30" size-unit="byte">
        <source>Bytes</source>
      </trans-unit>
      <trans-unit id="title.bad" maxwidth="many" size-unit="char">
        <source>Not a number</source>
      </trans-unit>
      <trans-unit id="intro" maxwidth="40" size-unit="char">
        <source>One. Two.</source>
        <seg-source><mrk mtype="seg" mid="1">One.</mrk> <mrk mtype="seg" mid="2">Two.</mrk></seg-source>
      </trans-unit>
    </body>
  </file>
</xliff>`
	segs, err := XLIFF{}.Parse([]byte(src))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	want := map[string]int{"Save": 20, "Pixels": 0, "Bytes": 0, "Not a number": 0, "One.": 40, "Two.": 40}
	got := map[string]int{}
	for _, s := range segs {
		got[s.Text] = s.MaxLength
	}
	for text, w := range want {
		if g, ok := got[text]; !ok || g != w {
			t.Errorf("%q: max length %d (found %v), want %d", text, g, ok, w)
		}
	}
}

// What a file says about a string is capped per segment: an XLIFF unit's
// notes are copied onto each of its segments, so an uncapped note would
// multiply into the database once per segment.
func TestClipFileContext(t *testing.T) {
	long := func(n int) string { return strings.Repeat("é", n) }
	s := Segment{
		StringID: long(MaxStringIDRunes + 10),
		Context:  long(MaxContextRunes + 10),
		Notes:    []string{"short", long(MaxNotesRunes), "dropped"},
	}
	ClipFileContext(&s)
	if n := utf8.RuneCountInString(s.StringID); n != MaxStringIDRunes {
		t.Errorf("string id has %d runes, want %d", n, MaxStringIDRunes)
	}
	if n := utf8.RuneCountInString(s.Context); n != MaxContextRunes {
		t.Errorf("context has %d runes, want %d", n, MaxContextRunes)
	}
	total := 0
	for _, n := range s.Notes {
		total += utf8.RuneCountInString(n)
	}
	if len(s.Notes) != 2 || s.Notes[0] != "short" || total != MaxNotesRunes {
		t.Errorf("notes %d (%d runes in all), want the first whole and the second cut to %d runes in all", len(s.Notes), total, MaxNotesRunes)
	}

	small := Segment{StringID: "k", Context: "c", FileNotes: []string{"f"}, Notes: []string{"a", "b"}}
	ClipFileContext(&small)
	if small.StringID != "k" || small.Context != "c" || len(small.FileNotes) != 1 || len(small.Notes) != 2 {
		t.Errorf("a small context changed: %+v", small)
	}
}

// File notes and the string's own notes have a cap each: a long note about
// the whole file never pushes out the string's own notes, which set the
// editor's note chip.
func TestClipFileContext_FileNotesHaveTheirOwnCap(t *testing.T) {
	over := Segment{
		FileNotes: []string{strings.Repeat("f", MaxNotesRunes+5)},
		Notes:     []string{"own", strings.Repeat("n", MaxNotesRunes), "dropped"},
	}
	ClipFileContext(&over)
	if len(over.FileNotes) != 1 || utf8.RuneCountInString(over.FileNotes[0]) != MaxNotesRunes {
		t.Errorf("file notes over the cap: %d of %d runes, want one cut to the cap", len(over.FileNotes), utf8.RuneCountInString(strings.Join(over.FileNotes, "")))
	}
	if len(over.Notes) != 2 || over.Notes[0] != "own" || utf8.RuneCountInString(over.Notes[1]) != MaxNotesRunes-3 {
		t.Errorf("notes %d, want the own note whole and the next cut to the runes left", len(over.Notes))
	}
}

// xliffGroupNotesDoc has notes on the <file> header, on a group, on a nested
// group and on a sibling group, plus a note inside a header tool element that
// is no note for the translator.
const xliffGroupNotesDoc = `<?xml version="1.0" encoding="UTF-8"?>
<xliff version="1.2" xmlns="urn:oasis:names:tc:xliff:document:1.2">
  <file original="app" source-language="en" target-language="fr" datatype="plaintext">
    <header>
      <tool tool-id="t" tool-name="Tool"><note>Tool note, not for the translator</note></tool>
      <note>File-wide note</note>
    </header>
    <body>
      <group id="login" resname="login">
        <note>Sign-in screen</note>
        <trans-unit id="login.title">
          <source>Sign in</source>
          <note>Title</note>
        </trans-unit>
        <group id="login.buttons">
          <note>Buttons are short</note>
          <trans-unit id="login.ok">
            <source>Confirm</source>
          </trans-unit>
        </group>
        <trans-unit id="login.after">
          <source>After the inner group</source>
        </trans-unit>
      </group>
      <group id="settings">
        <note>Settings page</note>
        <trans-unit id="settings.title">
          <source>Settings</source>
        </trans-unit>
      </group>
      <trans-unit id="top">
        <source>Top level</source>
      </trans-unit>
    </body>
  </file>
  <file original="other" source-language="en" target-language="fr" datatype="plaintext">
    <body>
      <trans-unit id="other">
        <source>Other file</source>
      </trans-unit>
    </body>
  </file>
</xliff>`

func TestFileContext_XLIFFGroupAndHeaderNotes(t *testing.T) {
	segs, err := XLIFF{}.Parse([]byte(xliffGroupNotesDoc))
	assertContexts(t, contextsOf(t, segs, err), map[string]fileContext{
		"Sign in":               {stringID: "login.title", notes: []string{"Sign-in screen", "Title"}},
		"Confirm":               {stringID: "login.ok", notes: []string{"Sign-in screen", "Buttons are short"}},
		"After the inner group": {stringID: "login.after", notes: []string{"Sign-in screen"}},
		"Settings":              {stringID: "settings.title", notes: []string{"Settings page"}},
		"Top level":             {stringID: "top"},
		"Other file":            {stringID: "other"},
	})
	// The header's note is about the whole <file>: it is a file note of each
	// of its units, apart from their own notes, and of no other file's.
	fileNotes := map[string][]string{}
	for _, s := range segs {
		fileNotes[s.Text] = s.FileNotes
	}
	for _, text := range []string{"Sign in", "Confirm", "After the inner group", "Settings", "Top level"} {
		if !reflect.DeepEqual(fileNotes[text], []string{"File-wide note"}) {
			t.Errorf("%q: file notes %q, want the header's note", text, fileNotes[text])
		}
	}
	if fileNotes["Other file"] != nil {
		t.Errorf("the second file's unit has file notes %q", fileNotes["Other file"])
	}
}

// Inherited notes change only what Parse reports: each unit still spans its
// own bytes, so an export writes every target into its own unit and leaves
// the group and header notes as they are.
func TestXLIFFGroupNotes_ReconstructKeepsUnitsInPlace(t *testing.T) {
	out, err := XLIFF{}.Reconstruct([]byte(xliffGroupNotesDoc), map[string]string{
		"login.title": "Connexion",
		"login.ok":    "Confirmer",
		"top":         "Haut",
	})
	if err != nil {
		t.Fatalf("Reconstruct: %v", err)
	}
	want := strings.NewReplacer(
		"<source>Sign in</source>", "<source>Sign in</source><target>Connexion</target>",
		"<source>Confirm</source>", "<source>Confirm</source><target>Confirmer</target>",
		"<source>Top level</source>", "<source>Top level</source><target>Haut</target>",
	).Replace(xliffGroupNotesDoc)
	if string(out) != want {
		t.Errorf("export differs from the original outside the three targets:\n%s", out)
	}
}

// Parsers add notes through appendNotes, which stops at MaxNotes notes and
// at the bytes MaxNotesRunes can take, so a file whose notes reach many
// strings cannot grow the parse past the cap before ClipFileContext cuts it.
func TestAppendNotes_StopsAtTheCaps(t *testing.T) {
	var many []string
	for i := 0; i < MaxNotes+10; i++ {
		many = append(many, "n")
	}
	if got := appendNotes(nil, many...); len(got) != MaxNotes {
		t.Errorf("kept %d notes, want %d", len(got), MaxNotes)
	}
	big := strings.Repeat("é", MaxNotesRunes) // 2 bytes a rune
	got := appendNotes([]string{big, big}, "after")
	if len(got) != 2 {
		t.Errorf("notes over the byte cap took another: %d", len(got))
	}
	// A shared slice is never written through: appending to a clipped slice
	// copies it.
	shared := make([]string, 1, 4)
	shared[0] = "a"
	_ = appendNotes(shared[:1:1], "b")
	if shared[:2][1] != "" {
		t.Errorf("appendNotes wrote into the shared array")
	}
}

// ClipFileContext keeps at most MaxNotes file notes and MaxNotes notes.
func TestClipFileContext_CapsTheNoteCount(t *testing.T) {
	var file, own []string
	for i := 0; i < MaxNotes+3; i++ {
		file = append(file, "f")
		own = append(own, "o")
	}
	s := Segment{FileNotes: file, Notes: own}
	ClipFileContext(&s)
	if len(s.FileNotes) != MaxNotes || len(s.Notes) != MaxNotes {
		t.Errorf("file notes %d, notes %d; want %d each", len(s.FileNotes), len(s.Notes), MaxNotes)
	}
}

// A unit takes at most the cap of inherited notes while the file is read,
// so a header and groups full of notes cost each unit no more than the cap,
// and its own notes still fit.
func TestXLIFFParse_CapsInheritedNotesWhileReading(t *testing.T) {
	var b strings.Builder
	b.WriteString(`<xliff version="1.2" xmlns="urn:oasis:names:tc:xliff:document:1.2"><file original="a" source-language="en" target-language="fr" datatype="plaintext"><header>`)
	for i := 0; i < MaxNotes*3; i++ {
		b.WriteString(`<note>h</note>`)
	}
	b.WriteString(`</header><body><group id="g">`)
	for i := 0; i < MaxNotes*3; i++ {
		b.WriteString(`<note>g</note>`)
	}
	b.WriteString(`<trans-unit id="1"><source>One</source><note>own</note></trans-unit><trans-unit id="2"><source>Two</source></trans-unit></group></body></file></xliff>`)
	segs, err := XLIFF{}.Parse([]byte(b.String()))
	if err != nil {
		t.Fatal(err)
	}
	// Group notes take at most half the cap, so a unit's own notes fit.
	want := map[string]int{"One": MaxNotes/2 + 1, "Two": MaxNotes / 2}
	for _, s := range segs {
		if len(s.FileNotes) != MaxNotes || len(s.Notes) != want[s.Text] {
			t.Errorf("%q: %d file notes, %d notes; want %d and %d", s.Text, len(s.FileNotes), len(s.Notes), MaxNotes, want[s.Text])
		}
		if s.Text == "One" && s.Notes[len(s.Notes)-1] != "own" {
			t.Errorf("One: notes end with %q, want its own note", s.Notes[len(s.Notes)-1])
		}
	}
}

// Groups nested deeper than any real file are refused, as in every XML read.
func TestXLIFFParse_RefusesDeepNesting(t *testing.T) {
	deep := maxXMLDepth + 5
	doc := `<xliff version="1.2" xmlns="urn:oasis:names:tc:xliff:document:1.2"><file original="a" source-language="en" target-language="fr" datatype="plaintext"><body>` +
		strings.Repeat(`<group>`, deep) + `<trans-unit id="1"><source>One</source></trans-unit>` + strings.Repeat(`</group>`, deep) + `</body></file></xliff>`
	if _, err := (XLIFF{}).Parse([]byte(doc)); !errors.Is(err, ErrXMLTooDeep) {
		t.Errorf("err = %v, want ErrXMLTooDeep", err)
	}
}
