package preview

import (
	"bytes"
	"fmt"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// droppedElements never reach the preview: they run code, load other
// documents, or change how the frame resolves and refreshes. The client
// sanitizes again and shows the result in a sandboxed frame without scripts;
// this is the first of those layers.
var droppedElements = map[atom.Atom]bool{
	atom.Script: true, atom.Noscript: true, atom.Iframe: true, atom.Frame: true,
	atom.Frameset: true, atom.Object: true, atom.Embed: true, atom.Applet: true,
	atom.Base: true, atom.Link: true, atom.Template: true,
}

// urlAttributes hold an address; one with a scripting or data scheme is
// dropped (an image, HTML or SVG, may keep a data: picture).
var urlAttributes = map[string]bool{
	"href": true, "src": true, "action": true, "formaction": true, "xlink:href": true,
	"poster": true, "background": true, "cite": true, "longdesc": true, "data": true,
}

// SanitizeHTML parses a customer's HTML file and writes it back without
// scripts, event handlers, frames, <base>, <link>, refresh and other <meta>
// directives, and scripting addresses.
func SanitizeHTML(content []byte) (string, error) {
	doc, err := html.Parse(bytes.NewReader(content))
	if err != nil {
		return "", fmt.Errorf("preview: parse html: %w", err)
	}
	sanitizeNode(doc)
	var buf bytes.Buffer
	if err := html.Render(&buf, doc); err != nil {
		return "", fmt.Errorf("preview: render html: %w", err)
	}
	return buf.String(), nil
}

func sanitizeNode(n *html.Node) {
	for c := n.FirstChild; c != nil; {
		next := c.NextSibling
		if c.Type == html.ElementNode && dropElement(c) {
			n.RemoveChild(c)
		} else if c.Type == html.CommentNode {
			n.RemoveChild(c)
		} else {
			if c.Type == html.ElementNode {
				c.Attr = safeAttributes(c)
			}
			sanitizeNode(c)
		}
		c = next
	}
}

func dropElement(n *html.Node) bool {
	if droppedElements[n.DataAtom] {
		return true
	}
	if n.DataAtom == atom.Meta {
		// Only the charset declaration stays.
		for _, a := range n.Attr {
			if strings.EqualFold(a.Key, "http-equiv") {
				return !strings.EqualFold(strings.TrimSpace(a.Val), "content-type")
			}
		}
		return !hasAttr(n, "charset")
	}
	// An element in a foreign namespace (SVG, MathML) may be named "script".
	return strings.EqualFold(n.Data, "script")
}

func safeAttributes(n *html.Node) []html.Attribute {
	out := n.Attr[:0]
	for _, a := range n.Attr {
		key := strings.ToLower(a.Key)
		if a.Namespace != "" {
			key = strings.ToLower(a.Namespace) + ":" + key
		}
		switch {
		case strings.HasPrefix(key, "on"), key == "srcset", key == "target", key == "ping":
			continue
		case urlAttributes[key] && !safeURL(n, key, a.Val):
			continue
		}
		out = append(out, a)
	}
	return out
}

// safeURL reports an address that neither runs script nor embeds a document.
func safeURL(n *html.Node, key, val string) bool {
	v := strings.ToLower(strings.Map(func(r rune) rune {
		if r <= ' ' {
			return -1
		}
		return r
	}, val))
	switch {
	case strings.HasPrefix(v, "javascript:"), strings.HasPrefix(v, "vbscript:"):
		return false
	case strings.HasPrefix(v, "data:"):
		picture := (n.DataAtom == atom.Img && key == "src") ||
			(n.Namespace == "svg" && n.Data == "image" && (key == "href" || key == "xlink:href"))
		return picture && strings.HasPrefix(v, "data:image/") && !strings.HasPrefix(v, "data:image/svg")
	}
	return true
}

func hasAttr(n *html.Node, key string) bool {
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, key) {
			return true
		}
	}
	return false
}
