package placeable

import (
	"context"
	"testing"
)

func TestAdaptTerms(t *testing.T) {
	var terms Terms
	terms.Add(1, "printer", "Drucker", true)
	terms.Add(2, "scanner", "Scanner", true)
	terms.Add(3, "monitor", "Bildschirm", true)
	terms.Add(3, "display", "Anzeige", true) // a concept with two approved targets
	terms.Add(4, "laptop", "Notebook", true)
	terms.Add(4, "notebook", "Notebook", true) // a synonym of concept 4
	terms.Add(5, "router", "Router", false)    // not approved yet
	terms.Add(6, "mouse", "Maus", true)
	terms.Add(7, "mouse", "Mäuse", true) // a second concept for "mouse"
	terms.Add(8, "cable", "Kabel", true)
	terms.Add(9, "tray", "bac", true)
	terms.Add(10, "drawer", "tiroir", true)
	terms.Add(11, "windows", "Windows", true)
	terms.Add(12, "macos", "macOS", true)
	terms.Add(13, "r&d", "F&E", true)
	terms.Add(14, "qa", "QS", true)

	cases := []struct {
		name                       string
		matchSource, segmentSource string
		target, targetRich         string
		wantText, wantRich         string
		wantReplaced               int
	}{
		{name: "term swapped",
			matchSource: "Connect the printer first.", segmentSource: "Connect the scanner first.",
			target: "Schließen Sie zuerst den Drucker an.", wantText: "Schließen Sie zuerst den Scanner an.", wantReplaced: 1},
		{name: "term and number together",
			matchSource: "Connect 2 printers? No: connect the printer to port 1.", segmentSource: "Connect 2 printers? No: connect the scanner to port 3.",
			target: "Den Drucker an Port 1 anschließen.", wantText: "Den Scanner an Port 3 anschließen.", wantReplaced: 2},
		{name: "case of the target's first letter kept",
			matchSource: "Tray empty", segmentSource: "Drawer empty",
			target: "Bac vide", wantText: "Tiroir vide", wantReplaced: 1},
		{name: "a term stored with a capital keeps the new term's case",
			matchSource: "Install it on Windows today", segmentSource: "Install it on macOS today",
			target: "Heute auf Windows installieren", wantText: "Heute auf macOS installieren", wantReplaced: 1},
		{name: "a term with punctuation",
			matchSource: "Ask R&D first", segmentSource: "Ask QA first",
			target: "Zuerst F&E fragen", wantText: "Zuerst QS fragen", wantReplaced: 1},
		{name: "found ignoring case in the target",
			matchSource: "The printer is off", segmentSource: "The cable is off",
			target: "DRUCKER aus", wantText: "Kabel aus", wantReplaced: 1},
		{name: "old translation inflected in the target",
			matchSource: "Open the printer tray", segmentSource: "Open the scanner tray",
			target:     "Öffnen Sie das Fach des Druckers",
			targetRich: `Öffnen Sie <g id="1">das Fach</g> des Drucker`,
			wantText:   "Öffnen Sie das Fach des Druckers",
			wantRich:   `Öffnen Sie <g id="1">das Fach</g> des Drucker`},
		{name: "rich and plain both swapped",
			matchSource: "Open the printer", segmentSource: "Open the scanner",
			target: "Drucker öffnen", targetRich: `<g id="1">Drucker</g> öffnen`,
			wantText: "Scanner öffnen", wantRich: `<g id="1">Scanner</g> öffnen`, wantReplaced: 1},
		{name: "synonyms of one concept: nothing to swap",
			matchSource: "Close the laptop", segmentSource: "Close the notebook",
			target: "Notebook schließen", wantText: "Notebook schließen"},
		{name: "new term has two approved translations",
			matchSource: "Turn on the printer", segmentSource: "Turn on the monitor",
			target: "Drucker einschalten", wantText: "Drucker einschalten"},
		{name: "a number is fixed beside a term that cannot be",
			matchSource: "Turn on printer 2", segmentSource: "Turn on monitor 3",
			target: "Drucker 2 einschalten", wantText: "Drucker 3 einschalten", wantReplaced: 1},
		{name: "new term has no approved translation",
			matchSource: "Reset the printer", segmentSource: "Reset the router",
			target: "Drucker zurücksetzen", wantText: "Drucker zurücksetzen"},
		{name: "term names two concepts",
			matchSource: "Move the printer", segmentSource: "Move the mouse",
			target: "Drucker bewegen", wantText: "Drucker bewegen"},
		{name: "old translation not in the target",
			matchSource: "Clean the printer", segmentSource: "Clean the scanner",
			target: "Das Gerät reinigen", wantText: "Das Gerät reinigen"},
		{name: "old translation twice in the target",
			matchSource: "Clean the printer", segmentSource: "Clean the scanner",
			target: "Drucker reinigen, Drucker prüfen", wantText: "Drucker reinigen, Drucker prüfen"},
		{name: "old translation only inside a longer word",
			matchSource: "Clean the printer", segmentSource: "Clean the scanner",
			target: "Laserdrucker reinigen", wantText: "Laserdrucker reinigen"},
		{name: "a word that is no term differs too",
			matchSource: "Clean the printer", segmentSource: "Wipe the scanner",
			target: "Drucker reinigen", wantText: "Drucker reinigen"},
		{name: "a term against plain text",
			matchSource: "Clean the printer", segmentSource: "Clean the desk",
			target: "Drucker reinigen", wantText: "Drucker reinigen"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Adapt(context.Background(), c.matchSource, c.segmentSource, "en", c.target, c.targetRich, &terms)
			if got.Text != c.wantText || got.RichText != c.wantRich || got.Replaced != c.wantReplaced {
				t.Errorf("Adapt = {%q, %q, %d}, want {%q, %q, %d}",
					got.Text, got.RichText, got.Replaced, c.wantText, c.wantRich, c.wantReplaced)
			}
		})
	}
}

