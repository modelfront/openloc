package notification

import (
	"fmt"

	"openloc/internal/emaillayout"
	"openloc/internal/langcode"
)

// commentPreview is the bell's line for a mention or a reply: where, then
// what was written.
func commentPreview(e Event) string {
	verb := "mentioned you in a comment"
	if e.Type == EventCommentReply {
		verb = "replied to a comment"
	}
	return fmt.Sprintf("%s %s on %s (%s) in project %s: %s", e.ActorName, verb, e.FileName, e.TargetLang, e.ProjectName, e.CommentExcerpt)
}

// renderComment is the email for a mention, or a reply in a comment thread
// the recipient wrote in. Its button opens the editor at the segment.
func renderComment(e Event, baseURL string) (emaillayout.Email, error) {
	verb := "mentioned you in a comment on a segment."
	if e.Type == EventCommentReply {
		verb = "replied to a comment on a segment."
	}
	c := emaillayout.Content{
		Preheader: BodyPreview(e),
		Heading:   heading(e.Type),
		Body:      emaillayout.Join(emaillayout.P("%s %s", emaillayout.Strong(e.ActorName), verb), emaillayout.Callout("Comment", e.CommentExcerpt)),
		Details: []emaillayout.Row{
			{Label: "Project", Value: e.ProjectName},
			{Label: "File", Value: e.FileName},
			{Label: "Language", Value: langcode.Label(e.TargetLang)},
		},
	}
	if e.LinkPath != "" {
		if url := emaillayout.AppURL(baseURL, e.LinkPath); url != "" {
			c.Button = &emaillayout.Button{Label: "Open comment", URL: url}
		}
	}
	c.Footer = settingsFooter(baseURL, "Sent by OpenLoc about a comment on a job you work on.")
	return emaillayout.Render(baseURL, c)
}
