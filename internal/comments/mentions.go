package comments

import (
	"regexp"
	"strconv"
	"strings"
)

// A mention is stored in a comment's text as a token, @[user:42] or
// @[vendor:7], never as a name: the name is looked up when the comment is
// read, so a rename shows, and a vendor's people never sit in the text the
// client reads. A vendor org is mentioned as the org.
var mentionToken = regexp.MustCompile(`@\[(user|vendor):(\d+)\]`)

// MaxMentions bounds the people and vendors one comment may mention.
const MaxMentions = 20

// Mention kinds.
const (
	MentionUser   = "user"
	MentionVendor = "vendor"
)

// Mention is one person or vendor org a comment mentions, with the name the
// reader sees. Name is empty for someone no longer in the organization.
type Mention struct {
	Kind string `json:"kind"`
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type mentionRef struct {
	kind string
	id   int64
}

// parseMentions returns the distinct mentions in content, in order.
func parseMentions(content string) []mentionRef {
	var out []mentionRef
	seen := map[mentionRef]bool{}
	for _, m := range mentionToken.FindAllStringSubmatch(content, -1) {
		id, err := strconv.ParseInt(m[2], 10, 64)
		if err != nil {
			continue
		}
		r := mentionRef{kind: m[1], id: id}
		if !seen[r] {
			seen[r] = true
			out = append(out, r)
		}
	}
	return out
}

// RenderMentions writes each mention token in content as @Name, for text
// read outside the app (an email, an AI agent). A mention with no name left
// reads "@former member".
func RenderMentions(content string, mentions []Mention) string {
	names := make(map[mentionRef]string, len(mentions))
	for _, m := range mentions {
		names[mentionRef{kind: m.Kind, id: m.ID}] = m.Name
	}
	return mentionToken.ReplaceAllStringFunc(content, func(tok string) string {
		m := mentionToken.FindStringSubmatch(tok)
		id, _ := strconv.ParseInt(m[2], 10, 64)
		if name := strings.TrimSpace(names[mentionRef{kind: m[1], id: id}]); name != "" {
			return "@" + name
		}
		return "@former member"
	})
}

// PlainText is content with every mention token broken, for text that comes
// from outside the app: a token in it would name a member nobody chose to
// mention. "@[user:42]" reads "[user:42]".
func PlainText(content string) string {
	return mentionToken.ReplaceAllString(content, "[$1:$2]")
}
