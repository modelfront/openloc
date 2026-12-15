package reviewdoc

import (
	"strings"

	"openloc/internal/inlinetag"
	"openloc/internal/parser"
)

// Reasons Match rejects a row.
const (
	RejectTags          = "tags"           // a tag is missing, extra, out of order or unknown
	RejectSourceChanged = "source_changed" // the source differs from the segment's (no key, or Document.SourceMustMatch)
	RejectUnknownRow    = "unknown_row"    // no key, and no segment at that number
	RejectDuplicate     = "duplicate"      // a second row for a segment
)

// Segment is one segment of the file as it is now. Number is the editor's
// segment number, which the file's # column shows. SourceRich and TargetRich
// are rich text, or the plain text when the side has no tags; Target is the
// stored plain target.
type Segment struct {
	Key        string
	Number     string
	SourceRich string
	Target     string
	TargetRich string
}

// Update is a row's target for the segment Key, as the re-import takes it:
// TargetRich is set when the segment has tags.
type Update struct {
	Key        string
	Target     string
	TargetRich string
}

// Note is a reviewer's comment on the segment Key; Author is empty for the
// Comment column, which names nobody.
type Note struct {
	Key    string
	Author string
	Text   string
}

// Reject is a row Match refused. Key is empty when the row matched no segment.
type Reject struct {
	Key    string
	Number string
	Reason string
}

// Result is what a review file asks of its segments.
type Result struct {
	Updates  []Update
	Notes    []Note
	Rejected []Reject
	// KeyMatched counts the rows matched by their key, SourceDiffers those
	// of them whose source reads as another text: keys are per-file
	// counters, so a file without its properties is told from another
	// file's by its sources.
	KeyMatched, SourceDiffers int
}

// Match pairs each row of doc with a segment of segs: by its key, else by its
// number when its source still reads as that segment's (an editor dropped
// the keys). With doc.SourceMustMatch a key-matched row's source must read as
// its segment's too. A row's target must
// keep the segment's tags. A target that reads as the stored one comes back
// as the stored text, so an untouched row is never a change.
func Match(doc *Document, segs []Segment) Result {
	byKey := make(map[string]int, len(segs))
	byNumber := make(map[string]int, len(segs))
	for i, s := range segs {
		byKey[s.Key] = i
		byNumber[s.Number] = i
	}
	var res Result
	seen := make(map[int]bool, len(doc.Rows))
	for _, row := range doc.Rows {
		idx, ok := byKey[row.Key]
		if row.Key != "" && ok {
			res.KeyMatched++
			if !sameSource(segs[idx], row) {
				res.SourceDiffers++
				if doc.SourceMustMatch {
					res.Rejected = append(res.Rejected, Reject{Key: segs[idx].Key, Number: segs[idx].Number, Reason: RejectSourceChanged})
					continue
				}
			}
		}
		if row.Key == "" || !ok {
			idx, ok = byNumber[row.Number]
			if !ok || row.Number == "" {
				res.Rejected = append(res.Rejected, Reject{Number: row.Number, Reason: RejectUnknownRow})
				continue
			}
			if !sameSource(segs[idx], row) {
				res.Rejected = append(res.Rejected, Reject{Number: row.Number, Reason: RejectSourceChanged})
				continue
			}
		}
		seg := segs[idx]
		if seen[idx] {
			res.Rejected = append(res.Rejected, Reject{Key: seg.Key, Number: seg.Number, Reason: RejectDuplicate})
			continue
		}
		seen[idx] = true
		res.Notes = append(res.Notes, rowNotes(seg.Key, row)...)

		upd, ok := targetUpdate(seg, row.Target)
		if !ok {
			res.Rejected = append(res.Rejected, Reject{Key: seg.Key, Number: seg.Number, Reason: RejectTags})
			continue
		}
		res.Updates = append(res.Updates, upd)
	}
	return res
}

// sameSource reports whether the row's source reads as the segment's.
func sameSource(seg Segment, row DocRow) bool {
	src := inlinetag.EncodeWith(inlinetag.NewTable(), seg.SourceRich)
	return normalizeSpace(src) == normalizeSpace(row.Source)
}

// targetUpdate turns a row's target into the segment's new target. ok is
// false when the target breaks the segment's tags.
func targetUpdate(seg Segment, target string) (Update, bool) {
	tbl := inlinetag.NewTable()
	source := inlinetag.EncodeWith(tbl, seg.SourceRich)
	current := inlinetag.EncodeWith(tbl, seg.TargetRich)
	if target == current {
		return Update{Key: seg.Key, Target: seg.Target, TargetRich: richOnly(seg.TargetRich, seg.Target)}, true
	}
	if tbl.Empty() {
		return Update{Key: seg.Key, Target: target}, true
	}
	if strings.TrimSpace(target) == "" {
		return Update{Key: seg.Key}, true
	}
	if !inlinetag.SameTags(source, target, tbl) {
		return Update{}, false
	}
	rich, unknown := inlinetag.Decode(target, tbl)
	if len(unknown) > 0 {
		return Update{}, false
	}
	return Update{Key: seg.Key, Target: parser.RichPlainText(rich), TargetRich: rich}, true
}

// richOnly is rich when it differs from the plain text, i.e. carries tags.
func richOnly(rich, plain string) string {
	if rich == plain {
		return ""
	}
	return rich
}

func rowNotes(key string, row DocRow) []Note {
	var out []Note
	if c := strings.TrimSpace(row.Comment); c != "" {
		out = append(out, Note{Key: key, Text: c})
	}
	for _, c := range row.FileComments {
		out = append(out, Note{Key: key, Author: c.Author, Text: c.Text})
	}
	return out
}

func normalizeSpace(s string) string {
	return strings.Join(strings.Fields(s), " ")
}
