package cms

import (
	"errors"
	"testing"

	"openloc/internal/extension"
	"openloc/pkg/extsdk"
)

// A refused key check that starts with one of the connector's field labels
// is that field's error, without the label; anything else stays on the
// token field, named after the connector.
func TestKeyRefusalNamesTheField(t *testing.T) {
	fields := []extsdk.ConfigField{
		{Key: "files", Label: "Files", Type: extsdk.ConfigText},
		{Key: "repository", Label: "Repository", Type: extsdk.ConfigString},
	}
	cases := []struct{ msg, field, want string }{
		{`Files, line 2: "x" is a FigJam board`, "config.files", `Line 2: "x" is a FigJam board.`},
		{"Files: add at least one Figma file link", "config.files", "Add at least one Figma file link."},
		{"Repository: not found.", "config.repository", "Not found."},
		{"Filesystem is full", "token", "Figma: Filesystem is full."},
		{"the token was refused", "token", "Figma: The token was refused."},
	}
	for _, c := range cases {
		var ie *InputError
		err := keyRefusal("Figma", fields, &extension.CallError{Msg: c.msg})
		if !errors.As(err, &ie) || ie.Field != c.field || ie.Msg != c.want {
			t.Errorf("%q → %v; want %s %q", c.msg, err, c.field, c.want)
		}
	}
}
