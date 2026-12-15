package parser

import "strings"

// A rebuilt client XLIFF (SDLXLIFF, XLIFF 2) records a confirmation in the
// file's own terms, which do not say who confirmed it. The export adds
// OpenLoc's openloc:approval marker to the unit, as its own bilingual XLIFF
// does, so a file brought back keeps automatic and assistant approvals out of
// a translation memory. XLIFF allows attributes of other namespaces on
// <trans-unit> and <unit>, not on a segment, so a unit with several segments
// carries the most cautious of their approvals.

// approvalRank orders approvals from the most cautious: an automatic
// approval, then the assistant's, then a person's.
var approvalRank = map[string]int{xliffApprovalAuto: 1, xliffApprovalAssistant: 2, xliffApprovalHuman: 3}

// CautiousApproval is the more cautious of two openloc:approval values; ""
// counts as none.
func CautiousApproval(a, b string) string {
	if a == "" || (b != "" && approvalRank[b] < approvalRank[a]) {
		return b
	}
	return a
}

// unitApproval is the marker a unit gets from the states written into it:
// the most cautious approval of its confirmed segments, "" when none is.
type unitApproval string

func (u *unitApproval) add(st SegmentState) {
	if st.Confirmed {
		*u = unitApproval(CautiousApproval(string(*u), st.Approval))
	}
}

// setOn writes the marker on the unit start tag at the head of unit.
func (u unitApproval) setOn(unit string) string {
	end := strings.IndexByte(unit, '>')
	if u == "" || end < 0 {
		return unit
	}
	return setTagAttr(unit[:end+1], "openloc:approval", string(u)) + unit[end+1:]
}

// withOpenLocNamespace declares the openloc prefix on the root <xliff> when
// the document does not yet.
func withOpenLocNamespace(doc string) string {
	loc := xliffRootTag.FindStringIndex(doc)
	if loc == nil || strings.Contains(doc[loc[0]:loc[1]], "xmlns:openloc") {
		return doc
	}
	return doc[:loc[0]] + setTagAttr(doc[loc[0]:loc[1]], "xmlns:openloc", xliffExtNamespace) + doc[loc[1]:]
}
