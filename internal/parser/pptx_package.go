package parser

import (
	"bytes"
	"fmt"
	"net/url"
	"path"
	"strings"
)

// pptxPackage is an opened .pptx: the zip of parts and the relationships
// between them. Part names follow OPC rules: they compare
// case-insensitively, and a relationship target is percent-decoded and
// resolved against the directory of the part that names it.
type pptxPackage struct {
	*xmlZip
	rels map[string][]pptxRel
	// relByID indexes each part's relationships by id.
	relByID map[string]map[string]pptxRel
	// relByType holds relatedOfType's answers, by part, type and strictness:
	// a crafted deck can name one slide, with thousands of relationships, many
	// times.
	relByType map[string][]string
}

// pptxRel is one relationship of a part. target is the entry name it
// resolves to, or "" for an external target.
type pptxRel struct {
	id     string
	typ    string
	target string
}

// Relationship types, matched by suffix so the transitional and the Strict
// OOXML namespaces both work.
const (
	pptxRelOfficeDocument = "/officeDocument"
	pptxRelSlide          = "/slide"
	pptxRelNotesSlide     = "/notesSlide"
	pptxRelDiagramData    = "/diagramData"
	pptxRelDiagramDrawing = "/diagramDrawing"
)

// openPPTX refuses legacy and encrypted files and opens the zip. A legacy
// .ppt and an encrypted .pptx are both OLE compound files; the stream names
// inside tell them apart.
func openPPTX(content []byte) (*pptxPackage, error) {
	if bytes.HasPrefix(content, cfbSignature) && cfbHasStream(content, "PowerPoint Document") {
		return nil, ErrPPTXLegacy
	}
	z, err := openXMLZip(content, pptxLimits, parsePPTXPart)
	if err != nil {
		return nil, err
	}
	return &pptxPackage{
		xmlZip:    z,
		rels:      map[string][]pptxRel{},
		relByID:   map[string]map[string]pptxRel{},
		relByType: map[string][]string{},
	}, nil
}

// A deck's XML is read into memory as a DOM, so two budgets bound it. The
// parts read (slides, notes, SmartArt, relationships) may unzip to
// maxPPTXUnzipped bytes in total; media is never read. And they may build
// maxPPTXElements DOM nodes: a small zip can unzip to millions of tiny
// elements within the byte budget. The heaviest real decks seen — drawn with
// vector shapes — use about 2,000 nodes per slide once shape geometry is
// skipped.
const (
	maxPPTXUnzipped = 64 << 20
	maxPPTXElements = 500_000
	// maxPPTXTagBytes caps one start tag. The longest seen in real decks is
	// about 1 KB; long alt text fits many times over.
	maxPPTXTagBytes = 64 << 10
	// maxPPTXAttrs caps the attributes the built nodes keep in total. Real
	// decks keep about one per node, so this matches the node budget's
	// headroom; tags just under maxPPTXTagBytes cannot add up past it.
	maxPPTXAttrs = 1_000_000
	// maxPPTXPartName caps a relationship's id and the part it names. Real
	// ones are under 100 bytes; each is hashed again whenever it is looked
	// up, and a deck can look one up for every slide.
	maxPPTXPartName = 1 << 10
)

// pptxSkip are elements whose content the parser never reads: shape
// geometry, fills and styles, which in a vector-drawn deck hold most of the
// elements.
var pptxSkip = map[string]bool{"spPr": true, "grpSpPr": true, "style": true, "blipFill": true}

var pptxLimits = xmlZipLimits{
	errs:     pptxErrors,
	name:     "pptx",
	unzipped: maxPPTXUnzipped,
	elements: maxPPTXElements,
	attrs:    maxPPTXAttrs,
	tagBytes: maxPPTXTagBytes,
	skip:     pptxSkip,
}

// parsePPTXPart parses one XML part. Tests replace it with a parser that
// panics, to prove every entry point recovers.
var parsePPTXPart = parseXMLDocWith

