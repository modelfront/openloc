// Package segtarget holds the one rule for whether a stored translation has
// a target. active_text is NULL (no target), text, or '' for the target of a
// segment made only of inline tags, whose tags are in active_rich_text (the
// translations_empty_target_has_tags constraint keeps '' from meaning
// anything else). SQL spells the rule `active_text IS NOT NULL`; the editor's
// is hasTarget in web/src/lib/segment-status.ts.
package segtarget

// Has reports whether a translation with this active_text has a target.
func Has(activeText *string) bool {
	return activeText != nil
}
