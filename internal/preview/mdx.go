package preview

import (
	"bytes"
	"fmt"
	"html"
	"reflect"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	gmparser "github.com/yuin/goldmark/parser"
	gmhtml "github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"

	"openloc/internal/parser"
)

// mdxStyle adds the front matter header and the component boxes to the
// Markdown defaults.
const mdxStyle = proseStyle +
	`.mdx-meta{border-bottom:1px solid #d0d7de;margin-bottom:16px;padding-bottom:8px;color:#57606a}` +
	`.mdx-meta-title{font-weight:600}` +
	`.mdx-component{border:1px dashed #d0d7de;border-radius:6px;padding:8px 12px;margin:8px 0}` +
	`.mdx-inline{display:inline-block;padding:0 6px;margin:0 2px}` +
	`.mdx-attr{font-weight:600}`

// mdxMarkdown renders an MDX body. MDX has no indented code blocks: a line
// indented four spaces or more is prose, read by indentedProse in place of
// goldmark's indented code parser.
var mdxMarkdown = goldmark.New(
	goldmark.WithParser(gmparser.NewParser(
		gmparser.WithBlockParsers(proseForIndentedCode(gmparser.DefaultBlockParsers())...),
		gmparser.WithInlineParsers(gmparser.DefaultInlineParsers()...),
		gmparser.WithParagraphTransformers(gmparser.DefaultParagraphTransformers()...),
	)),
	goldmark.WithExtensions(extension.GFM),
	goldmark.WithRendererOptions(gmhtml.WithUnsafe()),
)

func proseForIndentedCode(parsers []util.PrioritizedValue) []util.PrioritizedValue {
	indented := reflect.TypeOf(gmparser.NewCodeBlockParser())
	for i, p := range parsers {
		if reflect.TypeOf(p.Value) == indented {
			parsers[i].Value = indentedProse{gmparser.NewParagraphParser()}
		}
	}
	return parsers
}

// indentedProse opens a paragraph on a line indented four spaces or more,
// which goldmark leaves to parsers that accept indented lines.
type indentedProse struct{ gmparser.BlockParser }

func (indentedProse) CanAcceptIndentedLine() bool { return true }

func (p indentedProse) Open(parent ast.Node, reader text.Reader, pc gmparser.Context) (ast.Node, gmparser.State) {
	line, _ := reader.PeekLine()
	if w, _ := util.IndentWidth(line, reader.LineOffset()); w < 4 {
		return nil, gmparser.NoChildren
	}
	return p.BlockParser.Open(parent, reader, pc)
}

// RenderMDX renders an MDX page: its front matter title and description as a
// header, then the body as Markdown with JSX turned into plain HTML
// (parser.MDXForPreview), sanitized like an HTML file.
func RenderMDX(content []byte) (string, error) {
	doc := parser.MDXForPreview(content)
	var body bytes.Buffer
	if doc.Title != "" || doc.Description != "" {
		body.WriteString(`<div class="mdx-meta">`)
		if doc.Title != "" {
			body.WriteString(`<div class="mdx-meta-title">` + html.EscapeString(doc.Title) + `</div>`)
		}
		if doc.Description != "" {
			body.WriteString(`<div class="mdx-meta-description">` + html.EscapeString(doc.Description) + `</div>`)
		}
		body.WriteString("</div>\n")
	}
	if err := mdxMarkdown.Convert([]byte(doc.Markdown), &body); err != nil {
		return "", fmt.Errorf("preview: render mdx: %w", err)
	}
	return SanitizeHTML([]byte(page(mdxStyle, body.String())))
}
