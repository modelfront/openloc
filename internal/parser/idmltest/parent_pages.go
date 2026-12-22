package idmltest

const normalStyle = "$ID/NormalParagraphStyle"

// ParentPagesDoc has a body story on the spread, a header placed on the
// spread and on its parent page, a note placed only on the parent page with
// a callout anchored in it, and a story placed nowhere. Read with parent
// pages its texts are ParentPagesAll; without them, ParentPagesSkipped.
func ParentPagesDoc() Doc {
	return Doc{
		Spreads:       []string{TextFrame("tf1", "u1", DefaultLayer, "") + TextFrame("tf2", "uh", DefaultLayer, "")},
		MasterSpreads: []string{TextFrame("tfm1", "uh", DefaultLayer, "") + TextFrame("tfm2", "um", DefaultLayer, "")},
		SpreadMasters: []string{"m1"},
		Stories: []Story{
			{Self: "u1", Body: PSR(normalStyle, CSR("", Content("Body text.")))},
			{Self: "uh", Body: PSR(normalStyle, CSR("", Content("Header")))},
			{Self: "um", Body: PSR(normalStyle, CSR("", Content("Designer note."), AnchoredFrame("af1", "ua")))},
			{Self: "ua", Body: PSR(normalStyle, CSR("", Content("Lorem ipsum.")))},
			{Self: "u9", Body: PSR(normalStyle, CSR("", Content("Unplaced")))},
		},
	}
}

// The texts of ParentPagesDoc in reading order, and the stories placed only
// on its parent page.
var (
	ParentPagesAll     = []string{"Body text.", "Header", "Designer note.", "Lorem ipsum.", "Unplaced"}
	ParentPagesSkipped = []string{"Body text.", "Header", "Unplaced"}
	ParentPagesOnly    = []string{"um", "ua"}
)
