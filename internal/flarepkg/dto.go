package flarepkg

import "time"

// Package is a MadCap Flare project uploaded as one zip, as the API shows it.
type Package struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	SizeBytes int64  `json:"size_bytes"`
	// Language is the Flare project's language, as Flare writes it ("en-us");
	// "" when it names none.
	Language   string     `json:"language"`
	CreatedAt  time.Time  `json:"created_at"`
	ImportedAt *time.Time `json:"imported_at"`
	// FileCount is the number of files to translate.
	FileCount int `json:"file_count"`
	// TrackedChanges names the first 200 files to translate that have
	// tracked changes, by name.
	TrackedChanges []string `json:"tracked_changes"`
	// TrackedChangesCount is the number of files with tracked changes.
	TrackedChangesCount int `json:"tracked_changes_count"`
	// Import is the progress of the import; nil before Import, and once its
	// record is gone (30 days after it ended).
	Import *ImportProgress `json:"import"`
}

// ImportProgress counts the files the import added and could not add.
type ImportProgress struct {
	// Status is queued, running, done or failed.
	Status string `json:"status"`
	Added  int    `json:"added"`
	Failed int    `json:"failed"`
	Total  int    `json:"total"`
	// Failures are the files not added, with the reason; at most 200.
	Failures []ImportFailure `json:"failures"`
}

// ImportFailure is a file the import could not add.
type ImportFailure struct {
	Name  string `json:"name"`
	Error string `json:"error"`
}
