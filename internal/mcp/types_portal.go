package mcp

import (
	"context"

	"openloc/internal/portal"
)

// portalTools are the translation portal's tools.
type portalTools interface {
	TranslateText(ctx context.Context, in TranslateTextIn) (portal.TextResult, error)
}

// TranslateTextIn is a text to translate on the spot.
type TranslateTextIn struct {
	Text    string   `json:"text" jsonschema:"the text to translate, at most 10,000 characters; line breaks are kept."`
	Source  string   `json:"source" jsonschema:"the source language; a portal setup whose template has a source language takes only that one."`
	Targets []string `json:"targets" jsonschema:"the target languages, at most 20; a portal setup whose template has target languages takes only those."`
	SetupID int64    `json:"setup_id,omitempty" jsonschema:"the portal setup to use; omit for the user's last choice, else the organization's default."`
}
