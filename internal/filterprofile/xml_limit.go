package filterprofile

import (
	"fmt"

	"openloc/internal/httputil"
	"openloc/internal/parser"
)

// ValidateXMLLimit checks where a generic XML file stores its character
// limit: nowhere (the zero value), or an attribute or a tag by name. l must
// be normalized (parser.XMLLimit.Normalized). A problem is a
// httputil.ClientError the user can fix.
func ValidateXMLLimit(l parser.XMLLimit) error {
	if l.IsZero() {
		return nil
	}
	switch l.Kind {
	case parser.XMLLimitAttribute, parser.XMLLimitTag:
	case "":
		return httputil.NewClientError(fmt.Sprintf("Choose whether the character limit %q is an attribute or a tag.", l.Name))
	default:
		return httputil.NewClientError("A character limit is stored in an attribute or in a tag.")
	}
	if l.Name == "" {
		return httputil.NewClientError(fmt.Sprintf("Name the %s that holds the character limit.", l.Kind))
	}
	kind := "attribute"
	if l.Kind == parser.XMLLimitTag {
		kind = "element"
	}
	return checkNames(kind, []string{l.Name})
}
