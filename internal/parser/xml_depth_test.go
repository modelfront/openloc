package parser

import (
	"errors"
	"strings"
	"testing"
)

// nestedXML is a root holding depth-1 nested <a> elements around one word,
// so the word's element sits depth levels deep.
func nestedXML(depth int) []byte {
	var b strings.Builder
	b.WriteString("<r>")
	b.WriteString(strings.Repeat("<a>", depth-1))
	b.WriteString("Hello world.")
	b.WriteString(strings.Repeat("</a>", depth-1))
	b.WriteString("</r>")
	return []byte(b.String())
}

func TestXMLParse_RefusesNestingDeeperThanLimit(t *testing.T) {
	_, err := XML{}.Parse(nestedXML(maxXMLDepth + 1))
	if !errors.Is(err, ErrXMLTooDeep) {
		t.Fatalf("Parse error = %v, want ErrXMLTooDeep", err)
	}
	msg, ok := ImportMessage(err)
	if !ok || !strings.Contains(msg, "nested too deeply") {
		t.Errorf("ImportMessage = %q, %v; want the nesting message", msg, ok)
	}
}

func TestXMLParse_AcceptsNestingAtLimit(t *testing.T) {
	segs, err := XML{}.Parse(nestedXML(maxXMLDepth))
	if err != nil {
		t.Fatalf("Parse at depth %d: %v", maxXMLDepth, err)
	}
	if len(segs) != 1 || segs[0].Text != "Hello world." {
		t.Fatalf("segments = %+v, want one segment %q", segs, "Hello world.")
	}
}

// A skipped element's descendants build no nodes, but they still count
// towards the depth: the limit is on the document, not on what is kept.
func TestParseXMLDocWith_CountsSkippedElementsTowardsDepth(t *testing.T) {
	src := "<r><s>" + strings.Repeat("<a>", maxXMLDepth) + strings.Repeat("</a>", maxXMLDepth) + "</s></r>"
	_, err := parseXMLDocWith([]byte(src), xmlParseOptions{skip: map[string]bool{"s": true}})
	if !errors.Is(err, ErrXMLTooDeep) {
		t.Fatalf("error = %v, want ErrXMLTooDeep", err)
	}
}

func TestXMLParse_RefusesMoreNodesThanTheCap(t *testing.T) {
	src := "<r>" + strings.Repeat("<a/>", maxXMLNodes) + "</r>"
	_, err := XML{}.Parse([]byte(src))
	if !errors.Is(err, errTooManyElements) {
		t.Fatalf("Parse error = %v, want errTooManyElements", err)
	}
	if msg, ok := ImportMessage(err); !ok || !strings.Contains(msg, "too many elements") {
		t.Errorf("ImportMessage = %q, %v; want the too-many-elements message", msg, ok)
	}
}
