package mcp

import "openloc/internal/parser"

// MaxAttachFiles caps one openloc_attach_uploaded_files call; the assistant
// panel takes the same number of files per message.
const MaxAttachFiles = 100

type AttachUploadedFilesIn struct {
	ProjectID int64          `json:"project_id" jsonschema:"the project to add the documents to"`
	Files     []AttachUpload `json:"files" jsonschema:"the attached files to add, 1 to 100, each upload_id once"`
	Analyze   bool           `json:"analyze,omitempty" jsonschema:"run the automatic analysis once the jobs exist"`
}

type AttachUpload struct {
	UploadRef
	XLSXLayout *parser.XLSXLayout `json:"xlsx_layout,omitempty" jsonschema:"for an .xlsx without language codes in row 1: the sheets to translate, each with whether row 1 is a header and the columns to translate (letters such as B; none for every text cell of the sheet) and optional target_columns ([{language, column}] with exactly one source column: each language is written into its own column and the source text stays) and an optional context_column (a letter whose cell is the context of its row's segments, never translated) and an optional limit_column (a letter whose cell is the most characters the translation of its row may have, a whole number above 0; never translated); without it every text cell of every visible sheet is translated"`
	XMLLimit   *parser.XMLLimit   `json:"xml_limit,omitempty" jsonschema:"for a generic .xml file: where it stores the most characters a translation may have, as {kind, name}: kind attribute (read on the element that holds the text, else on its nearest parent that has it) or tag (an element next to the text under the same parent; its content is the number and it is never translated), and the name of that attribute or tag; an empty kind and name reads no limit. A whole number above 0 is a limit, any other value is none, and an element with a limit stays one segment. Without it the file configuration decides"`
	FileConfigurationPick
}

type GetAttachBatchIn struct {
	BatchID int64 `json:"batch_id" jsonschema:"the batch_id openloc_attach_uploaded_files returned"`
}

// AttachBatchOut is a batch of attached files being added in the background,
// one row per upload in request order.
type AttachBatchOut struct {
	BatchID   int64 `json:"batch_id"`
	ProjectID int64 `json:"project_id"`
	// Status is queued, running, done or failed.
	Status string `json:"status"`
	// Draft is true when the project is a draft: the files are stored and
	// segmented, and their jobs are created when the project is published.
	Draft   bool                 `json:"draft"`
	Total   int                  `json:"total"`
	Added   int                  `json:"added"`
	Failed  int                  `json:"failed"`
	Pending int                  `json:"pending"`
	Files   []AttachBatchFileOut `json:"files"`
	Hint    string               `json:"hint,omitempty"`
}

type AttachBatchFileOut struct {
	UploadID string `json:"upload_id"`
	Filename string `json:"filename"`
	// Status is queued, running, added or failed.
	Status   string   `json:"status"`
	FileID   *int64   `json:"file_id,omitempty"`
	Warnings []string `json:"warnings"`
	Error    string   `json:"error,omitempty"`
}
