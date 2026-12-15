package parser

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
)

// ErrXLIFFMixedLanguages is an XLIFF whose <file> elements name different
// language pairs.
var ErrXLIFFMixedLanguages = errors.New("the files in this XLIFF have different languages")

// XLIFFTargetLanguage is the first `<file>` element's `target-language`
// (XLIFF 2: the root's `trgLang`), raw; "" when absent, which XLIFF 1.2
// allows. Normalize it (`langcode.Normalize`) before comparing.
func XLIFFTargetLanguage(content []byte) (string, error) {
	var tgt string
	err := walkXLIFFLanguages(content, func(_, t string) bool {
		tgt = t
		return false
	})
	return tgt, err
}

// XLIFFLanguages is the source and target language the XLIFF names, raw:
// every `<file>`'s `source-language` / `target-language` in XLIFF 1.2, the
// root's `srcLang` / `trgLang` in XLIFF 2. "" for one the file leaves out.
// Files naming different pairs are ErrXLIFFMixedLanguages.
func XLIFFLanguages(content []byte) (src, tgt string, err error) {
	first, mixed := true, false
	err = walkXLIFFLanguages(content, func(s, t string) bool {
		if first {
			src, tgt, first = s, t, false
			return true
		}
		mixed = s != src || t != tgt
		return !mixed
	})
	if err == nil && mixed {
		err = ErrXLIFFMixedLanguages
	}
	if err != nil {
		return "", "", err
	}
	return src, tgt, nil
}

// walkXLIFFLanguages calls visit with the language pair of each `<file>` (in
// XLIFF 2 once, with the root's) until visit returns false. It reads the
// whole document unless stopped, so broken XML anywhere is an error.
func walkXLIFFLanguages(content []byte, visit func(src, tgt string) bool) error {
	decoder := xml.NewDecoder(bytes.NewReader(content))
	decoder.Strict = false
	decoder.AutoClose = xml.HTMLAutoClose
	v2 := isXLIFF2(content)
	for {
		tok, err := decoder.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return fmt.Errorf("xml parse error: %w", err)
		}
		start, ok := tok.(xml.StartElement)
		switch {
		case !ok:
		case v2 && start.Name.Local == "xliff":
			visit(xmlAttr(start, "srcLang"), xmlAttr(start, "trgLang"))
			return nil
		case !v2 && start.Name.Local == "file":
			if !visit(xmlAttr(start, "source-language"), xmlAttr(start, "target-language")) {
				return nil
			}
		}
	}
}

// XLIFFOriginal is the first `<file>` element's `original`, the name of the
// document the XLIFF was made from; "" when absent (optional in XLIFF 2).
func XLIFFOriginal(content []byte) (string, error) {
	decoder := xml.NewDecoder(bytes.NewReader(content))
	decoder.Strict = false
	decoder.AutoClose = xml.HTMLAutoClose
	for {
		tok, err := decoder.Token()
		if err == io.EOF {
			return "", nil
		}
		if err != nil {
			return "", fmt.Errorf("xml parse error: %w", err)
		}
		if start, ok := tok.(xml.StartElement); ok && start.Name.Local == "file" {
			return xmlAttr(start, "original"), nil
		}
	}
}
