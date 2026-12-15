package preview

import (
	"bytes"
	"fmt"
	"html"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
)

// textStyle shows a plain-text file as it reads in an editor: its own line
// breaks, wrapped to the pane.
const textStyle = `body{font-family:ui-monospace,SFMono-Regular,Menlo,monospace;font-size:13px;line-height:1.5;margin:16px}` +
	`pre{white-space:pre-wrap;word-break:break-word;margin:0;font:inherit}`

// proseStyle gives a rendered Markdown file readable defaults.
const proseStyle = `body{font-family:system-ui,-apple-system,"Segoe UI",sans-serif;font-size:14px;line-height:1.6;margin:16px 24px;max-width:860px}` +
	`table{border-collapse:collapse}td,th{border:1px solid #d0d7de;padding:4px 8px}` +
	`pre,code{font-family:ui-monospace,SFMono-Regular,Menlo,monospace;font-size:12px}` +
	`pre{background:#f6f8fa;padding:8px;overflow:auto}blockquote{border-left:3px solid #d0d7de;margin-left:0;padding-left:12px;color:#57606a}`

// RenderText shows a plain-text file as one preformatted block.
func RenderText(content []byte) string {
	return page(textStyle, "<pre>"+html.EscapeString(string(content))+"</pre>")
}

// RenderMarkdown renders a Markdown file with GitHub's flavour. Raw HTML in
// the file is dropped, as goldmark does by default.
func RenderMarkdown(content []byte) (string, error) {
	var out bytes.Buffer
	md := goldmark.New(goldmark.WithExtensions(extension.GFM))
	if err := md.Convert(content, &out); err != nil {
		return "", fmt.Errorf("preview: render markdown: %w", err)
	}
	return page(proseStyle, out.String()), nil
}

// page wraps a body in a document with an inline style sheet.
func page(style, body string) string {
	var b strings.Builder
	b.WriteString(`<!DOCTYPE html><html><head><meta charset="utf-8"><style>`)
	b.WriteString(style)
	b.WriteString(`</style></head><body>`)
	b.WriteString(body)
	b.WriteString(`</body></html>`)
	return b.String()
}
