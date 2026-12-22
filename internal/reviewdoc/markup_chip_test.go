package reviewdoc

import (
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

// markupTable is one segment whose tag shows as the code it protects: <br>.
func markupTable() (Table, []Segment) {
	const br = `<x id="1" ctype="x-pattern" original_markup="&lt;br&gt;"/>`
	seg := Segment{Key: "u1", Number: "1", SourceRich: "One" + br + "two", Target: "Einszwei", TargetRich: "Eins" + br + "zwei"}
	tbl, _ := sampleTable()
	tbl.Rows = []Row{{Number: seg.Number, Key: seg.Key, SourceRich: seg.SourceRich, TargetRich: seg.TargetRich, Status: StatusDraft}}
	return tbl, []Segment{seg}
}

// checkMarkupEdit matches a file whose reviewer changed "zwei" to "drei".
func checkMarkupEdit(t *testing.T, doc *Document, segs []Segment) {
	t.Helper()
	res := Match(doc, segs)
	want := strings.Replace(segs[0].TargetRich, "zwei", "drei", 1)
	if len(res.Rejected) != 0 || len(res.Updates) != 1 || res.Updates[0].TargetRich != want {
		t.Errorf("updates %+v, rejected %+v; want the edit with its tag: %q", res.Updates, res.Rejected, want)
	}
}

// checkMarkupRemoved matches a file whose reviewer removed the tag.
func checkMarkupRemoved(t *testing.T, doc *Document, segs []Segment) {
	t.Helper()
	res := Match(doc, segs)
	if len(res.Updates) != 0 || len(res.Rejected) != 1 || res.Rejected[0].Reason != RejectTags {
		t.Errorf("updates %+v, rejected %+v; want the row refused for its tags", res.Updates, res.Rejected)
	}
}

// An edit next to a protected <br> comes back with the tag; a row that lost
// the tag is refused.
func TestMatch_TagShownAsMarkup(t *testing.T) {
	tbl, segs := markupTable()
	t.Run("word", func(t *testing.T) {
		edit := func(old, replacement string) *Document {
			return mustRead(t, rewrite(t, mustWrite(t, tbl), map[string]func(string) *string{
				"word/document.xml": func(s string) *string {
					i := strings.LastIndex(s, old)
					if i < 0 {
						t.Fatalf("%q is not in the document", old)
					}
					return strp(s[:i] + replacement + s[i+len(old):])
				},
			}))
		}
		checkMarkupEdit(t, edit("zwei", "drei"), segs)
		checkMarkupRemoved(t, edit("&lt;br&gt;", ""), segs)
	})
	t.Run("excel", func(t *testing.T) {
		edit := func(target string) *Document {
			return mustReadXLSX(t, editXLSX(t, mustWriteXLSX(t, tbl), func(f *excelize.File) {
				must(t, f.SetCellStr(sheetReview, "C2", target))
			}))
		}
		checkMarkupEdit(t, edit("Eins<br>drei"), segs)
		checkMarkupRemoved(t, edit("Eins drei"), segs)
	})
}
