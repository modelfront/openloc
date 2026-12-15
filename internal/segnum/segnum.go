// Package segnum is the segment number the editor shows. The editor's own
// copy is segmentNumber in web/src/lib/editor-index.ts.
package segnum

import (
	"fmt"
	"regexp"
)

// Label is a row's segment number: the import number, and the piece of a
// split after a dot ("3", "3.1").
func Label(position, subPosition int32) string {
	if subPosition == 0 {
		return fmt.Sprint(position + 1)
	}
	return fmt.Sprintf("%d.%d", position+1, subPosition)
}

var label = regexp.MustCompile(`^[0-9]{1,9}(\.[0-9]{1,9})?$`)

// IsLabel reports whether s has the shape of a segment number.
func IsLabel(s string) bool {
	return label.MatchString(s)
}
