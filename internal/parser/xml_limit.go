package parser

import (
	"encoding/json"
	"sort"
	"strings"
)

// The character limit of a generic XML file: where the file stores the most
// characters a translation may have. A limit value is read like an Excel
// limit cell (limitValue): a whole number above 0, and any other value is no
// limit for that element.

// The kinds of an XMLLimit.
const (
	// XMLLimitAttribute: an attribute on the element that holds the text,
	// else on its nearest parent that has it.
	XMLLimitAttribute = "attribute"
	// XMLLimitTag: an element next to the text under the same parent. Its
	// content is the number and it is never translated.
	XMLLimitTag = "tag"
)

// XMLLimit names the attribute or tag that holds the character limit. The
// zero value is no limit.
type XMLLimit struct {
	// Kind is XMLLimitAttribute or XMLLimitTag; empty for no limit.
	Kind string `json:"kind"`
	// Name is the attribute's or the element's name, without a namespace
	// prefix; empty for no limit.
	Name string `json:"name"`
}

// IsZero reports no limit.
func (l XMLLimit) IsZero() bool { return l.Kind == "" && l.Name == "" }

// Normalized trims the name and drops its namespace prefix: names are
// matched by their local part.
func (l XMLLimit) Normalized() XMLLimit {
	l.Kind = strings.TrimSpace(l.Kind)
	l.Name = strings.TrimSpace(l.Name)
	l.Name = l.Name[strings.LastIndex(l.Name, ":")+1:]
	return l
}

// FileXMLLimit decodes the uploader's answer stored on a file row; nil when
// there is none, so the file's filter profile decides.
func FileXMLLimit(raw []byte) (*XMLLimit, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var l XMLLimit
	if err := json.Unmarshal(raw, &l); err != nil {
		return nil, err
	}
	l = l.Normalized()
	return &l, nil
}

// WithLimit returns a copy of o (nil: the defaults) that reads the limit
// from l.
func (o *XMLOptions) WithLimit(l XMLLimit) *XMLOptions {
	out := DefaultXMLOptions()
	if o != nil {
		out = *o
	}
	out.Limit = l
	return &out
}

// limitFor returns the character limit of a segment container, 0 for none.
// text is the element whose content the segment is: the container, or the
// sole wrapper inside it.
func (r *xmlRules) limitFor(doc *xmlDoc, container, text *xmlNode) int {
	r = r.orDefault()
	switch {
	case r.limitAttr != "":
		// The nearest element that has the attribute decides, whatever its
		// value: an empty or bad one is no limit, not a parent's.
		for e := text; e != nil; e = e.parent {
			if v, ok := e.lookupAttr(r.limitAttr); ok {
				return limitValue(strings.TrimSpace(v))
			}
		}
	case r.limitTag != "":
		if tag := nearestSibling(container, r.limitTag); tag != nil {
			return limitValue(strings.TrimSpace(xmlPlainText(doc.src[tag.innerStart:tag.innerEnd])))
		}
	}
	return 0
}

// nearestSibling returns the sibling of n with the given name that follows n
// most closely, else the one that precedes it most closely; nil without one.
func nearestSibling(n *xmlNode, name string) *xmlNode {
	if n.parent == nil {
		return nil
	}
	// In document order, so a search finds the first one past n.
	named := n.parent.childrenNamed(name)
	i := sort.Search(len(named), func(i int) bool { return named[i].outerStart > n.outerStart })
	if i < len(named) {
		return named[i]
	}
	for i--; i >= 0; i-- {
		if named[i] != n {
			return named[i]
		}
	}
	return nil
}
