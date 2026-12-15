package pipeline

import "testing"

// An XLIFF `<x>` written as an open and a close tag, with nothing inside, is a
// placeholder like `<x/>`. A fuzzy TM hit with a plain target is much shorter
// than the source, which is the case that sends the run after it down the
// proportional fallback.
func TestTransferTags_EmptyPairedXIsAPlaceholder(t *testing.T) {
	const rich = `Open the <x id="1" ctype="x-xml-meta-ref" original_markup="&lt;meta-ref type=&quot;static&quot; name=&quot;ui.title&quot;&gt;"></x> window and add an entry to the <g id="2" ctype="bold">Review Alarms</g> list.`
	const plain = "Open the  window and add an entry to the Review Alarms list."
	const mt = "Fenster öffnen."

	got := TransferTags(rich, plain, mt)

	if !containsTag(got, `<x id="1" ctype="x-xml-meta-ref" original_markup="&lt;meta-ref type=&quot;static&quot; name=&quot;ui.title&quot;&gt;"></x>`) {
		t.Errorf("TransferTags = %q, want the x placeholder kept whole", got)
	}
	if !containsTag(got, `<g id="2" ctype="bold">`) || !containsTag(got, `</g>`) {
		t.Errorf("TransferTags = %q, want the g pair kept", got)
	}
	if stripInlineTags(got) != mt {
		t.Errorf("text = %q, want %q", stripInlineTags(got), mt)
	}
}

// Markup the parser does not know counts as text, so the runs can be longer
// than the plain source. The proportional fallback then points past the end of
// the target; it must stop at the end instead of slicing out of range.
func TestTransferTags_RunsLongerThanPlainSourceStayInBounds(t *testing.T) {
	const rich = `<unknown attr="a long attribute value that is not text">x</unknown> and <g id="1">y</g>`
	const plain = "x and y"
	const mt = "z"

	got := TransferTags(rich, plain, mt)

	if !containsTag(got, `<g id="1">`) || stripInlineTags(got) != mt {
		t.Errorf("TransferTags = %q, want the g pair around %q", got, mt)
	}
}
