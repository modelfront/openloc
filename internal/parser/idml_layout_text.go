package parser

import (
	"strconv"
	"strings"
)

// A story draws as paragraphs: a paragraph ends at each Br and at the end of
// a paragraph style range. Each run's look is the paragraph style, then the
// range's own settings, then the character style, then the character
// range's own. A table is a paragraph of its own; a frame anchored in the
// text draws its story after the paragraph that holds it. Text the
// translation leaves out (a hidden condition, a note, deleted tracked text)
// is not drawn either.

// idmlJustify maps a paragraph's Justification to CSS.
var idmlJustify = map[string]string{
	"LeftAlign": "left", "CenterAlign": "center", "RightAlign": "right",
	"LeftJustified": "justify", "CenterJustified": "justify", "RightJustified": "justify",
	"FullyJustified": "justify", "ToBindingSide": "left", "AwayFromBindingSide": "right",
}

// story returns a story's paragraphs, or nil when it was drawn already or
// cannot be found. A story is drawn once: in the first frame of its thread
// the preview meets.
func (r *idmlLayoutReader) story(id string, sp *IDMLSpread) ([]IDMLParagraph, error) {
	part, ok := r.pkg.storyPart[id]
	if !ok || r.drawn[part] {
		return nil, nil
	}
	r.drawn[part] = true
	d, err := r.pkg.doc(part)
	if err != nil {
		return nil, err
	}
	root := xmlChild(d.root, "Story")
	if root == nil {
		return nil, nil
	}
	w := &idmlTextWriter{r: r, src: d.src, sp: sp}
	w.container(root, 0)
	paras := w.flush()
	// Its paragraphs hold strings only; nothing reads the story again.
	r.pkg.drop(part)
	return paras, nil
}

// idmlTextWriter builds the paragraphs of one story.
type idmlTextWriter struct {
	r   *idmlLayoutReader
	src string
	sp  *IDMLSpread
	out []IDMLParagraph
	cur *IDMLParagraph
	// openedByBr marks a paragraph a Br started: one still empty when its
	// style range ends is no paragraph.
	openedByBr bool
	paraS      map[string]string
	// after holds tables and anchored stories met in the current
	// paragraph; they follow it.
	after []IDMLParagraph
}

const maxIDMLTextDepth = 64

// container walks the paragraph style ranges inside n: a story, an XML
// element, a cell.
func (w *idmlTextWriter) container(n *xmlNode, depth int) {
	if depth > maxIDMLTextDepth {
		return
	}
	for _, c := range n.children {
		switch c.name {
		case "ParagraphStyleRange":
			w.paragraphRange(c, depth+1)
		case "XMLElement":
			w.container(c, depth+1)
		}
	}
}

func (w *idmlTextWriter) paragraphRange(psr *xmlNode, depth int) {
	w.paraS = idmlMerge(w.r.styles.text(psr.attr("AppliedParagraphStyle")), idmlSettings(w.src, psr))
	w.open()
	w.inline(psr, nil, depth)
	if w.openedByBr && w.cur != nil && len(w.cur.Runs) == 0 && len(w.after) == 0 {
		w.cur = nil
	}
	w.close()
}

// open starts a paragraph in the current paragraph style.
func (w *idmlTextWriter) open() {
	s := w.paraS
	p := IDMLParagraph{Align: idmlJustify[s["Justification"]]}
	if p.Align == "" {
		p.Align = "left"
	}
	p.SpaceBefore = idmlFloat(s["SpaceBefore"])
	p.SpaceAfter = idmlFloat(s["SpaceAfter"])
	p.LeftIndent = idmlFloat(s["LeftIndent"])
	p.RightIndent = idmlFloat(s["RightIndent"])
	p.FirstIndent = idmlFloat(s["FirstLineIndent"])
	p.Leading = idmlFloat(s["Leading"])
	w.cur = &p
	w.openedByBr = false
}

// close ends the paragraph, then adds what was anchored in it.
func (w *idmlTextWriter) close() {
	if w.cur == nil {
		return
	}
	w.cur.Inline = append(w.cur.Inline, w.after...)
	w.after = nil
	w.out = append(w.out, *w.cur)
	w.cur = nil
}

func (w *idmlTextWriter) flush() []IDMLParagraph {
	w.close()
	return w.out
}

// inline walks the content of a paragraph style range or of a character
// range inside it. run holds the character settings in force.
func (w *idmlTextWriter) inline(n *xmlNode, run map[string]string, depth int) {
	if depth > maxIDMLTextDepth {
		return
	}
	for _, c := range n.children {
		switch c.name {
		case "CharacterStyleRange":
			if w.r.pkg.conditionHidden(c) {
				continue
			}
			w.inline(c, idmlMerge(w.r.styles.text(c.attr("AppliedCharacterStyle")), idmlSettings(w.src, c)), depth+1)
		case "HyperlinkTextSource", "CrossReferenceSource", "XMLElement":
			w.inline(c, run, depth+1)
		case "Change":
			if c.attr("ChangeType") != "DeletedText" {
				w.inline(c, run, depth+1)
			}
		case "Content":
			w.content(c, run)
		case "Br":
			w.close()
			w.open()
			w.openedByBr = true
		case "Table":
			w.table(c, depth+1)
		case "Footnote":
			sub := &idmlTextWriter{r: w.r, src: w.src, sp: w.sp, paraS: w.paraS}
			sub.container(c, depth+1)
			w.after = append(w.after, sub.flush()...)
		case "TextFrame", "Group", "Rectangle", "Oval", "Polygon":
			w.anchored(c, depth+1)
		}
	}
}