// relsOf returns the relationships of a part, in the order its .rels part
// lists them; "" names the package itself. A part without a .rels part has
// none.
func (p *pptxPackage) relsOf(part string) ([]pptxRel, error) {
	if rels, ok := p.rels[part]; ok {
		return rels, nil
	}
	relsPart := "_rels/.rels"
	if part != "" {
		relsPart = path.Join(path.Dir(part), "_rels", path.Base(part)+".rels")
	}
	var rels []pptxRel
	byID := map[string]pptxRel{}
	if f, ok := p.entry(relsPart); ok {
		d, err := p.doc(relsPart)
		if err != nil {
			return nil, err
		}
		for _, n := range d.root.children {
			if n.name != "Relationship" {
				continue
			}
			rel := pptxRel{id: n.attr("Id"), typ: n.attr("Type")}
			if n.attr("TargetMode") != "External" {
				rel.target = resolvePartName(part, n.attr("Target"))
			}
			if len(rel.id) > maxPPTXPartName || len(rel.target) > maxPPTXPartName {
				return nil, fmt.Errorf("%w: %s names a part or id over %d bytes", ErrPPTXMalformed, relsPart, maxPPTXPartName)
			}
			rels = append(rels, rel)
			if _, dup := byID[rel.id]; !dup {
				byID[rel.id] = rel
			}
		}
		// Nothing reads a .rels part again; drop its DOM.
		delete(p.docs, f.Name)
	}
	p.rels[part] = rels
	p.relByID[part] = byID
	return rels, nil
}

// resolvePartName resolves a relationship target against the part that
// names it.
func resolvePartName(source, target string) string {
	if t, err := url.PathUnescape(target); err == nil {
		target = t
	}
	if strings.HasPrefix(target, "/") {
		return path.Clean(target)[1:]
	}
	return strings.TrimPrefix(path.Join(path.Dir(source), target), "/")
}

// related returns the entry name of part's relationship with the given id,
// requiring the type suffix typ and an existing target.
func (p *pptxPackage) related(part, id, typ string) (string, error) {
	if _, err := p.relsOf(part); err != nil {
		return "", err
	}
	r, ok := p.relByID[part][id]
	if !ok || !strings.HasSuffix(r.typ, typ) || r.target == "" {
		return "", fmt.Errorf("%w: %s has no %s relationship %q", ErrPPTXMalformed, part, strings.TrimPrefix(typ, "/"), id)
	}
	f, ok := p.entry(r.target)
	if !ok {
		return "", fmt.Errorf("%w: %s points at missing part %s", ErrPPTXMalformed, part, r.target)
	}
	return f.Name, nil
}

// relatedByType returns the entry names of every relationship of part whose
// type ends in typ, in .rels order. A target that is missing is malformed.
// Callers only read the slice.
func (p *pptxPackage) relatedByType(part, typ string) ([]string, error) {
	return p.relatedOfType(part, typ, true)
}

// existingRelated is relatedByType for optional parts: a missing target is
// left out.
func (p *pptxPackage) existingRelated(part, typ string) ([]string, error) {
	return p.relatedOfType(part, typ, false)
}

func (p *pptxPackage) relatedOfType(part, typ string, strict bool) ([]string, error) {
	key := part + "\x00" + typ
	if !strict {
		key += "\x00optional"
	}
	if names, ok := p.relByType[key]; ok {
		return names, nil
	}
	rels, err := p.relsOf(part)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, r := range rels {
		if !strings.HasSuffix(r.typ, typ) || r.target == "" {
			continue
		}
		f, ok := p.entry(r.target)
		if !ok {
			if !strict {
				continue
			}
			return nil, fmt.Errorf("%w: %s points at missing part %s", ErrPPTXMalformed, part, r.target)
		}
		names = append(names, f.Name)
	}
	names = names[:len(names):len(names)]
	p.relByType[key] = names
	return names, nil
}

// slideParts returns the slide parts in the order PowerPoint shows them:
// the presentation's slide id list, not the part names.
func (p *pptxPackage) slideParts() ([]string, error) {
	docs, err := p.relatedByType("", pptxRelOfficeDocument)
	if err != nil {
		return nil, err
	}
	if len(docs) == 0 {
		return nil, fmt.Errorf("%w: no presentation part", ErrPPTXMalformed)
	}
	pres := docs[0]
	d, err := p.doc(pres)
	if err != nil {
		return nil, err
	}
	// A Word or Excel file renamed to .pptx has a main part too.
	if d.root.name != "presentation" {
		return nil, fmt.Errorf("%w: main part %s is not a presentation", ErrPPTXMalformed, pres)
	}
	var slides []string
	if lst := xmlChild(d.root, "sldIdLst"); lst != nil {
		for _, id := range lst.children {
			if id.name != "sldId" {
				continue
			}
			slide, err := p.related(pres, relAttr(id, "id"), pptxRelSlide)
			if err != nil {
				return nil, err
			}
			slides = append(slides, slide)
		}
	}
	// The walk never reads the presentation part again; drop its DOM.
	delete(p.docs, pres)
	return slides, nil
}