// Two swaps whose new value is the other's old value: each is found in the
// target as it was, not after the other swap ran.
func TestAdaptSwapsReadTheOriginalTarget(t *testing.T) {
	got := Adapt(context.Background(), "From 3 to 4", "From 4 to 8", "en", "ab 3 bis 4", `ab 3 <x id="1"/>bis 4`, nil)
	if got.Text != "ab 4 bis 8" || got.RichText != `ab 4 <x id="1"/>bis 8` || got.Replaced != 2 {
		t.Errorf("Adapt = %+v", got)
	}
}

// Japanese, Chinese and Thai put no space between words: their terms are
// whole words by the shared word segmenter, as in the editor and QA, in the
// sources and in the target alike.
func TestAdaptTermsInTextWithoutSpaces(t *testing.T) {
	var terms Terms
	terms.Add(1, "window", "ウィンドウ", true)
	terms.Add(2, "file", "ファイル", true)
	terms.Add(3, "ウィンドウ", "window", true)
	terms.Add(4, "ファイル", "file", true)
	terms.Add(5, "窓", "window", true)
	terms.Add(6, "扉", "door", true)
	terms.Add(7, "printer", "프린터", true)
	terms.Add(8, "scanner", "스캐너", true)
	terms.Add(9, "윈도우", "window", true)
	terms.Add(10, "파일", "file", true)

	cases := []struct {
		name                       string
		matchSource, segmentSource string
		target, wantText           string
		wantReplaced               int
	}{
		{name: "a Japanese target term swapped",
			matchSource: "Open the window", segmentSource: "Open the file",
			target: "ウィンドウを開く", wantText: "ファイルを開く", wantReplaced: 1},
		{name: "Japanese source terms found",
			matchSource: "新しいウィンドウを開く", segmentSource: "新しいファイルを開く",
			target: "Open a new window", wantText: "Open a new file", wantReplaced: 1},
		{name: "a term inside a longer Japanese word is no term",
			matchSource: "窓口に行く", segmentSource: "扉口に行く",
			target: "Go to the ticket window", wantText: "Go to the ticket window"},
		{name: "a Korean target term with a space after it is swapped",
			matchSource: "Turn on the printer", segmentSource: "Turn on the scanner",
			target: "프린터 켜기", wantText: "스캐너 켜기", wantReplaced: 1},
		// The particle after a Korean word depends on its last syllable
		// (프린터를, 스캐너를 but 파일을): swapping the word would leave a wrong
		// particle, so a target term with Hangul right after it is not found.
		{name: "a Korean target term with a particle is left as is",
			matchSource: "Turn on the printer", segmentSource: "Turn on the scanner",
			target: "프린터를 켜세요", wantText: "프린터를 켜세요"},
		{name: "a Korean target term inside a longer word is left as is",
			matchSource: "Turn on the printer", segmentSource: "Turn on the scanner",
			target: "프린터기 켜기", wantText: "프린터기 켜기"},
		{name: "a Korean source term with a space after it is swapped",
			matchSource: "윈도우 닫기", segmentSource: "파일 닫기",
			target: "Close the window", wantText: "Close the file", wantReplaced: 1},
		// Likewise in the source: Hangul right after a term may be a particle
		// or the rest of a longer word (윈도우창, a window pane), so the term
		// is not one to swap.
		{name: "a Korean source term inside a longer word is no term",
			matchSource: "윈도우창을 닫으세요", segmentSource: "파일창을 닫으세요",
			target: "Close the window", wantText: "Close the window"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Adapt(context.Background(), c.matchSource, c.segmentSource, "en", c.target, "", &terms)
			if got.Text != c.wantText || got.Replaced != c.wantReplaced {
				t.Errorf("Adapt = {%q, %d}, want {%q, %d}", got.Text, got.Replaced, c.wantText, c.wantReplaced)
			}
		})
	}
}

