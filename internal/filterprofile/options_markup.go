package filterprofile

import (
	"fmt"
	"slices"
	"strings"
	"unicode"

	"openloc/internal/httputil"
	"openloc/internal/parser"
)

func validateHTML(h *parser.HTMLOptions) error {
	if h == nil {
		return nil
	}
	if len(h.Attributes) > maxNames {
		return httputil.NewClientError(fmt.Sprintf("A file configuration can name at most %d elements.", maxNames))
	}
	for elem, attrs := range h.Attributes {
		if err := checkNames("element", []string{elem}); err != nil {
			return err
		}
		if err := checkNames("attribute", attrs); err != nil {
			return err
		}
	}
	if err := h.Validate(); err != nil {
		return httputil.NewClientError("Only text attributes can be translated: alt, title, placeholder, abbr, label, summary, aria-label and other text aria-* attributes, and value on an input. Attributes of meta, link, base, html and head cannot.")
	}
	return nil
}

func validateXML(x *parser.XMLOptions) error {
	if x == nil {
		return nil
	}
	for kind, names := range map[string][]string{
		"element":   slices.Concat(x.InlineElements, x.RefElements, x.SkipElements),
		"attribute": x.RefAttributes,
	} {
		if err := checkNames(kind, names); err != nil {
			return err
		}
	}
	if err := validateXMLAttributes(x.Attributes); err != nil {
		return err
	}
	if err := ValidateXMLLimit(x.Limit); err != nil {
		return err
	}
	return validateMarks(x.NoTranslate)
}

// validateXMLAttributes checks the translated attributes of an XML profile:
// names without a prefix, since the parser matches local names, and no
// attribute that is never text.
func validateXMLAttributes(attributes map[string][]string) error {
	if len(attributes) > maxNames {
		return httputil.NewClientError(fmt.Sprintf("A file configuration can name at most %d elements.", maxNames))
	}
	for elem, attrs := range attributes {
		if elem != parser.XMLAnyElement {
			if err := checkNames("element", []string{elem}); err != nil {
				return err
			}
		}
		if err := checkNames("attribute", attrs); err != nil {
			return err
		}
		for _, name := range append([]string{elem}, attrs...) {
			if i := strings.LastIndexByte(name, ':'); i >= 0 {
				return httputil.NewClientError(fmt.Sprintf("%q has a prefix. Write the name without it: %q.", name, name[i+1:]))
			}
		}
		for _, a := range attrs {
			if parser.XMLNeverTextAttribute(a) {
				return httputil.NewClientError(fmt.Sprintf("The attribute %q cannot be translated: identifiers, links, languages, styles and scripts are never text.", a))
			}
		}
	}
	return nil
}

func validateSVG(v *parser.SVGOptions) error {
	if v == nil {
		return nil
	}
	if err := checkNames("element", v.SkipElements); err != nil {
		return err
	}
	for _, n := range v.SkipElements {
		if slices.Contains(parser.SVGInlineElements, n) {
			return httputil.NewClientError(fmt.Sprintf("%s is a line or a link inside a text: it cannot be skipped. Skip the text or the group around it.", n))
		}
	}
	return validateMarks(v.NoTranslate)
}

// validateMarks checks do-not-translate markers: a valid attribute name and
// a value.
func validateMarks(marks []parser.XMLAttrValue) error {
	if len(marks) > maxNames {
		return httputil.NewClientError(fmt.Sprintf("A file configuration can list at most %d do-not-translate markers.", maxNames))
	}
	for _, m := range marks {
		if err := checkNames("attribute", []string{m.Name}); err != nil {
			return err
		}
		// An empty value matches every element without the attribute.
		if m.Value == "" {
			return httputil.NewClientError(fmt.Sprintf("The do-not-translate marker %q needs a value, such as %s=no.", m.Name, m.Name))
		}
		if len(m.Value) > maxNameLen {
			return httputil.NewClientError(fmt.Sprintf("A do-not-translate value can be at most %d characters.", maxNameLen))
		}
	}
	return nil
}

// checkNames refuses a list longer than maxNames or a name that is not an
// XML-style name (letters, digits, '-', '_', '.', ':'; not starting with a
// digit, '-' or '.').
func checkNames(kind string, names []string) error {
	if len(names) > maxNames {
		return httputil.NewClientError(fmt.Sprintf("A file configuration can list at most %d %s names.", maxNames, kind))
	}
	for _, n := range names {
		if !validName(n) {
			return httputil.NewClientError(fmt.Sprintf("%q is not an %s name.", n, kind))
		}
	}
	return nil
}

func validName(n string) bool {
	if n == "" || len(n) > maxNameLen {
		return false
	}
	for i, r := range n {
		switch {
		case unicode.IsLetter(r) || r == '_' || r == ':':
		case i > 0 && (unicode.IsDigit(r) || r == '-' || r == '.'):
		default:
			return false
		}
	}
	return true
}
