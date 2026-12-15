package extsdk

// CapabilityCMS marks a content connector: the server lists the items of an
// external content system (a repository, a CMS), fetches the ones that are
// new or changed, translates them in a project, and pushes the translated
// files back. Scheduling, change detection, project creation and delivery
// state stay on the server; the extension only speaks the system's API.
//
// A connector exports list_items, fetch_item and push_translations, and
// may export check_key. It cannot also list qe or ape.
const CapabilityCMS = "cms_connector"

// Exported function names of a cms_connector.
const (
	FuncListItems        = "list_items"
	FuncFetchItem        = "fetch_item"
	FuncPushTranslations = "push_translations"
	// FuncHandleWebhook is reserved for push notifications from the content
	// system; the server does not call it yet.
	FuncHandleWebhook = "handle_webhook"
)

// Config field types.
const (
	ConfigString = "string" // one line of text
	ConfigText   = "text"   // several lines, e.g. one glob per line
	ConfigSelect = "select" // one of Options
	ConfigBool   = "bool"   // "true" or "false"
)

// ConfigField is one non-secret field the admin fills in on a connection
// (a repository name, a branch, a path pattern). Only a cms_connector may
// declare config fields. The values reach every call in Context.Config.
type ConfigField struct {
	// Key is a slug: lowercase letters, digits and underscores.
	Key      string `json:"key"`
	Label    string `json:"label"`
	Type     string `json:"type"`
	Required bool   `json:"required,omitempty"`
	Default  string `json:"default,omitempty"`
	// Help is a short hint shown under the field.
	Help    string         `json:"help,omitempty"`
	Options []ConfigOption `json:"options,omitempty"`
}

// ConfigOption is one choice of a select field.
type ConfigOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// Item is one translatable unit of the content system: a file in a
// repository, an entry in a CMS.
type Item struct {
	// ID is stable for the life of the item; the server keys change
	// detection on it.
	ID string `json:"id"`
	// Path is what users see, e.g. "locales/en/app.json".
	Path string `json:"path"`
	// Version changes whenever the item's content changes (a content hash,
	// a revision number). An item whose version is unchanged since the last
	// sync is not fetched again.
	Version string `json:"version"`
}

// ListItemsRequest is the input of list_items. The server pages through the
// items by passing back NextCursor until it is empty.
type ListItemsRequest struct {
	Context Context `json:"context"`
	Cursor  string  `json:"cursor,omitempty"`
}

// ListItemsResponse is one page of items.
type ListItemsResponse struct {
	Items      []Item `json:"items"`
	NextCursor string `json:"next_cursor,omitempty"`
}

// FetchItemRequest is the input of fetch_item: the content of one item at
// the version list_items returned.
type FetchItemRequest struct {
	Context Context `json:"context"`
	ID      string  `json:"id"`
	Version string  `json:"version"`
}

// FetchItemResponse is the item as a file. The server picks the file
// format from Filename's extension.
type FetchItemResponse struct {
	Filename string `json:"filename"`
	Content  []byte `json:"content"`
}

// PushTranslationsRequest is the input of push_translations: translated
// files of one project, for one target language. The server calls it once
// per finished job, so a project's languages arrive one call at a time.
type PushTranslationsRequest struct {
	Context Context      `json:"context"`
	Meta    PushMeta     `json:"meta"`
	Files   []TargetFile `json:"files"`
}

// PushMeta says which project the files come from. A connector that groups
// pushes (one branch or pull request per project) keys on ProjectID.
type PushMeta struct {
	ProjectID      string `json:"project_id"`
	ProjectName    string `json:"project_name"`
	ProjectURL     string `json:"project_url,omitempty"`
	ConnectionName string `json:"connection_name"`
}

// TargetFile is one translated file.
type TargetFile struct {
	// ItemID and SourcePath name the item the file was translated from.
	ItemID     string `json:"item_id"`
	SourcePath string `json:"source_path"`
	TargetLang string `json:"target_lang"`
	Content    []byte `json:"content"`
}

// PushTranslationsResponse says where the files went.
type PushTranslationsResponse struct {
	// Ref is the content system's name for the change (a branch, a commit).
	Ref string `json:"ref,omitempty"`
	// URL is a link users can open (a pull request, an entry).
	URL string `json:"url,omitempty"`
	// Refused are the files the content system refused for good (the item
	// was deleted, a text is over a field's limit), each with its reason.
	// The host fails only these and counts the call's other files as
	// delivered. A failure a retry can fix (a rate limit, the system down)
	// is an error of the whole call instead.
	Refused []RefusedFile `json:"refused,omitempty"`
}

// RefusedFile is one file of a push that the content system refused.
type RefusedFile struct {
	// ItemID is the TargetFile's ItemID.
	ItemID string `json:"item_id"`
	// Reason says why, in the content system's words.
	Reason string `json:"reason"`
}
