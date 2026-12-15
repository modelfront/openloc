package parser

import "strings"

// reconstructXLIFF2 is XLIFF.ReconstructWithState for an XLIFF 2.x document.
// Each translated <segment> gets its <target> (added after </source> when it
// has none), and, with a state, its state attribute (setXLIFF2State) and
// its unit's approval marker (unitApproval); every other byte stays as it is.
func reconstructXLIFF2(original []byte, translations map[string]string, states map[string]SegmentState) ([]byte, error) {
	doc := string(original)
	var out strings.Builder
	last := 0
	marked := false
	err := walkXLIFF2Units(original, func(u xliff2Unit) {
		var approval unitApproval
		for _, s := range u.segs {
			if st, ok := states[s.key]; ok {
				if _, ok := translations[s.key]; ok {
					approval.add(st)
				}
			}
		}
		if approval != "" {
			if tagEnd := strings.IndexByte(doc[u.start:], '>'); tagEnd >= 0 {
				out.WriteString(doc[last:u.start])
				out.WriteString(approval.setOn(doc[u.start : u.start+tagEnd+1]))
				last, marked = u.start+tagEnd+1, true
			}
		}
		for _, s := range u.segs {
			translated, ok := translations[s.key]
			if !ok {
				continue
			}
			seg := setPlainTarget(doc[s.start:s.end], xliff2FromXLIFF12(xliffTargetFor(translated, s.parsedSeg)))
			if st, ok := states[s.key]; ok {
				seg = setXLIFF2State(seg, st)
			}
			out.WriteString(doc[last:s.start])
			out.WriteString(seg)
			last = s.end
		}
	})
	if err != nil {
		return nil, err
	}
	out.WriteString(doc[last:])
	if marked {
		return []byte(withOpenLocNamespace(out.String())), nil
	}
	return []byte(out.String()), nil
}

// setXLIFF2State writes a segment's confirmation into its state: a confirmed
// segment below translated becomes translated, and an unconfirmed one at
// translated or above becomes initial when the state may clear it. The
// subState goes with a state it no longer describes; reviewed and final stay.
func setXLIFF2State(seg string, st SegmentState) string {
	end := strings.IndexByte(seg, '>')
	if end < 0 {
		return seg
	}
	tag := seg[:end+1]
	cur, _ := tagAttr(tag, "state")
	confirmed := cur == "translated" || cur == "reviewed" || cur == "final"
	var state string
	switch {
	case st.Confirmed && !confirmed:
		state = "translated"
	case !st.Confirmed && st.MayClear && confirmed:
		state = "initial"
	default:
		return seg
	}
	tag = setTagAttr(removeTagAttr(tag, "subState"), "state", state)
	return tag + seg[end+1:]
}
