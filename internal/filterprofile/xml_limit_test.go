package filterprofile

import (
	"errors"
	"strings"
	"testing"

	"openloc/internal/httputil"
	"openloc/internal/parser"
)

// An XML profile stores where the character limit is, trimmed and without a
// namespace prefix; without one it stores no limit.
func TestNormalized_XMLLimit(t *testing.T) {
	if got := normalized(FormatXML, Options{}).XML.Limit; !got.IsZero() {
		t.Errorf("no options: limit = %+v, want none", got)
	}
	in := parser.DefaultXMLOptions()
	in.Limit = parser.XMLLimit{Kind: " attribute ", Name: " ui:maxlen "}
	got := normalized(FormatXML, Options{XML: &in}).XML.Limit
	if want := (parser.XMLLimit{Kind: parser.XMLLimitAttribute, Name: "maxlen"}); got != want {
		t.Errorf("limit = %+v, want %+v", got, want)
	}
}

func TestValidate_XMLLimit(t *testing.T) {
	for _, l := range []parser.XMLLimit{
		{},
		{Kind: parser.XMLLimitAttribute, Name: "maxlen"},
		{Kind: parser.XMLLimitTag, Name: "max-length"},
	} {
		x := parser.DefaultXMLOptions()
		x.Limit = l
		if err := validate(Options{XML: &x}); err != nil {
			t.Errorf("limit %+v: %v, want no error", l, err)
		}
	}
	for _, tc := range []struct {
		name  string
		limit parser.XMLLimit
		want  string
	}{
		{"unknown kind", parser.XMLLimit{Kind: "xpath", Name: "maxlen"}, "in an attribute or in a tag"},
		{"name without kind", parser.XMLLimit{Name: "maxlen"}, `Choose whether the character limit "maxlen" is an attribute or a tag`},
		{"attribute without name", parser.XMLLimit{Kind: parser.XMLLimitAttribute}, "Name the attribute"},
		{"tag without name", parser.XMLLimit{Kind: parser.XMLLimitTag}, "Name the tag"},
		{"bad attribute name", parser.XMLLimit{Kind: parser.XMLLimitAttribute, Name: "max len"}, `"max len" is not an attribute name`},
		{"bad tag name", parser.XMLLimit{Kind: parser.XMLLimitTag, Name: "1max"}, `"1max" is not an element name`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			x := parser.DefaultXMLOptions()
			x.Limit = tc.limit
			err := validate(Options{XML: &x})
			var ce *httputil.ClientError
			if !errors.As(err, &ce) || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want a client error with %q", err, tc.want)
			}
		})
	}
}
