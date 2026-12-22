package parser

import (
	"bytes"
	"fmt"
	"path"
	"strings"
)

// idmlMimeType is the content of the package's mimetype entry; it tells an
// IDML package from any other zip.
const idmlMimeType = "application/vnd.adobe.indesign-idml-package"

// An IDML package is read into memory as a DOM, like a deck, with a deck's
// budgets: a small zip of short paragraphs builds about 650 MB of heap per
// million elements, and two uploads may parse at once on a 2 GB server. A
// long book's stories use about 5 elements per paragraph, so 500,000 holds
// some 100,000 paragraphs; spread geometry sits in Properties elements,
// whose content is never read.
const (
	maxIDMLUnzipped = maxPPTXUnzipped
	maxIDMLElements = maxPPTXElements
	maxIDMLAttrs    = maxPPTXAttrs
	maxIDMLTagBytes = maxPPTXTagBytes
)

var idmlLimits = xmlZipLimits{
	errs:     idmlErrors,
	name:     "idml",
	unzipped: maxIDMLUnzipped,
	elements: maxIDMLElements,
	attrs:    maxIDMLAttrs,
	tagBytes: maxIDMLTagBytes,
	skip:     map[string]bool{"Properties": true},
}

// parseIDMLPart parses one XML part. Tests replace it with a parser that
// panics, to prove every entry point recovers.
var parseIDMLPart = parseXMLDocWith

// idmlPackage is an opened .idml and what its designmap says.
type idmlPackage struct {
	*xmlZip
	// spreads, masters and stories are part names in designmap order.
	spreads []string
	masters []string
	stories []string
	// storyPart maps a story's Self to its part.
	storyPart map[string]string
	// hiddenLayers and hiddenConditions hold the Self of each one that is
	// not visible.
	hiddenLayers     map[string]bool
	hiddenConditions map[string]bool
}

func openIDML(content []byte) (*idmlPackage, error) {
	return openIDMLWith(content, idmlLimits)
}

// openIDMLWith opens a package with the given budgets.
func openIDMLWith(content []byte, lim xmlZipLimits) (*idmlPackage, error) {
	z, err := openXMLZip(content, lim, parseIDMLPart)
	if err != nil {
		return nil, err
	}
	mt, ok := z.entry("mimetype")
	if !ok {
		return nil, fmt.Errorf("%w: no mimetype entry", ErrIDMLMalformed)
	}
	b, err := z.read(mt)
	if err != nil {
		return nil, err
	}
	if string(bytes.TrimSpace(b)) != idmlMimeType {
		return nil, fmt.Errorf("%w: mimetype is not %s", ErrIDMLMalformed, idmlMimeType)
	}
	dm, err := z.doc("designmap.xml")
	if err != nil {
		return nil, err
	}
	if dm.root.name != "Document" {
		return nil, fmt.Errorf("%w: designmap.xml is not a Document", ErrIDMLMalformed)
	}
	p := &idmlPackage{
		xmlZip:           z,
		storyPart:        map[string]string{},
		hiddenLayers:     map[string]bool{},
		hiddenConditions: map[string]bool{},
	}
	for _, n := range dm.root.children {
		switch n.name {
		case "Layer":
			p.hiddenLayers[n.attr("Self")] = n.attr("Visible") == "false"
		case "Condition":
			p.hiddenConditions[n.attr("Self")] = n.attr("Visible") == "false"
		case "Spread", "MasterSpread", "Story":
			f, ok := z.entry(n.attr("src"))
			if !ok {
				return nil, fmt.Errorf("%w: designmap names missing part %s", ErrIDMLMalformed, n.attr("src"))
			}
			switch n.name {
			case "Spread":
				p.spreads = append(p.spreads, f.Name)
			case "MasterSpread":
				p.masters = append(p.masters, f.Name)
			default:
				p.stories = append(p.stories, f.Name)
				p.storyPart[idmlStoryID(f.Name)] = f.Name
			}
		}
	}
	z.drop("designmap.xml")
	return p, nil
}

// idmlStoryID is the Self of the story in a part: InDesign names each story
// part Stories/Story_<Self>.xml.
func idmlStoryID(part string) string {
	return strings.TrimSuffix(strings.TrimPrefix(path.Base(part), "Story_"), ".xml")
}

// conditionHidden reports whether a character style range's conditions hide
// it: InDesign hides text only when every condition it carries is hidden.
func (p *idmlPackage) conditionHidden(csr *xmlNode) bool {
	conds := strings.Fields(csr.attr("AppliedConditions"))
	if len(conds) == 0 {
		return false
	}
	for _, c := range conds {
		if !p.hiddenConditions[c] {
			return false
		}
	}
	return true
}

// itemHidden reports whether a page item does not print: it or a group
// around it is hidden, or it sits on a hidden layer.
func (p *idmlPackage) itemHidden(n *xmlNode) bool {
	layerSeen := false
	for ; n != nil; n = n.parent {
		if n.attr("Visible") == "false" {
			return true
		}
		if l := n.attr("ItemLayer"); l != "" && !layerSeen {
			layerSeen = true
			if p.hiddenLayers[l] {
				return true
			}
		}
	}
	return false
}

