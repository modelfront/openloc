package parser

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"
)

// xmlZip is an opened zip of XML parts, shared by the formats that read one
// (PPTX, IDML): the entries, the parts parsed so far, and the budgets that
// bound them. Entry names compare case-insensitively.
type xmlZip struct {
	content []byte
	zr      *zip.Reader
	// files maps a lowercased entry name to its entry.
	files  map[string]*zip.File
	budget *unzipBudget
	docs   map[string]*xmlDoc
	// failed holds the error of each part that could not be read, so a
	// part named again is not charged and parsed again.
	failed map[string]error
	limits xmlZipLimits
	// nodesLeft and attrsLeft are how many DOM nodes the parts still to
	// read may build, and how many attributes those nodes may keep.
	nodesLeft int
	attrsLeft int
	// parse parses one part; tests swap it for one that panics.
	parse func([]byte, xmlParseOptions) (*xmlDoc, error)
}

// xmlZipLimits are one format's budgets and errors.
type xmlZipLimits struct {
	errs ooxmlErrors
	// name prefixes write errors, such as "pptx".
	name string
	// unzipped caps the declared unzipped size of the parts read; elements
	// and attrs cap the DOM they build; tagBytes caps one start tag.
	unzipped uint64
	elements int
	attrs    int
	tagBytes int
	// skip names the elements whose content parts are read without.
	skip map[string]bool
}

// openXMLZip opens content as a zip and indexes its entries. Duplicate names
// and entries whose local header is broken are refused: export copies every
// entry raw, so a broken one would fail every download later.
func openXMLZip(content []byte, lim xmlZipLimits, parse func([]byte, xmlParseOptions) (*xmlDoc, error)) (*xmlZip, error) {
	zr, err := openOOXMLZip(content, lim.errs)
	if err != nil {
		return nil, err
	}
	files := make(map[string]*zip.File, len(zr.File))
	for _, f := range zr.File {
		key := strings.ToLower(f.Name)
		if _, dup := files[key]; dup {
			return nil, fmt.Errorf("%w: duplicate part %s", lim.errs.malformed, f.Name)
		}
		if _, err := f.OpenRaw(); err != nil {
			return nil, fmt.Errorf("%w: part %s: %v", lim.errs.malformed, f.Name, err)
		}
		files[key] = f
	}
	return &xmlZip{
		content:   content,
		zr:        zr,
		files:     files,
		budget:    newUnzipBudget(lim.unzipped, lim.errs.tooLarge),
		docs:      map[string]*xmlDoc{},
		failed:    map[string]error{},
		limits:    lim,
		nodesLeft: lim.elements,
		attrsLeft: lim.attrs,
		parse:     parse,
	}, nil
}

// entry returns the zip entry for a part name, matched case-insensitively.
func (z *xmlZip) entry(name string) (*zip.File, bool) {
	f, ok := z.files[strings.ToLower(strings.TrimPrefix(name, "/"))]
	return f, ok
}

// doc reads and parses a part once; a part that fails fails again without
// being read. The part's declared size is taken from the budget before
// anything is decompressed.
func (z *xmlZip) doc(name string) (*xmlDoc, error) {
	f, ok := z.entry(name)
	if !ok {
		return nil, fmt.Errorf("%w: missing part %s", z.limits.errs.malformed, name)
	}
	if d, ok := z.docs[f.Name]; ok {
		return d, nil
	}
	if err, ok := z.failed[f.Name]; ok {
		return nil, err
	}
	d, err := z.load(f)
	if err != nil {
		z.failed[f.Name] = err
		return nil, err
	}
	z.docs[f.Name] = d
	return d, nil
}

// load reads and parses one part, charged to the budgets.
func (z *xmlZip) load(f *zip.File) (*xmlDoc, error) {
	lim := z.limits
	b, err := z.read(f)
	if err != nil {
		return nil, err
	}
	tooMany := fmt.Errorf("%w: more than %d elements or %d attributes", lim.errs.tooLarge, lim.elements, lim.attrs)
	if z.nodesLeft <= 0 || z.attrsLeft <= 0 {
		return nil, tooMany
	}
	if !startTagsWithin(b, lim.tagBytes) {
		return nil, fmt.Errorf("%w: part %s has a start tag over %d bytes", lim.errs.tooLarge, f.Name, lim.tagBytes)
	}
	d, err := z.parse(b, xmlParseOptions{skip: lim.skip, maxNodes: z.nodesLeft, maxAttrs: z.attrsLeft})
	if errors.Is(err, errTooManyElements) {
		return nil, tooMany
	}
	if err != nil {
		return nil, fmt.Errorf("%w: part %s: %v", lim.errs.malformed, f.Name, err)
	}
	z.nodesLeft -= d.nodes
	z.attrsLeft -= d.attrs
	return d, nil
}

// read returns an entry's bytes, charged to the unzip budget.
func (z *xmlZip) read(f *zip.File) ([]byte, error) {
	if err := z.budget.reserve(f); err != nil {
		return nil, err
	}
	rc, err := f.Open()
	if err != nil {
		return nil, fmt.Errorf("%w: part %s: %v", z.limits.errs.malformed, f.Name, err)
	}
	b, err := io.ReadAll(rc)
	rc.Close()
	if err != nil {
		return nil, fmt.Errorf("%w: part %s: %v", z.limits.errs.malformed, f.Name, err)
	}
	return b, nil
}

// drop forgets the DOM of a part nothing reads again.
func (z *xmlZip) drop(name string) {
	if f, ok := z.entry(name); ok {
		delete(z.docs, f.Name)
	}
}

// rewrite returns the package with the changed parts replaced. Every other
// entry is copied raw, so media is never decompressed and the bytes stay as
// they were; a stored (uncompressed) entry such as an IDML mimetype stays
// first and stored. With nothing changed the original comes back as it is.
func (z *xmlZip) rewrite(changed map[string][]byte) ([]byte, error) {
	if len(changed) == 0 {
		return z.content, nil
	}
	// Room for the original plus every changed part uncompressed, so the
	// buffer never grows: growing it copies the whole package, pictures too.
	size := len(z.content)
	for _, data := range changed {
		size += len(data)
	}
	var buf bytes.Buffer
	buf.Grow(size)
	w := zip.NewWriter(&buf)
	name := z.limits.name
	for _, f := range z.zr.File {
		data, ok := changed[f.Name]
		if !ok {
			if err := w.Copy(f); err != nil {
				return nil, fmt.Errorf("%w: copy %s: %v", z.limits.errs.malformed, f.Name, err)
			}
			continue
		}
		fw, err := w.CreateHeader(&zip.FileHeader{
			Name:          f.Name,
			Comment:       f.Comment,
			Method:        zip.Deflate,
			Modified:      f.Modified,
			ModifiedTime:  f.ModifiedTime,
			ModifiedDate:  f.ModifiedDate,
			ExternalAttrs: f.ExternalAttrs,
		})
		if err != nil {
			return nil, fmt.Errorf("%s: write %s: %w", name, f.Name, err)
		}
		if _, err := fw.Write(data); err != nil {
			return nil, fmt.Errorf("%s: write %s: %w", name, f.Name, err)
		}
	}
	if err := w.SetComment(z.zr.Comment); err != nil {
		return nil, fmt.Errorf("%s: zip comment: %w", name, err)
	}
	if err := w.Close(); err != nil {
		return nil, fmt.Errorf("%s: close zip: %w", name, err)
	}
	return buf.Bytes(), nil
}
