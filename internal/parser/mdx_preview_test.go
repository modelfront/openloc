package parser

import (
	"strings"
	"testing"
)

func TestMDXForPreview_FrontMatter(t *testing.T) {
	p := MDXForPreview([]byte("---\ntitle: \"Say \\\"hi\\\"\"\ndescription: 'It''s short'\nimage: /logo.png\n---\n# Heading\n"))
	if p.Title != `Say "hi"` || p.Description != "It's short" {
		t.Errorf("front matter = %q / %q", p.Title, p.Description)
	}
	if strings.Contains(p.Markdown, "image:") || strings.Contains(p.Markdown, "---") {
		t.Errorf("front matter left in the body:\n%s", p.Markdown)
	}
	if !strings.Contains(p.Markdown, "# Heading") {
		t.Errorf("body lost its heading:\n%s", p.Markdown)
	}
}

func TestMDXForPreview_NoClosingFrontMatterStaysText(t *testing.T) {
	p := MDXForPreview([]byte("---\ntitle: Open\n\nText here.\n"))
	if p.Title != "" || !strings.Contains(p.Markdown, "Text here.") {
		t.Errorf("title %q, body:\n%s", p.Title, p.Markdown)
	}
}

func TestMDXForPreview_DropsCode(t *testing.T) {
	src := "import styles from './index.module.css'\nimport { A,\n  B } from '../components/AB.tsx'\n// import Gone from './Gone'\n\n" +
		"export const meta = { a: 1 }\n\n" +
		"Text with {props.year} and {/* a comment */} in it.\n\n" +
		"<style>{`.x{color:red}`}</style>\n"
	md := MDXForPreview([]byte(src)).Markdown
	for _, code := range []string{"import", "styles", "export", "meta", "props.year", "comment", "color:red", "<style"} {
		if strings.Contains(md, code) {
			t.Errorf("code %q left in:\n%s", code, md)
		}
	}
	if !strings.Contains(md, "Text with  and  in it.") {
		t.Errorf("text lost:\n%s", md)
	}
}

func TestMDXForPreview_ComponentsBecomeBoxesWithText(t *testing.T) {
	src := "<Cards columns={4}>\n  <Card\n    title=\"Acme focuses\"\n    href=\"/case-studies\"\n    logoScale={1.2}\n  />\n</Cards>\n\n" +
		"<Button href=\"/demo\" className={styles.primary}>Request demo →</Button>\n"
	md := MDXForPreview([]byte(src)).Markdown
	want := `<div class="mdx-component">` + "\n\n" + `<div class="mdx-component"><div class="mdx-attr">Acme focuses</div></div>` + "\n\n</div>"
	if !strings.Contains(md, want) {
		t.Errorf("cards: want\n%s\nin\n%s", want, md)
	}
	if !strings.Contains(md, `<span class="mdx-component mdx-inline">Request demo →</span>`) {
		t.Errorf("button:\n%s", md)
	}
	for _, code := range []string{"Cards", "<Card", "Button", "columns", "href", "className", "logoScale"} {
		if strings.Contains(md, code) {
			t.Errorf("component code %q left in:\n%s", code, md)
		}
	}
}

// A component inside a sentence is an inline box, and nested components
// close the element they opened.
func TestMDXForPreview_InlineComponent(t *testing.T) {
	md := MDXForPreview([]byte("<Note>\nPress <Kbd>Ctrl</Kbd> now.\n</Note>\n")).Markdown
	want := `<div class="mdx-component">` + "\n\nPress " + `<span class="mdx-component mdx-inline">Ctrl</span>` + " now.\n\n</div>"
	if !strings.Contains(md, want) {
		t.Errorf("want\n%s\nin\n%s", want, md)
	}
}

func TestMDXForPreview_HTMLElementsKeepStringAttributes(t *testing.T) {
	src := "<div style={{ display: 'flex' }} className={styles.x}>\n<a href=\"https://example.com\" aria-label=\"Visit\">Go</a>\n<img src=\"/logo.png\" alt=\"Logo\" width=\"200\" />\n<hr/>\n<br />\n<span />\n<>Inside a fragment</>\n</div>\n"
	md := MDXForPreview([]byte(src)).Markdown
	for _, want := range []string{
		"<div>\n",
		`<a href="https://example.com" aria-label="Visit">Go</a>`,
		`<img src="/logo.png" alt="Logo" width="200">`,
		"<hr>", "<br>", "<span></span>",
		"Inside a fragment\n\n</div>",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("want %q in:\n%s", want, md)
		}
	}
	if strings.Contains(md, "style") || strings.Contains(md, "className") || strings.Contains(md, "<>") {
		t.Errorf("JSX left in:\n%s", md)
	}
}

func TestMDXForPreview_CodeAndEscapesStay(t *testing.T) {
	src := "Use `<Tag>` and `{x}` here, or \\{braces\\} and \\<angle.\n\n```jsx\n<Card title=\"x\" />\n{value}\n```\n"
	md := MDXForPreview([]byte(src)).Markdown
	for _, want := range []string{"`<Tag>`", "`{x}`", `\{braces\}`, `\<angle`, "```jsx\n<Card title=\"x\" />\n{value}\n```"} {
		if !strings.Contains(md, want) {
			t.Errorf("want %q in:\n%s", want, md)
		}
	}
}

// A JSX line indented four spaces stays HTML: Markdown would read it as an
// indented code block.
func TestMDXForPreview_IndentedJSXIsNotCode(t *testing.T) {
	md := MDXForPreview([]byte("<section>\n\n    <div>Deep text</div>\n\n</section>\n")).Markdown
	if !strings.Contains(md, "\n<div>Deep text</div>\n") {
		t.Errorf("indented JSX kept its indent:\n%s", md)
	}
}

func TestMDXForPreview_TextAttributeEscapesAngle(t *testing.T) {
	md := MDXForPreview([]byte(`<Card title="a < b" />` + "\n")).Markdown
	if !strings.Contains(md, `<div class="mdx-attr">a &lt; b</div>`) {
		t.Errorf("attribute text not escaped:\n%s", md)
	}
}