// content adds a Content element's text: U+2028 is a line break, and the
// page number marker shows as "#".
func (w *idmlTextWriter) content(c *xmlNode, run map[string]string) {
	if w.cur == nil {
		w.open()
	}
	add := func(raw string) {
		for i, line := range strings.Split(xmlPlainText(raw), " ") {
			if i > 0 {
				// A break keeps its range's look: its leading counts for
				// the line it ends.
				br := w.run("", run)
				br.Break = true
				w.cur.Runs = append(w.cur.Runs, br)
			}
			if line != "" {
				w.cur.Runs = append(w.cur.Runs, w.run(line, run))
			}
		}
	}
	pos := c.innerStart
	for _, s := range c.skips {
		add(w.src[pos:s.Start])
		if strings.HasPrefix(w.src[s.Start:s.End], "<?ACE 18") {
			w.cur.Runs = append(w.cur.Runs, w.run("#", run))
		}
		pos = s.End
	}
	add(w.src[pos:c.innerEnd])
}

// run is text in the look of the paragraph and character settings.
func (w *idmlTextWriter) run(text string, char map[string]string) IDMLRun {
	get := func(k string) string {
		if v, ok := char[k]; ok && v != "" {
			return v
		}
		return w.paraS[k]
	}
	style := strings.ToLower(get("FontStyle"))
	r := IDMLRun{
		Text:      text,
		Font:      get("AppliedFont"),
		Size:      idmlFloat(get("PointSize")),
		Weight:    idmlWeight(style),
		Tracking:  idmlFloat(get("Tracking")),
		Leading:   idmlFloat(get("Leading")),
		Italic:    strings.Contains(style, "italic") || strings.Contains(style, "oblique"),
		Underline: get("Underline") == "true",
		Strike:    get("StrikeThru") == "true",
		Caps:      get("Capitalization") == "AllCaps",
		Color:     w.r.color(get("FillColor"), get("FillTint")),
	}
	if r.Size <= 0 {
		r.Size = 12
	}
	switch get("Position") {
	case "Superscript", "OTSuperscript":
		r.Baseline = 1
	case "Subscript", "OTSubscript":
		r.Baseline = -1
	}
	return r
}

// idmlWeights maps the words of a font style to a CSS weight, the longer
// word first: "extrabold" before "bold", "ultralight" before "light".
var idmlWeights = []struct {
	word   string
	weight int
}{
	{"hairline", 100}, {"thin", 100},
	{"extralight", 200}, {"ultralight", 200}, {"light", 300},
	{"semibold", 600}, {"demibold", 600}, {"demi", 600},
	{"extrabold", 800}, {"ultrabold", 800}, {"heavy", 800},
	{"black", 900}, {"ultra", 900},
	{"bold", 700}, {"medium", 500},
}

var idmlStyleSpaces = strings.NewReplacer(" ", "", "-", "")

// idmlWeight is the CSS weight a font style names ("45 Light", "Bold
// Italic"); a style naming none is regular.
func idmlWeight(style string) int {
	style = idmlStyleSpaces.Replace(style)
	for _, w := range idmlWeights {
		if strings.Contains(style, w.word) {
			return w.weight
		}
	}
	return 400
}

// table adds a table as a paragraph of its own after the current one.
func (w *idmlTextWriter) table(n *xmlNode, depth int) {
	t := &IDMLTable{}
	for _, col := range n.childrenNamed("Column") {
		t.Columns = append(t.Columns, idmlFloat(col.attr("SingleColumnWidth")))
	}
	// A table has as many rows as its Row elements, a row that merged cells
	// cover included; a cell naming a row past them, as a crafted file can,
	// is left out and never sizes the table.
	count := len(n.childrenNamed("Row"))
	rows := map[int][]IDMLCell{}
	for _, cell := range n.childrenNamed("Cell") {
		row, ok := idmlCellRow(cell.attr("Name"))
		if !ok || row < 0 || row >= count {
			continue
		}
		sub := &idmlTextWriter{r: w.r, src: w.src, sp: w.sp, paraS: w.paraS}
		sub.container(cell, depth+1)
		c := IDMLCell{
			Paragraphs: sub.flush(),
			Fill:       w.r.color(cell.attr("FillColor"), cell.attr("FillTint")),
			ColSpan:    max(1, idmlInt(cell.attr("ColumnSpan"))),
			RowSpan:    max(1, idmlInt(cell.attr("RowSpan"))),
		}
		rows[row] = append(rows[row], c)
	}
	for i := range count {
		t.Rows = append(t.Rows, rows[i])
	}
	w.after = append(w.after, IDMLParagraph{Table: t})
}

// idmlCellRow reads the row of a cell's "column:row" name; cells come in
// column order within a row.
func idmlCellRow(name string) (row int, ok bool) {
	_, r, found := strings.Cut(name, ":")
	ri, err := strconv.Atoi(r)
	return ri, found && err == nil
}

// anchored adds the stories of visible frames anchored in the text.
func (w *idmlTextWriter) anchored(n *xmlNode, depth int) {
	if depth > maxIDMLTextDepth || w.r.pkg.itemHidden(n) {
		return
	}
	if id := n.attr("ParentStory"); id != "" {
		paras, err := w.r.story(id, w.sp)
		if err == nil {
			w.after = append(w.after, paras...)
		}
	}
	for _, c := range n.children {
		switch c.name {
		case "TextFrame", "Group", "Rectangle", "Oval", "Polygon", "TextPath":
			w.anchored(c, depth+1)
		}
	}
}

func idmlFloat(s string) float64 {
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0
	}
	return f
}

func idmlInt(s string) int {
	i, err := strconv.Atoi(s)
	if err != nil {
		return 0
	}
	return i
}
