package placeable

import (
	"context"
	"testing"
)

func TestAdapt(t *testing.T) {
	cases := []struct {
		name                       string
		matchSource, segmentSource string
		target, targetRich         string
		wantText, wantRich         string
		wantReplaced               int
	}{
		{name: "number",
			matchSource: "Order 5 boxes today.", segmentSource: "Order 12 boxes today.",
			target: "Bestellen Sie heute 5 Kartons.", wantText: "Bestellen Sie heute 12 Kartons.", wantReplaced: 1},
		{name: "url, code and variable together",
			matchSource:   "See https://example.com/a for XJ-500B, {name}.",
			segmentSource: "See https://example.com/b for XJ-700C, {user}.",
			target:        "Siehe https://example.com/a für XJ-500B, {name}.",
			wantText:      "Siehe https://example.com/b für XJ-700C, {user}.", wantReplaced: 3},
		{name: "placeables in a different order in the target",
			matchSource: "From 3 to 9", segmentSource: "From 4 to 8",
			target: "Bis 9 ab 3", wantText: "Bis 8 ab 4", wantReplaced: 2},
		{name: "rich target: text runs change, tags stay",
			matchSource: "Press F1 to open item 5", segmentSource: "Press F1 to open item 7",
			target:     "Drücken Sie F1, um Element 5 zu öffnen",
			targetRich: `Drücken Sie <g id="1">F1</g>, um Element 5 zu öffnen`,
			wantText:   "Drücken Sie F1, um Element 7 zu öffnen",
			wantRich:   `Drücken Sie <g id="1">F1</g>, um Element 7 zu öffnen`, wantReplaced: 1},
		{name: "same placeables: nothing to do",
			matchSource: "Order 5 boxes.", segmentSource: "Order 5 boxes.",
			target: "Bestellen Sie 5 Kartons.", wantText: "Bestellen Sie 5 Kartons."},
		{name: "a word differs too",
			matchSource: "Order 5 boxes.", segmentSource: "Order 6 crates.",
			target: "Bestellen Sie 5 Kartons.", wantText: "Bestellen Sie 5 Kartons."},
		{name: "a placeable more in the segment",
			matchSource: "Order 5 boxes.", segmentSource: "Order 5 boxes 6.",
			target: "Bestellen Sie 5 Kartons.", wantText: "Bestellen Sie 5 Kartons."},
		{name: "a placeable of another kind",
			matchSource: "Call {count} now", segmentSource: "Call 42 now",
			target: "Rufen Sie {count} an", wantText: "Rufen Sie {count} an"},
		{name: "old value not in the target",
			matchSource: "Pay 1,500.25 now", segmentSource: "Pay 2,700.50 now",
			target: "Zahlen Sie 1.500,25 jetzt", wantText: "Zahlen Sie 1.500,25 jetzt"},
		{name: "old value twice in the target",
			matchSource: "Page 5", segmentSource: "Page 6",
			target: "Seite 5 von 5", wantText: "Seite 5 von 5"},
		{name: "one value found, one twice: the found one is replaced",
			matchSource: "Page 5 of 9", segmentSource: "Page 6 of 8",
			target: "Seite 5 von 9, nicht 9", wantText: "Seite 6 von 9, nicht 9", wantReplaced: 1},
		{name: "one value found, one missing in the rich target's runs",
			matchSource: "Page 5 of 9", segmentSource: "Page 6 of 8",
			target: "Seite 5 von 9", targetRich: `Seite 5 von <ph id="1">9</ph>`,
			wantText: "Seite 6 von 9", wantRich: `Seite 6 von <ph id="1">9</ph>`, wantReplaced: 1},
		{name: "a longer number holding the old value is not it",
			matchSource: "Page 5", segmentSource: "Page 6",
			target: "Seite 5 (15)", wantText: "Seite 6 (15)", wantReplaced: 1},
		{name: "old value twice in the rich target only",
			matchSource: "Item 5", segmentSource: "Item 6",
			target: "Artikel 5", targetRich: `Artikel 5<ph id="1">5</ph> <g id="2">5</g>`,
			wantText: "Artikel 5", wantRich: `Artikel 5<ph id="1">5</ph> <g id="2">5</g>`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Adapt(context.Background(), c.matchSource, c.segmentSource, "en", c.target, c.targetRich, nil)
			if got.Text != c.wantText || got.RichText != c.wantRich || got.Replaced != c.wantReplaced {
				t.Errorf("Adapt = {%q, %q, %d}, want {%q, %q, %d}",
					got.Text, got.RichText, got.Replaced, c.wantText, c.wantRich, c.wantReplaced)
			}
		})
	}
}
