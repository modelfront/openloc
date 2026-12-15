package notification

import (
	"fmt"

	"openloc/internal/emaillayout"
)

// portalSubject is the bell's title of a portal request's one notice.
func portalSubject(e Event) string {
	if e.FailedCount > 0 {
		return fmt.Sprintf("Your request is finished, with failures: %s", e.ProjectName)
	}
	return fmt.Sprintf("Your translations are ready: %s", e.ProjectName)
}

// portalPreview says how many translations are ready, and how many failed.
func portalPreview(e Event) string {
	if e.FailedCount == 0 {
		return fmt.Sprintf("All %s of %s are ready to download.", translationCount(e.TaskCount), e.ProjectName)
	}
	return fmt.Sprintf("%d of %d translations of %s failed. The others are ready to download.", e.FailedCount, e.TaskCount, e.ProjectName)
}

// translationCount is "1 translation" or "n translations".
func translationCount(n int) string {
	if n == 1 {
		return "1 translation"
	}
	return fmt.Sprintf("%d translations", n)
}

// renderPortalReady is the email to a portal customer when every translation
// of their request is done or failed. Its button opens e.LinkPath, the
// request.
func renderPortalReady(e Event, baseURL string) (emaillayout.Email, error) {
	c := emaillayout.Content{
		Preheader: portalPreview(e),
		Heading:   "Your translations are ready",
		Body:      emaillayout.P("%s", portalPreview(e)),
		Details:   []emaillayout.Row{{Label: "Request", Value: e.ProjectName}},
	}
	if e.FailedCount > 0 {
		c.Heading = "Your request is finished"
		c.Body = emaillayout.Join(c.Body, emaillayout.P("Open the request to see why. You can send the failed files again."))
	}
	if url := emaillayout.AppURL(baseURL, e.LinkPath); e.LinkPath != "" && url != "" {
		c.Button = &emaillayout.Button{Label: "Open request", URL: url}
	}
	c.Footer = settingsFooter(baseURL, "Sent by OpenLoc about a translation request you sent.")
	return emaillayout.Render(baseURL, c)
}
