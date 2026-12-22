package parser

// IDMLOptions are an InDesign file's filter options.
type IDMLOptions struct {
	// ParentPages translates the stories placed only on parent (master)
	// pages; false leaves them in the source language. A story also placed
	// on a document page is always translated.
	ParentPages bool `json:"parent_pages"`
}

// DefaultIDMLOptions returns the built-in rules: parent pages are translated.
func DefaultIDMLOptions() IDMLOptions {
	return IDMLOptions{ParentPages: true}
}

// parentPages reports whether p reads the stories placed only on parent
// pages; nil options are the defaults.
func (p IDML) parentPages() bool {
	return p.Options == nil || p.Options.ParentPages
}
