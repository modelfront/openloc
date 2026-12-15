package extension

import (
	"fmt"

	"openloc/pkg/extsdk"
)

// LevelError refuses an integration built with a newer SDK than this
// server's (extsdk.Level). Its message is safe to show.
type LevelError struct{ Needs int }

func (e *LevelError) Error() string {
	return fmt.Sprintf("This integration needs a newer OpenLoc (SDK level %d; this server has %d).", e.Needs, extsdk.Level)
}

// CanRunLevel reports whether this server runs a zip of SDK level level; 0
// is a manifest without one, level 1.
func CanRunLevel(level int) bool { return level <= extsdk.Level }

// CheckLevel is a *LevelError when this server cannot run a zip of SDK level
// level, else nil.
func CheckLevel(level int) error {
	if CanRunLevel(level) {
		return nil
	}
	return &LevelError{Needs: level}
}
