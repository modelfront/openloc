package preview

import (
	"strings"
	"testing"
)

func TestSanitizeHTML_RemovesActiveContent(t *testing.T) {
	in := `<html><head>
<meta charset="utf-8">
<meta http-equiv="refresh" content="0;url=https://example.com">
<base href="https://example.com/">
<link rel="stylesheet" href="https://example.com/a.css">
<script>alert(1)</script>
<style>p{color:red}</style>
</head><body onload="alert(2)">
<p onclick="alert(3)" class="lead">Hello <a href="javascript:alert(4)" target="_blank">link</a> <a href="https://example.com/ok">ok</a></p>
<img src="data:image/png;base64,AAAA" alt="pic">
<img src="data:image/svg+xml;base64,AAAA">
<iframe src="https://example.com"></iframe>
<object data="x.swf"></object>
<svg><script>alert(5)</script><a xlink:href="javascript:alert(6)">s</a></svg>
<form action="javascript:alert(7)"><button formaction="javascript:alert(8)">b</button></form>
<!-- a comment -->
</body></html>`
	out, err := SanitizeHTML([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"<script", "alert(", "onload", "onclick", "refresh", "<base", "<link", "<iframe", "<object", "javascript:", "target=", "svg+xml", "a comment"} {
		if strings.Contains(out, bad) {
			t.Errorf("sanitized output still has %q:\n%s", bad, out)
		}
	}
	for _, good := range []string{`<meta charset="utf-8"/>`, "<style>p{color:red}</style>", `class="lead"`, `href="https://example.com/ok"`, `src="data:image/png;base64,AAAA"`, ">Hello <a>link</a>"} {
		if !strings.Contains(out, good) {
			t.Errorf("sanitized output lost %q:\n%s", good, out)
		}
	}
}
