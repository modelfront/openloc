package parser

import (
	"errors"
	"fmt"
	"io"
)

// Errors of ReadOOXMLParts, for packages that read an OOXML file of their own.
var (
	ErrOOXMLEncrypted = errors.New("the file is password-protected or not a .docx/.xlsx/.pptx")
	ErrOOXMLTooLarge  = errors.New("the file unpacks to more than 256 MB")
	ErrOOXMLMalformed = errors.New("the file is damaged or not an Office file")
)

var ooxmlPartsErrors = ooxmlErrors{
	encrypted: ErrOOXMLEncrypted, tooLarge: ErrOOXMLTooLarge, malformed: ErrOOXMLMalformed,
	panicAction: "ooxml-parts-panic",
}

// ReadOOXMLParts opens content as an OOXML package with the shared zip checks
// (no OLE container, a readable zip, at most 256 MB unzipped in all) and
// returns the named parts it holds. A name the package lacks is absent from
// the map.
func ReadOOXMLParts(content []byte, names ...string) (map[string][]byte, error) {
	zr, err := openOOXMLZip(content, ooxmlPartsErrors)
	if err != nil {
		return nil, err
	}
	want := make(map[string]bool, len(names))
	for _, n := range names {
		want[n] = true
	}
	budget := newUnzipBudget(maxOOXMLUnzipped, ErrOOXMLTooLarge)
	out := make(map[string][]byte, len(names))
	for _, f := range zr.File {
		if !want[f.Name] {
			continue
		}
		if err := budget.reserve(f); err != nil {
			return nil, err
		}
		rc, err := f.Open()
		if err != nil {
			return nil, fmt.Errorf("%w: open %s: %v", ErrOOXMLMalformed, f.Name, err)
		}
		data, err := io.ReadAll(rc)
		closeErr := rc.Close()
		if err != nil {
			return nil, fmt.Errorf("%w: read %s: %v", ErrOOXMLMalformed, f.Name, err)
		}
		if closeErr != nil {
			return nil, fmt.Errorf("%w: read %s: %v", ErrOOXMLMalformed, f.Name, closeErr)
		}
		out[f.Name] = data
	}
	return out, nil
}
