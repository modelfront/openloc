package parser

// xmlDialect fixes the rules of an XML vocabulary that has its own file
// format, such as SVG or MadCap Flare. Unlike XMLOptions it is never stored
// on a file or shown to a user.
type xmlDialect struct {
	rules *xmlRules
	// dtdEntities reads the general entities the document declares in its
	// DOCTYPE (see dtdEntityMap).
	dtdEntities bool
	// exportEdits are edits every export makes besides the translations,
	// such as removing data that would hide them.
	exportEdits func(doc *xmlDoc) []spliceEdit
	// tagEdits are edits a translated export makes inside start tags besides
	// the translated attributes: per element, as ranges of its start tag.
	tagEdits func(doc *xmlDoc, specs []xmlSegmentSpec, translations map[string]string) map[*xmlNode][]spliceEdit
}

// rules returns the rules p reads a document with.
func (p XML) rules() *xmlRules {
	if p.dialect != nil {
		return p.dialect.rules
	}
	return xmlRulesFor(p.Options)
}

// parseOptions returns the limits p builds a document with.
func (p XML) parseOptions() xmlParseOptions {
	opts := xmlParseOptions{maxNodes: maxXMLNodes, maxAttrs: maxXMLAttrs}
	if p.dialect != nil {
		opts.dtdEntities = p.dialect.dtdEntities
	}
	return opts
}

// extraEdits returns the dialect's own export edits, none for plain XML.
func (p XML) extraEdits(doc *xmlDoc) []spliceEdit {
	if p.dialect == nil || p.dialect.exportEdits == nil {
		return nil
	}
	return p.dialect.exportEdits(doc)
}

// tagEdits returns the dialect's own start tag edits, none for plain XML.
func (p XML) tagEdits(doc *xmlDoc, specs []xmlSegmentSpec, translations map[string]string) map[*xmlNode][]spliceEdit {
	if p.dialect == nil || p.dialect.tagEdits == nil {
		return nil
	}
	return p.dialect.tagEdits(doc, specs, translations)
}
