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
		err := keyRefusal("Figma", fields, "", &extension.CallError{Msg: c.msg})
		if !errors.As(err, &ie) || ie.Field != c.field || ie.Msg != c.want {
			t.Errorf("%q → %v; want %s %q", c.msg, err, c.field, c.want)
		}
	}
}

// A missing token is asked for by the connector's own label for the field.
func TestTokenNoun(t *testing.T) {
	sf := extsdk.Manifest{Settings: []extsdk.Setting{{Key: extsdk.SettingToken, Label: "Consumer secret", Secret: true}}}
	if got := tokenNoun(sf); got != "consumer secret" {
		t.Errorf("tokenNoun = %q, want consumer secret", got)
	}
	if got := tokenNoun(extsdk.Manifest{}); got != "access token" {
		t.Errorf("tokenNoun with no label = %q, want access token", got)
	}
}
