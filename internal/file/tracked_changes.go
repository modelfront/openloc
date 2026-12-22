package file

import (
	"openloc/internal/httputil"
	"openloc/internal/parser"
)

// A MadCap Flare file can hold tracked changes. Its segments and its
// translated file come from the text with every change accepted (deleted
// text gone, inserted text kept), so a file with tracked changes is taken
// only when the uploader agrees to that.

// TrackedChangesAccept is the upload's `tracked_changes` value that reads a
// file's tracked changes as accepted.
const TrackedChangesAccept = "accept"

// ErrTrackedChanges refuses a Flare file with tracked changes the uploader
// did not agree to read as accepted.
var ErrTrackedChanges = httputil.NewClientError("This MadCap Flare file has tracked changes. Accept or reject them in Flare before you upload it, or upload it with tracked_changes=accept to read every change as accepted.")

// checkTrackedChanges refuses a Flare file with tracked changes unless accept.
func checkTrackedChanges(format string, content []byte, accept bool) error {
	if format == "flare" && !accept && parser.FlareHasTrackedChanges(content) {
		return ErrTrackedChanges
	}
	return nil
}

// BadTrackedChanges answers a `tracked_changes` value other than "accept".
const BadTrackedChanges = `tracked_changes must be "accept" when set`

// ParseTrackedChanges reads an upload's optional `tracked_changes` value:
// empty or "accept"; ok is false for any other value.
func ParseTrackedChanges(v string) (accept, ok bool) {
	switch v {
	case "":
		return false, true
	case TrackedChangesAccept:
		return true, true
	}
	return false, false
}

// markupInspection is what the upload dialog needs to know about an .htm,
// .html or Flare file before it uploads: the format it is read in, which
// decides the file configurations offered, and whether it has tracked
// changes, which asks the uploader what to do with them.
type markupInspection struct {
	Format         string `json:"format"`
	TrackedChanges bool   `json:"tracked_changes"`
}

func inspectMarkup(format string, content []byte) markupInspection {
	return markupInspection{Format: format, TrackedChanges: format == "flare" && parser.FlareHasTrackedChanges(content)}
}
