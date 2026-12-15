package reviewdoc

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strings"

	"openloc/internal/errtrack"
	"openloc/internal/logging"
	"openloc/internal/parser"
)

// ReadDOCX reads a Word review file. A file that is not a DOCX is
// ErrOOXMLMalformed or ErrOOXMLEncrypted (internal/parser); one with no table
// is ErrNotReviewFile. The file comes from outside OpenLoc, so a panic while
// reading it is logged, reported under ctx's request and returned as
// ErrOOXMLMalformed: an MCP tool call has no recover above it.
func ReadDOCX(ctx context.Context, content []byte) (doc *Document, err error) {
	defer func() {
		if rec := recover(); rec != nil {
			doc, err = nil, fmt.Errorf("%w: review file (panic: %v)", parser.ErrOOXMLMalformed, rec)
			logging.Error(ctx, err, "review file read panicked", "review-docx-read-panic")
			errtrack.CapturePanic(ctx, rec, "reviewdoc", "review-docx-read-panic")
		}
	}()
	parts, err := parser.ReadOOXMLParts(content, partDocument, partComments, partCustom, partCore)
	if err != nil {
		return nil, err
	}
	body, ok := parts[partDocument]
	if !ok {
		return nil, fmt.Errorf("%w: no word/document.xml", parser.ErrOOXMLMalformed)
	}
	doc = &Document{}
	anchors, err := readRows(body, doc)
	if err != nil {
		return nil, err
	}
	if c, ok := parts[partComments]; ok {
		comments, err := readComments(c)
		if err != nil {
			return nil, err
		}
		for id, row := range anchors {
			if c, ok := comments[id]; ok && row < len(doc.Rows) && strings.TrimSpace(c.Text) != "" {
				doc.Rows[row].FileComments = append(doc.Rows[row].FileComments, c)
			}
		}
	}
	if c, ok := parts[partCustom]; ok {
		doc.Meta, doc.HasMeta = readCustom(c)
	}
	if c, ok := parts[partCore]; ok {
		doc.LastModifiedBy = readCoreLastModifiedBy(c)
	}
	return doc, nil
}

func readRows(body []byte, doc *Document) (map[string]int, error) {
	r := &rowReader{doc: doc, cell: -1, anchors: map[string]int{}}
	dec := xml.NewDecoder(bytes.NewReader(body))
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("%w: document.xml: %v", parser.ErrOOXMLMalformed, err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if t.Name.Space == nsW {
				r.start(t)
			}
		case xml.EndElement:
			if t.Name.Space == nsW {
				r.end(t.Name.Local)
			}
		case xml.CharData:
			if r.inText {
				r.text(string(t))
			}
			if r.inHead {
				r.head.Write(t)
			}
		}
	}
	if !r.seenTbl {
		return nil, ErrNotReviewFile
	}
	return r.anchors, nil
}
