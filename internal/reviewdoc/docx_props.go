package reviewdoc

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"openloc/internal/parser"
)

// readComments returns word/comments.xml's comments by id, each paragraph a
// line, tracked deletions left out.
func readComments(data []byte) (map[string]Comment, error) {
	out := map[string]Comment{}
	dec := xml.NewDecoder(bytes.NewReader(data))
	var (
		id     string
		cur    *Comment
		text   strings.Builder
		paras  int
		skip   int
		inText bool
	)
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			return out, nil
		}
		if err != nil {
			return nil, fmt.Errorf("%w: comments.xml: %v", parser.ErrOOXMLMalformed, err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if t.Name.Space != nsW {
				continue
			}
			switch t.Name.Local {
			case "comment":
				id = attr(t, "id")
				cur = &Comment{Author: attr(t, "author")}
				if d, err := time.Parse(time.RFC3339, attr(t, "date")); err == nil {
					cur.Date = d
				}
				text.Reset()
				paras = 0
			case "p":
				if cur != nil && paras > 0 {
					text.WriteByte('\n')
				}
				paras++
			case "del", "moveFrom":
				skip++
			case "t":
				inText = cur != nil && skip == 0
			case "tab":
				if cur != nil && skip == 0 {
					text.WriteByte('\t')
				}
			case "br", "cr":
				if cur != nil && skip == 0 {
					text.WriteByte('\n')
				}
			case "noBreakHyphen":
				if cur != nil && skip == 0 {
					text.WriteString("\u2011")
				}
			case "softHyphen":
				if cur != nil && skip == 0 {
					text.WriteString("\u00ad")
				}
			}
		case xml.EndElement:
			if t.Name.Space != nsW {
				continue
			}
			switch t.Name.Local {
			case "comment":
				if cur != nil {
					cur.Text = strings.TrimSpace(text.String())
					out[id] = *cur
				}
				cur = nil
			case "del", "moveFrom":
				skip--
			case "t":
				inText = false
			}
		case xml.CharData:
			if inText {
				text.Write(t)
			}
		}
	}
}

// customProps is docProps/custom.xml.
type customProps struct {
	Props []struct {
		Name  string `xml:"name,attr"`
		Value string `xml:"lpwstr"`
	} `xml:"property"`
}

// readCustom reads the file's own properties. ok is false when they are
// missing or name no file.
func readCustom(data []byte) (Meta, bool) {
	var cp customProps
	if err := xml.Unmarshal(data, &cp); err != nil {
		return Meta{}, false
	}
	var m Meta
	for _, p := range cp.Props {
		m.setProp(p.Name, p.Value)
	}
	return m, m.FileID != 0
}

// readCoreLastModifiedBy returns cp:lastModifiedBy of docProps/core.xml.
func readCoreLastModifiedBy(data []byte) string {
	var core struct {
		LastModifiedBy string `xml:"lastModifiedBy"`
	}
	if err := xml.Unmarshal(data, &core); err != nil {
		return ""
	}
	return strings.TrimSpace(core.LastModifiedBy)
}