// Source terms are compared by the shared fold: two that fold to the same text
// (full-width ｇａｔｅ and gate) are one term, here naming two concepts, so it
// is left as the match has it.
func TestAdaptTermsFoldedTogether(t *testing.T) {
	var terms Terms
	terms.Add(1, "door", "Tür", true)
	terms.Add(2, "gate", "Tor", true)
	terms.Add(3, "ｇａｔｅ", "Pforte", true)
	got := Adapt(context.Background(), "Open the door", "Open the gate", "en", "Die Tür öffnen", "", &terms)
	if got.Text != "Die Tür öffnen" || got.Replaced != 0 {
		t.Errorf("Adapt = {%q, %d}, want the target unchanged", got.Text, got.Replaced)
	}
}

// A term added after a swap ran is found by the next one.
func TestAdaptTermsAddedLater(t *testing.T) {
	var terms Terms
	terms.Add(1, "printer", "Drucker", true)
	first := Adapt(context.Background(), "Clean the printer", "Clean the scanner", "en", "Drucker reinigen", "", &terms)
	if first.Replaced != 0 {
		t.Fatalf("before scanner is a term: Adapt = %+v, want the target unchanged", first)
	}
	terms.Add(2, "scanner", "Scanner", true)
	got := Adapt(context.Background(), "Clean the printer", "Clean the scanner", "en", "Drucker reinigen", "", &terms)
	if got.Text != "Scanner reinigen" || got.Replaced != 1 {
		t.Errorf("after Add: Adapt = {%q, %d}, want {%q, 1}", got.Text, got.Replaced, "Scanner reinigen")
	}
}

// A source term whose fold is not stable under a second fold (İ with a
// combining accent) is still found: each term is folded once.
func TestAdaptTermsFoldedOnce(t *testing.T) {
	var terms Terms
	terms.Add(1, "İ\u0301x", "eins", true)
	terms.Add(2, "zwei", "zwei", true)
	got := Adapt(context.Background(), "Take İ\u0301x now", "Take zwei now", "en", "Nimm eins jetzt", "", &terms)
	if got.Text != "Nimm zwei jetzt" || got.Replaced != 1 {
		t.Errorf("Adapt = {%q, %d}, want {%q, 1}", got.Text, got.Replaced, "Nimm zwei jetzt")
	}
}
