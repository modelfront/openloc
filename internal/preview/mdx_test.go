package preview

import (
	"strings"
	"testing"
)

func TestRenderMDX_PageWithComponents(t *testing.T) {
	src := "---\ntitle: Page <title>\ndescription: What the page is about\n---\n\n" +
		"import Card from '../components/Card.tsx'\n\n" +
		"# Heading\n\n" +
		"<section className={styles.hero}>\n  <h2 className={styles.t}>Real world results</h2>\n  <div>\n    Companies use it.\n  </div>\n  <Card title=\"Card title\" href=\"/x\" />\n</section>\n\n" +
		"Some **bold** text.\n"
	doc, err := Render(t.Context(), "mdx", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	if doc.Kind != KindHTML {
		t.Fatalf("kind = %q", doc.Kind)
	}
	for _, want := range []string{
		`<div class="mdx-meta-title">Page &lt;title&gt;</div>`,
		`<div class="mdx-meta-description">What the page is about</div>`,
		"<h1>Heading</h1>",
		"<h2>Real world results</h2>",
		"Companies use it.",
		`<div class="mdx-component"><div class="mdx-attr">Card title</div></div>`,
		"<strong>bold</strong>",
	} {
		if !strings.Contains(doc.HTML, want) {
			t.Errorf("want %q in:\n%s", want, doc.HTML)
		}
	}
	for _, code := range []string{"import", "className", "styles", "raw HTML omitted"} {
		if strings.Contains(doc.HTML, code) {
			t.Errorf("%q in:\n%s", code, doc.HTML)
		}
	}
}

// MDX reads Markdown inside a component, with or without blank lines around
// it, and has no indented code blocks.
func TestRenderMDX_MarkdownInsideComponents(t *testing.T) {
	cases := []struct{ name, src, want, notWant string }{
		{"no blank lines", "<Note>\n**Important:** do this.\n- one\n</Note>\n", "<strong>Important:</strong>", "**"},
		{"list without blank lines", "<Note>\n- one\n- two\n</Note>\n", "<li>two</li>", "- two"},
		{"indented text", "<Tab>\n\n    Indented text\n\n</Tab>\n", "<p>Indented text</p>", "<pre>"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			doc, err := Render(t.Context(), "mdx", []byte(c.src))
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(doc.HTML, c.want) || strings.Contains(doc.HTML, c.notWant) {
				t.Errorf("want %q and no %q in:\n%s", c.want, c.notWant, doc.HTML)
			}
		})
	}
}

// A component inside a sentence is an inline box: the sentence stays one
// paragraph.
func TestRenderMDX_InlineComponentStaysInItsSentence(t *testing.T) {
	doc, err := Render(t.Context(), "mdx", []byte("Press <Kbd>Ctrl</Kbd> now.\n"))
	if err != nil {
		t.Fatal(err)
	}
	if want := `<p>Press <span class="mdx-component mdx-inline">Ctrl</span> now.</p>`; !strings.Contains(doc.HTML, want) {
		t.Errorf("want %q in:\n%s", want, doc.HTML)
	}
}

func TestRenderMDX_Sanitized(t *testing.T) {
	src := "<button onclick=\"alert(1)\">Hi</button>\n\n<a href=\"javascript:alert(1)\">Link</a>\n\n<iframe src=\"https://example.com\"></iframe>\n"
	doc, err := Render(t.Context(), "mdx", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"onclick", "javascript:", "<iframe"} {
		if strings.Contains(doc.HTML, bad) {
			t.Errorf("%q in:\n%s", bad, doc.HTML)
		}
	}
	if !strings.Contains(doc.HTML, ">Hi</button>") || !strings.Contains(doc.HTML, ">Link</a>") {
		t.Errorf("text lost:\n%s", doc.HTML)
	}
}

func TestSupports_MDX(t *testing.T) {
	if !Supports("mdx") || !UsesMarks("mdx") {
		t.Error("mdx has no preview")
	}
}
