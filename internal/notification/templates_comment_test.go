package notification

import (
	"html"
	"strings"
	"testing"
)

// A mention or reply email quotes the comment and its button opens the
// editor at the comment; the bell line names who wrote and where.
func TestCommentEmails(t *testing.T) {
	link := "/projects/50/jobs/100/edit?seg=7&comment=9"
	for _, typ := range []EventType{EventCommentMention, EventCommentReply} {
		e := makeEvent(typ)
		e.CommentExcerpt = "@Lena Ling <b>please</b> check"
		e.LinkPath = link

		body := renderHTML(t, e, testBaseURL)
		if !strings.Contains(body, `href="`+html.EscapeString(testBaseURL+link)+`"`) {
			t.Errorf("%s: the button must open the comment in the editor: %s", typ, body)
		}
		if !strings.Contains(body, html.EscapeString(e.CommentExcerpt)) || strings.Contains(body, "<b>please</b>") {
			t.Errorf("%s: the email must quote the comment, escaped", typ)
		}
		if p := BodyPreview(e); !strings.Contains(p, "Alice") || !strings.Contains(p, "demo.txt") || !strings.Contains(p, e.CommentExcerpt) {
			t.Errorf("%s: preview %q must name the author, the file and the comment", typ, p)
		}
		if s := EmailSubject(e); s != "[OpenLoc] Demo Project" {
			t.Errorf("%s: a comment email joins its project's thread, got subject %q", typ, s)
		}
	}
	if s := Subject(makeEvent(EventCommentMention)); s != "Alice mentioned you — demo.txt (es)" {
		t.Errorf("mention subject: %q", s)
	}
}
