package notification

import (
	"strings"
	"testing"
)

// The portal notice says how many translations failed, only when some did.
func TestPortalReadyText(t *testing.T) {
	ok := Event{Type: EventPortalRequestReady, ProjectID: 7, ProjectName: "a.txt, b.txt", TaskCount: 4, LinkPath: "/projects/7"}
	if got := BodyPreview(ok); got != "All 4 translations of a.txt, b.txt are ready to download." {
		t.Errorf("preview = %q", got)
	}
	failed := ok
	failed.FailedCount = 1
	if got := BodyPreview(failed); got != "1 of 4 translations of a.txt, b.txt failed. The others are ready to download." {
		t.Errorf("preview = %q", got)
	}
	if Subject(ok) == Subject(failed) {
		t.Error("the subject should tell a request with failures apart")
	}
	mail, err := RenderHTML(failed, "https://app.example.com")
	if err != nil {
		t.Fatal(err)
	}
	if html := mail.HTML(); !strings.Contains(html, "https://app.example.com/projects/7") || !strings.Contains(html, "1 of 4 translations") {
		t.Errorf("email lacks the request link or the failed count:\n%s", html)
	}
}
