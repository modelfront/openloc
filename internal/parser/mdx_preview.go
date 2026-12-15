package parser

import (
	"strings"
	"unicode"
)

// MDXPreview is an MDX page made ready for a Markdown renderer: its front
// matter title and description, and its body as Markdown with plain HTML in
// place of JSX.
type MDXPreview struct {
	Title, Description string
	Markdown           string
}

// MDXForPreview turns an MDX page into Markdown a browser can show. Imports,
// exports, { } expressions, <style> and <script> elements and expression
// attributes are dropped. An HTML element keeps its string attributes. A
// component (<Card>, <Foo.Bar>) becomes a box holding its text attributes
// (mdxTextAttrs): <div class="mdx-component"> when its tag stands alone on
// its line, else an inline <span class="mdx-component mdx-inline">. A tag
// alone on its line gets a blank line inside it, so the Markdown between it
// and its closing tag is read as Markdown, as MDX does. Code blocks, code
// spans and backslash escapes stay as they are.
func MDXForPreview(content []byte) MDXPreview {
	src := string(content)
	lines := mdxLines(src)
	s := &mdxScan{src: src}
	first := s.frontMatter(lines)
	var out MDXPreview
	for _, u := range s.units {
		line := src[strings.LastIndexByte(src[:u.rng.Start], '\n')+1:]
		switch {
		case strings.HasPrefix(line, "title:") && out.Title == "":
			out.Title = u.text
		case strings.HasPrefix(line, "description:") && out.Description == "":
			out.Description = u.text
		}
	}
	p := 0
	if first > 0 {
		p = len(src)
		if first < len(lines) {
			p = lines[first].start
		}
	}
	w := &mdxPreviewWriter{src: src, lines: lines}
	w.body(p)
	out.Markdown = w.b.String()
	return out
}

type mdxPreviewWriter struct {
	src   string
	lines []mdxLineInfo
	b     strings.Builder
	// boxes are the elements of the open components, innermost last.
	boxes []string
}

// body writes the page from p on.
func (w *mdxPreviewWriter) body(p int) {
	src := w.src
	li := 0 // the line p is on or before
	lineStart, prevBlank := true, true
	for p < len(src) {
		if lineStart {
			lineStart = false
			li = lineAfter(w.lines, li, p)
			line := firstLine(src[p:])
			trimmed := strings.TrimSpace(line)
			indent := len(line) - len(strings.TrimLeft(line, " \t"))
			switch {
			case strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~"):
				end := len(src)
				if j := skipFence(src, w.lines, li, trimmed[:3]); j < len(w.lines) {
					end = w.lines[j].start
				}
				w.b.WriteString(src[p:end])
				p, lineStart, prevBlank = end, true, false
				continue
			case prevBlank && indent == 0 && (strings.HasPrefix(line, "import ") || strings.HasPrefix(line, "export ") || strings.HasPrefix(line, "//")):
				p, lineStart = esmEnd(src, p), true
				continue
			case indent > 0 && isJSXStart(src, p+indent):
				// Markdown reads a line indented four spaces as code; JSX
				// nesting is no code.
				p += indent
			}
			prevBlank = trimmed == ""
		}
		switch c := src[p]; {
		case c == '\n':
			w.b.WriteByte(c)
			p++
			lineStart = true
		case c == '\\' && p+1 < len(src):
			w.b.WriteString(src[p : p+2])
			p += 2
		case c == '`':
			n := 1
			for p+n < len(src) && src[p+n] == '`' {
				n++
			}
			end := codeSpanEnd(src, p+n, n)
			if end < 0 {
				end = p + n
			}
			w.b.WriteString(src[p:end])
			p = end
		case c == '{':
			p = skipExpr(src, p)
		case isJSXStart(src, p):
			p = w.tag(p)
		default:
			w.b.WriteByte(c)
			p++
		}
	}
}

// tag writes the tag at p as HTML and returns the offset after it.
func (w *mdxPreviewWriter) tag(p int) int {
	src := w.src
	name, closing := tagName(src, p)
	var attrs []jsxAttr
	end, cut := walkTag(src, p, func(a jsxAttr) { attrs = append(attrs, a) })
	if cut {
		w.b.WriteString(escapeAngle(src[p:]))
		return len(src)
	}
	selfClosing := !closing && strings.HasSuffix(src[p:end], "/>")
	lower := strings.ToLower(name)
	out := w.b.String()
	alone := strings.TrimSpace(out[strings.LastIndexByte(out, '\n')+1:]) == "" && strings.TrimSpace(firstLine(src[end:])) == ""
	// A blank line between a tag alone on its line and the text it holds
	// ends the HTML block Markdown opens at the tag.
	pad := alone && !selfClosing && !mdxVoidTags[lower]
	if pad && closing {
		w.b.WriteString("\n")
	}
	switch {
	case name == "":
		// A fragment: <> and </>.
	case !closing && (lower == "style" || lower == "script"):
		if !selfClosing {
			end = skipRawElement(src, end, name)
		}
		pad = false
	case closing && isMDXComponent(name):
		box := "div"
		if n := len(w.boxes); n > 0 {
			box, w.boxes = w.boxes[n-1], w.boxes[:n-1]
		}
		w.b.WriteString("</" + box + ">")
	case closing:
		w.b.WriteString("</" + name + ">")
	case isMDXComponent(name):
		box, class := "div", "mdx-component"
		if !alone {
			box, class = "span", "mdx-component mdx-inline"
		}
		w.b.WriteString("<" + box + ` class="` + class + `">`)
		for _, a := range attrs {
			if v := src[a.start:a.end]; a.quote != 0 && mdxTextAttrs[a.name] && hasWordChar(v) {
				w.b.WriteString("<" + box + ` class="mdx-attr">` + escapeAngle(v) + "</" + box + ">")
			}
		}
		if selfClosing {
			w.b.WriteString("</" + box + ">")
		} else {
			w.boxes = append(w.boxes, box)
		}
	default:
		w.b.WriteString("<" + name)
		for _, a := range attrs {
			switch {
			case a.expr:
			case a.quote != 0:
				w.b.WriteString(" " + a.name + `="` + strings.ReplaceAll(escapeAngle(src[a.start:a.end]), `"`, "&quot;") + `"`)
			default:
				w.b.WriteString(" " + a.name)
			}
		}
		w.b.WriteString(">")
		if selfClosing && !mdxVoidTags[lower] {
			w.b.WriteString("</" + name + ">")
		}
	}
	if pad && !closing && name != "" {
		w.b.WriteString("\n")
	}
	return end
}

// isMDXComponent reports a JSX name that is a component, not an HTML
// element: it starts with a capital letter or has a dot (<Tabs.Item>).
func isMDXComponent(name string) bool {
	return name != "" && (unicode.IsUpper(rune(name[0])) || strings.Contains(name, "."))
}

func escapeAngle(s string) string {
	return strings.ReplaceAll(s, "<", "&lt;")
}
