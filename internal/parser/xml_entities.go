package parser

import (
	"encoding/xml"
	"errors"
	"maps"
	"regexp"
	"strings"
)

// Limits on the entities a document may declare. Go's decoder never expands
// an entity inside another one, so the only cost is uses × length, which
// maxEntityExpansion caps.
const (
	maxDeclaredEntities = 64
	maxEntityValueBytes = 512
	maxEntityExpansion  = 1 << 20
)

// errXMLEntities is a document whose declared entities would expand to more
// than maxEntityExpansion bytes.
var errXMLEntities = errors.New("xml: declared entities expand too much")

// dtdEntityRe matches an internal general entity: a name, then a quoted
// value. Parameter entities (`<!ENTITY % …`) and external ones (`SYSTEM`,
// `PUBLIC`) do not match, so they are never declared and never loaded.
var dtdEntityRe = regexp.MustCompile(`<!ENTITY\s+([A-Za-z_][\w.\-]*)\s+(?:"([^"]*)"|'([^']*)')\s*>`)

// dtdEntityMap returns the HTML entities plus the ones the DOCTYPE directive
// d declares, for the decoder. A value holding markup or another entity is
// left out, as are values over maxEntityValueBytes and declarations past the
// first maxDeclaredEntities. src is the whole document, to count the uses.
func dtdEntityMap(d xml.Directive, src string) (map[string]string, error) {
	out := maps.Clone(xml.HTMLEntity)
	declared, expansion := 0, 0
	for _, m := range dtdEntityRe.FindAllStringSubmatch(string(d), -1) {
		if declared == maxDeclaredEntities {
			break
		}
		name, value := m[1], m[2]+m[3]
		if len(value) > maxEntityValueBytes || strings.ContainsAny(value, "&<") {
			continue
		}
		declared++
		out[name] = value
		expansion += strings.Count(src, "&"+name+";") * len(value)
		if expansion > maxEntityExpansion {
			return nil, errXMLEntities
		}
	}
	return out, nil
}
