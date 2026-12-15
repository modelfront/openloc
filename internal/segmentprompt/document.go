package segmentprompt

import "fmt"

// What a prompt sends besides the segments it asks about: the rest of the
// document as read-only context, and how many TM matches each segment carries.
// Stored per prompt (ai_prompts.document_context, neighbor_count,
// tm_match_limit); the bounds below match the table's CHECK constraints.

// Document context modes.
const (
	// DocumentNone sends only the batch, each segment on its own.
	DocumentNone = "none"
	// DocumentNeighbors sends the segments just before and after the batch.
	DocumentNeighbors = "neighbors"
	// DocumentFile sends every segment of the file.
	DocumentFile = "file"
)

// DocumentModes is every mode, in the order the prompt editor lists them.
var DocumentModes = []string{DocumentNone, DocumentNeighbors, DocumentFile}

const (
	DefaultNeighborCount = 2
	MaxNeighborCount     = 10
	DefaultTMMatchLimit  = 1
	MaxTMMatchLimit      = 5
)

// Context is a prompt's document-context settings.
type Context struct {
	Mode          string `json:"document_context"`
	NeighborCount int    `json:"neighbor_count"`
	TMMatchLimit  int    `json:"tm_match_limit"`
}

// Normalize fills unset (zero) values with the defaults and rejects values out
// of range. The error message is safe to show the caller.
//
// Zero means "not given" rather than "invalid": every write path sends the
// whole prompt, and a client that predates these settings must still save.
func (c Context) Normalize() (Context, error) {
	if c.Mode == "" {
		c.Mode = DocumentNone
	}
	if !validMode(c.Mode) {
		return c, fmt.Errorf("document_context must be none, neighbors or file")
	}
	if c.NeighborCount == 0 {
		c.NeighborCount = DefaultNeighborCount
	}
	if c.NeighborCount < 1 || c.NeighborCount > MaxNeighborCount {
		return c, fmt.Errorf("neighbor_count must be between 1 and %d", MaxNeighborCount)
	}
	if c.TMMatchLimit == 0 {
		c.TMMatchLimit = DefaultTMMatchLimit
	}
	if c.TMMatchLimit < 1 || c.TMMatchLimit > MaxTMMatchLimit {
		return c, fmt.Errorf("tm_match_limit must be between 1 and %d", MaxTMMatchLimit)
	}
	return c, nil
}

func validMode(m string) bool {
	for _, known := range DocumentModes {
		if m == known {
			return true
		}
	}
	return false
}
