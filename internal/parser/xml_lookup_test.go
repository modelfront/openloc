package parser

import (
	"fmt"
	"strings"
	"testing"
)

// wideAndNarrow parses the same element twice: once with fewer children and
// attributes than xmlLookupMin, scanned, and once padded past it, indexed.
// Every lookup must answer the same on both.
func wideAndNarrow(t *testing.T, attrs, children string) (narrow, wide *xmlNode) {
	t.Helper()
	var padAttrs, padChildren strings.Builder
	for i := range xmlLookupMin {
		fmt.Fprintf(&padAttrs, ` pad%d="x"`, i)
		padChildren.WriteString(`<pad/>`)
	}
	parse := func(a, c string) *xmlNode {
		doc, err := parseXMLDoc([]byte(`<n xmlns:r="urn:r"` + a + `>` + c + `</n>`))
		if err != nil {
			t.Fatal(err)
		}
		return doc.root
	}
	return parse(attrs, children), parse(attrs+padAttrs.String(), padChildren.String()+children)
}

func TestXMLLookup_IndexAnswersAsTheScan(t *testing.T) {
	narrow, wide := wideAndNarrow(t,
		` id="plain" r:id="rel" r:id2="ns" id2="plain2" dup="first" dup="second"`,
		`<b n="1"/><a n="2"/><b n="3"/><c n="4"/><b n="5"/>`)
	if wide.lookup != nil || narrow.lookup != nil {
		t.Fatal("a node is indexed before its first lookup")
	}
	for _, n := range []*xmlNode{narrow, wide} {
		for name, want := range map[string]string{"id": "plain", "id2": "ns", "dup": "first", "missing": ""} {
			if got := n.attr(name); got != want {
				t.Errorf("%d children: attr(%q) = %q, want %q", len(n.children), name, got, want)
			}
		}
		if got := relAttr(n, "id"); got != "rel" {
			t.Errorf("%d children: relAttr(id) = %q, want the namespaced one", len(n.children), got)
		}
		if got := relAttr(n, "id2"); got != "ns" {
			t.Errorf("%d children: relAttr(id2) = %q", len(n.children), got)
		}
		if got := xmlChild(n, "b").attr("n"); got != "1" {
			t.Errorf("%d children: first b is %q, want 1", len(n.children), got)
		}
		for _, names := range [][]string{{"c", "a"}, {"a", "c"}} {
			if got := firstChildOf(n, names...).attr("n"); got != "2" {
				t.Errorf("%d children: first of %v is %q, want a, first in document order", len(n.children), names, got)
			}
		}
		bs := n.childrenNamed("b")
		if len(bs) != 3 || bs[0].attr("n") != "1" || bs[1].attr("n") != "3" || bs[2].attr("n") != "5" {
			t.Errorf("%d children: childrenNamed(b) = %d nodes, out of order", len(n.children), len(bs))
		}
		if xmlChild(n, "missing") != nil || firstChildOf(n, "missing") != nil || n.childrenNamed("missing") != nil {
			t.Errorf("%d children: a missing child is found", len(n.children))
		}
	}
	if wide.lookup == nil || wide.lookup.children == nil || wide.lookup.attrs == nil {
		t.Error("the wide node is not indexed")
	}
	if narrow.lookup != nil {
		t.Error("a narrow node is indexed")
	}
	// Two callers appending to what the index returned must not write into
	// each other's slices.
	mine := append(wide.childrenNamed("b"), &xmlNode{name: "mine"})
	_ = append(wide.childrenNamed("b"), &xmlNode{name: "theirs"})
	if got := mine[3].name; got != "mine" {
		t.Errorf("an append to childrenNamed's slice was overwritten by another: %q", got)
	}
}

func TestParseXMLDoc_SizeCountsTheSubtree(t *testing.T) {
	doc, err := parseXMLDoc([]byte(`<a><b><c/><d><e/></d></b><f/></a>`))
	if err != nil {
		t.Fatal(err)
	}
	b := xmlChild(doc.root, "b")
	for _, c := range []struct {
		n    *xmlNode
		want int
	}{{doc.root, 6}, {b, 4}, {xmlChild(b, "d"), 2}, {xmlChild(b, "c"), 1}} {
		if c.n.size != c.want {
			t.Errorf("<%s> size = %d, want %d", c.n.name, c.n.size, c.want)
		}
	}
}

// xmlUnescapeText decodes as xmlUnescape does, without the offset map: text
// with no entity comes back as it is, with no copy.
func TestXMLUnescapeText_DecodesWithoutOffsets(t *testing.T) {
	for _, raw := range []string{"plain", "a &amp; b &#233; &bogus; &", ""} {
		want, _ := xmlUnescape(raw)
		if got := xmlUnescapeText(raw); got != want {
			t.Errorf("xmlUnescapeText(%q) = %q, want %q", raw, got, want)
		}
	}
	plain := strings.Repeat("x", 1<<20)
	if n := testing.AllocsPerRun(5, func() { _ = xmlUnescapeText(plain) }); n != 0 {
		t.Errorf("decoding 1 MB of plain text allocates %v times, want none", n)
	}
}
