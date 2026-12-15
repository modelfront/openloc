package parser

// Lookups by name on a node: an attribute, the first child, every child.
//
// A node with many children or attributes is indexed by name the first time
// it is searched, so each later lookup costs the same however wide the node
// is. A crafted file can make one wide node (a style level with a hundred
// thousand children, a tag with thousands of attributes) the target of a
// lookup for every paragraph of a deck; a scan per lookup would multiply the
// two. Each node is indexed at most once, so indexing costs no more than the
// nodes and attributes the parse already built.

// xmlLookupMin is the width from which a node is indexed. Real nodes have a
// few children and attributes, which a scan reads faster than a map.
const xmlLookupMin = 16

// xmlLookup is a node's index; a nil map is one not built yet.
type xmlLookup struct {
	// children are the child elements of each local name, in order.
	children map[string][]*xmlNode
	// attrs and relAttrs are the first value of each local attribute name,
	// relAttrs among the namespaced attributes only.
	attrs, relAttrs map[string]string
}

func (n *xmlNode) childIndex() map[string][]*xmlNode {
	if len(n.children) < xmlLookupMin {
		return nil
	}
	if n.lookup == nil {
		n.lookup = &xmlLookup{}
	}
	if n.lookup.children == nil {
		ix := map[string][]*xmlNode{}
		for _, c := range n.children {
			ix[c.name] = append(ix[c.name], c)
		}
		n.lookup.children = ix
	}
	return n.lookup.children
}

func (n *xmlNode) attrIndex() *xmlLookup {
	if len(n.attrs) < xmlLookupMin {
		return nil
	}
	if n.lookup == nil {
		n.lookup = &xmlLookup{}
	}
	if n.lookup.attrs == nil {
		n.lookup.attrs, n.lookup.relAttrs = map[string]string{}, map[string]string{}
		for _, a := range n.attrs {
			if _, ok := n.lookup.attrs[a.Name.Local]; !ok {
				n.lookup.attrs[a.Name.Local] = a.Value
			}
			if _, ok := n.lookup.relAttrs[a.Name.Local]; !ok && a.Name.Space != "" {
				n.lookup.relAttrs[a.Name.Local] = a.Value
			}
		}
	}
	return n.lookup
}

// attr returns the value of the named attribute, ignoring namespace; "" on
// a nil node.
func (n *xmlNode) attr(name string) string {
	v, _ := n.lookupAttr(name)
	return v
}

// lookupAttr is attr that also reports whether the node has the attribute,
// so an empty value differs from none.
func (n *xmlNode) lookupAttr(name string) (string, bool) {
	if n == nil {
		return "", false
	}
	if ix := n.attrIndex(); ix != nil {
		v, ok := ix.attrs[name]
		return v, ok
	}
	for _, a := range n.attrs {
		if a.Name.Local == name {
			return a.Value, true
		}
	}
	return "", false
}

// relAttr returns the namespaced (r:) attribute with the given local name.
// Several OOXML elements carry both a plain id and an r:id, so the namespace
// is what picks the relationship id.
func relAttr(n *xmlNode, local string) string {
	if n == nil {
		return ""
	}
	if ix := n.attrIndex(); ix != nil {
		return ix.relAttrs[local]
	}
	for _, a := range n.attrs {
		if a.Name.Local == local && a.Name.Space != "" {
			return a.Value
		}
	}
	return ""
}

// xmlChild returns n's first child element with the given local name.
func xmlChild(n *xmlNode, name string) *xmlNode {
	if n == nil {
		return nil
	}
	if ix := n.childIndex(); ix != nil {
		if cs := ix[name]; len(cs) > 0 {
			return cs[0]
		}
		return nil
	}
	for _, c := range n.children {
		if c.name == name {
			return c
		}
	}
	return nil
}

// xmlPath follows a chain of first children by local name.
func xmlPath(n *xmlNode, names ...string) *xmlNode {
	for _, name := range names {
		n = xmlChild(n, name)
	}
	return n
}

// childrenNamed returns n's child elements with the given local name. A nil
// n has none. The slice may be shared: callers only read it.
func (n *xmlNode) childrenNamed(name string) []*xmlNode {
	if n == nil {
		return nil
	}
	if ix := n.childIndex(); ix != nil {
		cs := ix[name]
		return cs[:len(cs):len(cs)]
	}
	var out []*xmlNode
	for _, c := range n.children {
		if c.name == name {
			out = append(out, c)
		}
	}
	return out
}

// firstChildOf returns n's first child element, in document order, whose
// local name is one of names.
func firstChildOf(n *xmlNode, names ...string) *xmlNode {
	if n == nil {
		return nil
	}
	if ix := n.childIndex(); ix != nil {
		var first *xmlNode
		for _, name := range names {
			if cs := ix[name]; len(cs) > 0 && (first == nil || cs[0].outerStart < first.outerStart) {
				first = cs[0]
			}
		}
		return first
	}
	for _, c := range n.children {
		for _, name := range names {
			if c.name == name {
				return c
			}
		}
	}
	return nil
}
