package parser

import (
	"bytes"
	"encoding/xml"
)

// SDLLineBreakTagIDs lists the header tag-defs of an SDLXLIFF that stand for
// a line-break tag: a placeholder named "lb", as SerializeBilingualSDLXLIFF
// names a tag with ctype="lb". A line break the translator typed in OpenLoc
// is a tag the source lacks, so only its tag-def says what it was. Only the
// first file's header is read, the one a generated SDLXLIFF has: the reading
// stops at the first <body>, so a large file is not read twice. A file that
// does not read as XML gives none.
func SDLLineBreakTagIDs(content []byte) map[string]bool {
	out := map[string]bool{}
	dec := xml.NewDecoder(bytes.NewReader(content))
	tagID := ""
	for {
		tok, err := dec.Token()
		if err != nil {
			return out
		}
		el, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		switch el.Name.Local {
		case "body":
			return out
		case "tag":
			tagID = xmlAttr(el, "id")
		case "ph":
			if tagID != "" && xmlAttr(el, "name") == "lb" {
				out[tagID] = true
			}
		}
	}
}
