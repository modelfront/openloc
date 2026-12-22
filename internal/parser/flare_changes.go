package parser

import (
	"bytes"
	"strings"
)

// MadCap Flare stores tracked changes in the topic: a <MadCap:changeData>
// list in <head>, and in the body each changed element carries
// MadCap:changes, the ids of its changes in that list. Deleted text stays in
// the body until the change is accepted. MadCap documents no more than that,
// so the check is broad and reading as accepted keeps any text it cannot
// tell is deleted.

const (
	flareChangeElement     = "MadCap:change"
	flareChangeDataElement = "MadCap:changeData"
	flareChangesAttr       = "MadCap:changes"
)

// FlareHasTrackedChanges reports whether a Flare file holds tracked changes:
// a change list, a change element or a changed element, which is whatever
// reading it as accepted changes. A file that is not well-formed XML has none.
func FlareHasTrackedChanges(content []byte) bool {
	return !bytes.Equal(acceptFlareChanges(content), content)
}

// acceptFlareChanges returns content as Flare's Accept All leaves it: the
// change list gone, every deleted element gone with its text, every inserted
// one kept without its marks. Content without changes, or that is not
// well-formed (the parser then reports it), comes back as it is.
func acceptFlareChanges(content []byte) []byte {
	if !bytes.Contains(content, []byte(flareChangeElement)) {
		return content
	}
	doc, err := parseXMLDoc(content)
	if err != nil {
		return content
	}
	removed := flareRemovedChanges(doc)
	var edits []spliceEdit
	walkXML(doc.root, func(n *xmlNode) bool {
		tag := n.startTag(doc.src)
		name := rawTagName(tag)
		whole := TextRange{Start: n.outerStart, End: n.outerEnd}
		if name == flareChangeDataElement {
			edits = append(edits, spliceEdit{rng: whole})
			return false
		}
		ids, marked := rawAttrValue(tag, flareChangesAttr)
		if marked && anyRemoved(ids, removed) {
			edits = append(edits, spliceEdit{rng: whole})
			return false
		}
		switch {
		case name == flareChangeElement:
			edits = append(edits,
				spliceEdit{rng: TextRange{Start: n.outerStart, End: n.innerStart}},
				spliceEdit{rng: TextRange{Start: n.innerEnd, End: n.outerEnd}})
		case marked:
			edits = append(edits, spliceEdit{
				rng:  TextRange{Start: n.outerStart, End: n.innerStart},
				text: removeRawAttrs(tag, flareChangesAttr),
			})
		}
		return true
	})
	if len(edits) == 0 {
		return content
	}
	return []byte(splice(doc.src, edits))
}

// flareRemovedChanges is the ids of the change list's deletions: an entry
// whose name or type says remove or delete.
func flareRemovedChanges(doc *xmlDoc) map[string]bool {
	removed := map[string]bool{}
	walkXML(doc.root, func(n *xmlNode) bool {
		if rawTagName(n.startTag(doc.src)) != flareChangeDataElement {
			return true
		}
		walkXML(n, func(entry *xmlNode) bool {
			tag := entry.startTag(doc.src)
			kind := strings.ToLower(rawTagName(tag))
			var id string
			for _, a := range scanRawAttrs(tag) {
				switch local := a.name[strings.IndexByte(a.name, ':')+1:]; {
				case local == "id":
					id = tag[a.value.Start:a.value.End]
				case strings.EqualFold(local, "type"):
					kind += " " + strings.ToLower(tag[a.value.Start:a.value.End])
				}
			}
			if id != "" && (strings.Contains(kind, "remove") || strings.Contains(kind, "delete")) {
				removed[id] = true
			}
			return true
		})
		return false
	})
	return removed
}

// anyRemoved reports whether a MadCap:changes value names a deletion.
func anyRemoved(ids string, removed map[string]bool) bool {
	for _, id := range strings.FieldsFunc(ids, func(r rune) bool { return r == ' ' || r == ',' }) {
		if removed[id] {
			return true
		}
	}
	return false
}

// walkXML visits n and its descendants in document order; visit returns
// false to skip a node's children.
func walkXML(n *xmlNode, visit func(*xmlNode) bool) {
	if n == nil || !visit(n) {
		return
	}
	for _, c := range n.children {
		walkXML(c, visit)
	}
}

// rawTagName is the element name of a raw start tag, prefix included.
func rawTagName(tag string) string {
	tag = strings.TrimPrefix(tag, "<")
	end := strings.IndexFunc(tag, func(r rune) bool { return r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '>' || r == '/' })
	if end < 0 {
		return tag
	}
	return tag[:end]
}
