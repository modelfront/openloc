package parser

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestLikelyLimitName(t *testing.T) {
	for name, wantRank := range map[string]int{
		"maxlength": 0, "maxLength": 0, "max-len": 0, "max_length": 0, "max-chars": 0, "MAXLEN": 0, "MaxLen": 0,
		"maxchars": 0, "maxwidth": 0, "max": 0, "ui:maxLen": 0, "XMLMaxLength": 0, "maxLen2": 0,
		"limit": 0, "charLimit": 0, "char_limit": 0, "charlimit": 0, "LIMIT": 0,
		"length": 1, "len": 1, "textlen": 1, "textLen": 1, "size": 1, "fieldSize": 1, "field.size": 1,
	} {
		rank, ok := likelyLimitName(name)
		if !ok || rank != wantRank {
			t.Errorf("likelyLimitName(%q) = %d, %v; want %d, true", name, rank, ok, wantRank)
		}
	}
	for _, name := range []string{
		"id", "index", "width", "count", "order", "priority", "chars", "",
		// A word of the name counts, not letters inside another word.
		"calendarId", "talentId", "filename", "resize", "lens", "climax", "unlimited", "sizes",
		"minlength", "min-size", "minLimit", "MinLen", "min_max",
	} {
		if _, ok := likelyLimitName(name); ok {
			t.Errorf("likelyLimitName(%q) = true, want false", name)
		}
	}
}

func scanCandidates(t *testing.T, src string, also ...XMLLimit) XMLLimitScan {
	t.Helper()
	scan, err := ScanXMLLimit([]byte(src), also...)
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	return scan
}

func attrCandidate(name string, count int, likely bool, samples ...string) XMLLimitCandidate {
	return XMLLimitCandidate{XMLLimit: XMLLimit{Kind: XMLLimitAttribute, Name: name}, Count: count, Samples: samples, Likely: likely}
}

func tagCandidate(name string, count int, likely bool, samples ...string) XMLLimitCandidate {
	return XMLLimitCandidate{XMLLimit: XMLLimit{Kind: XMLLimitTag, Name: name}, Count: count, Samples: samples, Likely: likely}
}

func TestScanXMLLimit_Attributes(t *testing.T) {
	scan := scanCandidates(t, `<strings version="2" xmlns:x="urn:5">
  <string id="1" maxlen="30" name="save">Save</string>
  <string id="2" maxlen="30" name="cancel">Cancel</string>
  <string id="3" maxlen="45" name="3">Close</string>
  <string id="4" maxlen="" name="open">Open</string>
</strings>`)
	want := []XMLLimitCandidate{
		attrCandidate("maxlen", 3, true, "30", "45"),
		attrCandidate("id", 4, false, "1", "2", "3"),
		attrCandidate("version", 1, false, "2"),
	}
	if !reflect.DeepEqual(scan.Candidates, want) {
		t.Errorf("candidates = %+v, want %+v", scan.Candidates, want)
	}
	if want := (&XMLLimit{Kind: XMLLimitAttribute, Name: "maxlen"}); !reflect.DeepEqual(scan.Suggested, want) {
		t.Errorf("suggested = %v, want %v", scan.Suggested, want)
	}
}

// A number attribute whose name does not suggest a limit is a candidate, and
// nothing is suggested: the upload does not ask.
func TestScanXMLLimit_NoLikelyName(t *testing.T) {
	scan := scanCandidates(t, `<strings><string id="1">Save</string><string id="2">Cancel</string></strings>`)
	if want := []XMLLimitCandidate{attrCandidate("id", 2, false, "1", "2")}; !reflect.DeepEqual(scan.Candidates, want) {
		t.Errorf("candidates = %+v, want %+v", scan.Candidates, want)
	}
	if scan.Suggested != nil {
		t.Errorf("suggested = %v, want none", scan.Suggested)
	}
}

func TestScanXMLLimit_NoNumbers(t *testing.T) {
	scan := scanCandidates(t, `<doc><p class="lead">Hello</p><p maxlen="none">World</p><p maxlen="0">Zero</p></doc>`)
	if len(scan.Candidates) != 0 || scan.Suggested != nil {
		t.Errorf("scan = %+v, want no candidates", scan)
	}
	if scan.Candidates == nil {
		t.Error("candidates must be an empty list, not null")
	}
}

func TestScanXMLLimit_Tags(t *testing.T) {
	scan := scanCandidates(t, `<strings>
  <string><value>Save</value><maxlen>30</maxlen><order>1</order></string>
  <string><maxlen> 8 </maxlen><value>Cancel</value><order>2</order></string>
  <string><value>Close the <b>window</b></value><maxlen><![CDATA[12]]></maxlen></string>
  <string><value>30</value></string>
  <count>4</count>
</strings>`)
	want := []XMLLimitCandidate{
		tagCandidate("maxlen", 3, true, "30", "8", "12"),
		tagCandidate("order", 2, false, "1", "2"),
		tagCandidate("count", 1, false, "4"),
	}
	if !reflect.DeepEqual(scan.Candidates, want) {
		t.Errorf("candidates = %+v, want %+v", scan.Candidates, want)
	}
	if want := (&XMLLimit{Kind: XMLLimitTag, Name: "maxlen"}); !reflect.DeepEqual(scan.Suggested, want) {
		t.Errorf("suggested = %v, want %v", scan.Suggested, want)
	}
}