// idmlPlaced is a story to read and the context of its segments.
type idmlPlaced struct {
	part    string
	context string
}

// placedStories returns the stories in reading order: those placed on each
// spread in designmap order, then on each master spread, then the stories
// placed nowhere. A story placed only in hidden items or on the pasteboard
// (idml_geometry.go) is left out, and so is
// a story anchored in another story: it is read with the story that holds
// it, when its frame is visible. Within a spread, frames count in the order
// they sit on the pages (idml_reading_order.go), and a story threaded
// through several frames counts at its first. Without parentPages the
// stories placed only on master spreads are left out, and so are the
// stories anchored in them.
func (p *idmlPackage) placedStories(parentPages bool) ([]idmlPlaced, error) {
	return p.placedStoriesKeeping(parentPages, false)
}

// placedStoriesKeeping is placedStories that keeps the spreads it read, when
// keep is set, for a caller that reads them next: each part is charged to
// the budgets once.
func (p *idmlPackage) placedStoriesKeeping(parentPages, keep bool) ([]idmlPlaced, error) {
	var out []idmlPlaced
	seen := map[string]bool{}
	hidden := map[string]bool{}
	// walk reads the spreads in parts; without emit it marks their stories
	// as placed and lists none of them.
	walk := func(parts []string, kind string, emit bool) error {
		for i, part := range parts {
			d, err := p.doc(part)
			if err != nil {
				return err
			}
			context := fmt.Sprintf("%s:%d", kind, i+1)
			var pages []idmlRect
			if sp := idmlSpreadElement(d.root); sp != nil {
				pages, _ = idmlPages(sp)
			}
			// The pages hold the items first; a frame or shape whose box
			// cannot be read keeps the file's order for the whole spread.
			var frames, holders []*idmlReadingItem
			for _, pg := range pages {
				holders = append(holders, &idmlReadingItem{box: pg, order: -1, page: true})
			}
			bx := newIDMLBoxer(d.src)
			boxesKnown, order := true, 0
			var visit func(n *xmlNode)
			visit = func(n *xmlNode) {
				order++
				if id := n.attr("ParentStory"); id != "" {
					if sp, ok := p.storyPart[id]; ok && !seen[sp] {
						box, ok := bx.box(idmlShape(n))
						if p.itemHidden(n) || idmlBoxOffPages(box, ok, pages) {
							hidden[sp] = true
						} else {
							boxesKnown = boxesKnown && ok
							frames = append(frames, &idmlReadingItem{box: box, story: sp, order: order})
						}
					}
				} else if idmlHolders[n.name] && len(holders) <= maxIDMLReadingItems && !p.itemHidden(n) {
					// Past the limit the spread keeps the file's order, so
					// further holders are not measured.
					if box, ok := bx.box(n); ok {
						holders = append(holders, &idmlReadingItem{box: box, order: order})
					}
				}
				for _, c := range n.children {
					visit(c)
				}
			}
			visit(d.root)
			if !boxesKnown {
				holders = nil
				for _, f := range frames {
					f.box = idmlRect{}
				}
			}
			for _, sp := range idmlReadingOrder(frames, holders) {
				if !seen[sp] {
					seen[sp] = true
					if emit {
						out = append(out, idmlPlaced{part: sp, context: context})
					}
				}
			}
			if !keep {
				p.drop(part)
			}
		}
		return nil
	}
	if err := walk(p.spreads, "spread", true); err != nil {
		return nil, err
	}
	if err := walk(p.masters, "master", parentPages); err != nil {
		return nil, err
	}
	anchored, err := p.anchoredStories()
	if err != nil {
		return nil, err
	}
	for _, sp := range p.stories {
		if !seen[sp] && !hidden[sp] && !anchored[sp] {
			out = append(out, idmlPlaced{part: sp, context: "story"})
		}
	}
	return out, nil
}

// anchoredStories returns the stories that a frame anchored in a story
// places. Every story is read for it; a story placed only in hidden items
// is read here too, so the frames anchored in it count as anchored.
func (p *idmlPackage) anchoredStories() (map[string]bool, error) {
	anchored := map[string]bool{}
	for _, part := range p.stories {
		d, err := p.doc(part)
		if err != nil {
			return nil, err
		}
		var visit func(n *xmlNode)
		visit = func(n *xmlNode) {
			if sp, ok := p.storyPart[n.attr("ParentStory")]; ok && sp != part {
				anchored[sp] = true
			}
			for _, c := range n.children {
				visit(c)
			}
		}
		visit(d.root)
	}
	return anchored, nil
}

// idmlSpreadElement is the Spread or MasterSpread inside a spread part's
// idPkg root.
func idmlSpreadElement(root *xmlNode) *xmlNode {
	for _, c := range root.children {
		if c.name == "Spread" || c.name == "MasterSpread" {
			return c
		}
	}
	return nil
}

// idmlHolders are the page items that may hold text frames for the
// reading order.
var idmlHolders = map[string]bool{"Rectangle": true, "Oval": true, "Polygon": true, "Group": true}

// idmlShape is the page item whose path places a story: the text frame, or
// for text on a path the shape that carries it.
func idmlShape(n *xmlNode) *xmlNode {
	if n.name == "TextPath" && n.parent != nil {
		return n.parent
	}
	return n
}