// A number inside the text element, or alone under its parent, is not next
// to a text: it is no tag candidate.
func TestScanXMLLimit_TagNeedsASibling(t *testing.T) {
	scan := scanCandidates(t, `<doc><item><maxlen>30</maxlen></item><p>Up to <max>5</max></p></doc>`)
	if len(scan.Candidates) != 0 {
		t.Errorf("candidates = %+v, want none", scan.Candidates)
	}
}

// Mostly text: a name with numbers in under half of its values is not a
// candidate, with exactly half it is.
func TestScanXMLLimit_MostlyNumbers(t *testing.T) {
	half := scanCandidates(t, `<d><a size="5">x</a><a size="big">y</a></d>`)
	if want := []XMLLimitCandidate{attrCandidate("size", 1, true, "5")}; !reflect.DeepEqual(half.Candidates, want) {
		t.Errorf("half: candidates = %+v, want %+v", half.Candidates, want)
	}
	fewer := scanCandidates(t, `<d><a size="5">x</a><a size="big">y</a><a size="small">z</a></d>`)
	if len(fewer.Candidates) != 0 {
		t.Errorf("under half: candidates = %+v, want none", fewer.Candidates)
	}
}

// "max" and "limit" names come before "len" and "size" names, however often
// the others occur.
func TestScanXMLLimit_Order(t *testing.T) {
	scan := scanCandidates(t, `<d><a length="4" maxlength="9">Save</a><a length="6">Cancel</a><a length="5">Close</a></d>`)
	want := []XMLLimitCandidate{attrCandidate("maxlength", 1, true, "9"), attrCandidate("length", 3, true, "4", "6", "5")}
	if !reflect.DeepEqual(scan.Candidates, want) {
		t.Errorf("candidates = %+v, want %+v", scan.Candidates, want)
	}
	if scan.Suggested == nil || scan.Suggested.Name != "maxlength" {
		t.Errorf("suggested = %v, want maxlength", scan.Suggested)
	}
}

func TestScanXMLLimit_Has(t *testing.T) {
	src := `<strings><string chars="none">Save</string><string><value>Hi</value><cap>x</cap></string></strings>`
	attr := XMLLimit{Kind: XMLLimitAttribute, Name: "chars"}
	tag := XMLLimit{Kind: XMLLimitTag, Name: "cap"}
	missing := XMLLimit{Kind: XMLLimitAttribute, Name: "cap"}
	scan := scanCandidates(t, src, attr, tag, missing, XMLLimit{})
	if !scan.Has(attr) || !scan.Has(tag) {
		t.Errorf("Has: attr %v, tag %v; want both true", scan.Has(attr), scan.Has(tag))
	}
	if scan.Has(missing) {
		t.Error("an attribute named like a tag must not count as present")
	}
	if scan.Has(XMLLimit{}) {
		t.Error("no limit is never present")
	}
	if scanCandidates(t, src).Has(attr) {
		t.Error("Has answers only for the limits the scan was asked about")
	}
}

// The counts are bounded: names past the cap are left out, a name the caller
// asks about is still counted.
func TestScanXMLLimit_BoundedNames(t *testing.T) {
	var b strings.Builder
	b.WriteString("<d>")
	for i := range maxLimitNames + 50 {
		fmt.Fprintf(&b, `<a max%d="5">x</a>`, i)
	}
	b.WriteString(`<a maxlate="7">y</a></d>`)
	late := XMLLimit{Kind: XMLLimitAttribute, Name: "maxlate"}

	scan := scanCandidates(t, b.String())
	if len(scan.Candidates) != maxLimitCandidates {
		t.Errorf("candidates = %d, want the cap %d", len(scan.Candidates), maxLimitCandidates)
	}
	sc := &limitScanner{stats: map[XMLLimit]*limitStat{}, names: map[string]int{}, always: map[XMLLimit]bool{late: true}, present: map[XMLLimit]bool{}}
	for i := range maxLimitNames + 50 {
		sc.add(XMLLimitAttribute, fmt.Sprintf("max%d", i), "5")
	}
	sc.add(XMLLimitAttribute, "maxlate", "7")
	if len(sc.stats) != maxLimitNames+1 || sc.stats[late] == nil {
		t.Errorf("counted %d names (asked-about one present: %v), want %d with it", len(sc.stats), sc.stats[late] != nil, maxLimitNames+1)
	}
}

func TestScanXMLLimit_Errors(t *testing.T) {
	if _, err := ScanXMLLimit([]byte(`<a><b></a>`)); err == nil {
		t.Error("malformed XML must be an error")
	}
	deep := strings.Repeat("<a>", maxXMLDepth+1) + strings.Repeat("</a>", maxXMLDepth+1)
	if _, err := ScanXMLLimit([]byte(deep)); !errors.Is(err, ErrXMLTooDeep) {
		t.Errorf("deep document: err = %v, want ErrXMLTooDeep", err)
	}
	// A long text is a value that is not a number, and costs no memory.
	long := `<d><a><len>` + strings.Repeat("9", 5000) + `</len><v>x</v></a><a><len>5</len><v>y</v></a></d>`
	scan := scanCandidates(t, long)
	if want := []XMLLimitCandidate{tagCandidate("len", 1, true, "5")}; !reflect.DeepEqual(scan.Candidates, want) {
		t.Errorf("long text: candidates = %+v, want %+v", scan.Candidates, want)
	}
}
