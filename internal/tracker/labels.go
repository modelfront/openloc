package tracker

import (
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"openloc/internal/httputil"
	"openloc/pkg/trackerapi"
)

// Limits of what the assistant passes on from its conversation to a report.
const (
	MaxScreenshots    = 3
	MaxScreenshotSize = 5 << 20
)

// imageTypes are the sniffed types a screenshot may have.
var imageTypes = map[string]bool{
	"image/png":  true,
	"image/jpeg": true,
	"image/webp": true,
	"image/gif":  true,
}

// SniffImage returns the sniffed type of data and whether it is an image a
// report shows.
func SniffImage(data []byte) (string, bool) {
	t := http.DetectContentType(data)
	return t, imageTypes[t]
}

// AreaOther is the area when the reporter does not pick one.
const AreaOther = "other"

// The two kinds that are words for the support team rather than work to
// plan: a question it answers, and feedback it reads.
const (
	KindQuestion = "question"
	KindFeedback = "feedback"
)

// PlainKind reports a question or feedback. Neither has a severity, a
// priority or an assistant's check.
func PlainKind(kind string) bool { return kind == KindQuestion || kind == KindFeedback }

// The names users see of the kinds, severities, priorities and areas, as the report form
// shows them.
var (
	kindLabels = map[string]string{
		"bug":             "Bug",
		"enhancement":     "Enhancement",
		"feature_request": "Feature request",
		KindQuestion:      "Question",
		KindFeedback:      "Feedback",
	}
	severityLabels = map[string]string{
		"minor":    "Minor",
		"major":    "Major",
		"critical": "Critical",
		"blocker":  "Blocker",
	}
	// priorityLabels are the reporter's priorities. The support team keeps
	// a priority of its own on the tracker, which no server sees.
	priorityLabels = map[string]string{
		"low":    "Low",
		"medium": "Medium",
		"high":   "High",
	}
	areaLabels = map[string]string{
		"editor":           "Editor",
		"projects":         "Projects and templates",
		"tasks":            "Tasks",
		"tm":               "Translation memory",
		"terminology":      "Terminology",
		"mt":               "Machine translation and AI",
		"chat":             "AI assistant (chat)",
		"qa":               "Quality assurance",
		"workflow":         "Workflow",
		"general_settings": "General settings",
		"dashboards":       "Dashboards & reporting",
		"integrations":     "Integrations",
		"api":              "API",
		"mcp":              "MCP server",
		"portals":          "Portals",
		"issue_tracker":    "Issue tracker",
		"file_filters":     "File configurations and filters",
		"vendors":          "Vendor management",
		"organization":     "Organization",
		"labels":           "Labels",
		AreaOther:          "Other",
	}
)

// KindSummary is a kind's label, with the severity when set: "Bug (Critical)".
func KindSummary(kind, severity string) string {
	if severity == "" {
		return kindLabels[kind]
	}
	return fmt.Sprintf("%s (%s)", kindLabels[kind], severityLabels[severity])
}

// errPickPriority refuses a report without a known priority.
const errPickPriority = "Pick a priority: Low, Medium or High."

// CheckPriority refuses a priority that is not low, medium or high. A bug, an
// enhancement and a feature request each need one; a tracker takes such a
// report without one only from servers that do not send it.
func CheckPriority(priority string) error {
	if priorityLabels[priority] == "" {
		return httputil.NewClientError(errPickPriority)
	}
	return nil
}

// PriorityLabel is a priority's label: "High"; "" for none.
func PriorityLabel(priority string) string { return priorityLabels[priority] }

// maxDerivedTitle is how long a title made from a report's text may be, in
// characters.
const maxDerivedTitle = 80

// inlineImage is an image in a report's Markdown, such as a pasted screenshot.
var inlineImage = regexp.MustCompile(`!\[[^\]]*\]\([^)]*\)`)

// TitleFromText is a title for a report sent without one: the first words of
// its text, at most maxDerivedTitle characters, ending in "…" when the text
// goes on. Images are left out. "" when the text has no words.
func TitleFromText(text string) string {
	words := strings.Fields(inlineImage.ReplaceAllString(text, " "))
	if len(words) == 0 {
		return ""
	}
	title := []rune(words[0])
	if len(title) > maxDerivedTitle {
		return string(title[:maxDerivedTitle]) + "…"
	}
	for _, w := range words[1:] {
		if len(title)+1+len([]rune(w)) > maxDerivedTitle {
			return string(title) + "…"
		}
		title = append(append(title, ' '), []rune(w)...)
	}
	return string(title)
}

// AreaLabel is an area's label: "Translation memory".
func AreaLabel(area string) string { return areaLabels[area] }

// CheckAreas is a report's areas without repeats, sorted by label; none is
// other. An unknown area is the reporter's mistake. The tracker gets them
// all, and the first also as the one area a tracker before several areas
// reads.
func CheckAreas(areas []string) ([]string, error) {
	out := make([]string, 0, len(areas))
	for _, a := range areas {
		if areaLabels[a] == "" {
			return nil, httputil.NewClientError(fmt.Sprintf("Unknown area %q.", a))
		}
		if !slices.Contains(out, a) {
			out = append(out, a)
		}
	}
	if len(out) == 0 {
		return []string{AreaOther}, nil
	}
	slices.SortFunc(out, func(a, b string) int { return strings.Compare(areaLabels[a], areaLabels[b]) })
	return out, nil
}

// AreasLabel is the areas' labels: "Editor, Translation memory".
func AreasLabel(areas []string) string {
	labels := make([]string, 0, len(areas))
	for _, a := range areas {
		labels = append(labels, areaLabels[a])
	}
	return strings.Join(labels, ", ")
}

// UpdateAreas is an areas change as the tracker takes it: nil (left out)
// changes nothing; an empty list is other. Areas replaces the list; Area is
// the first, for a tracker before several areas. An unknown area goes as it
// is, for the tracker to refuse.
func UpdateAreas(areas []string) (list *[]string, first *string) {
	if areas == nil {
		return nil, nil
	}
	out, err := CheckAreas(areas)
	if err != nil {
		out = areas
	}
	return &out, &out[0]
}

// ViewAreas is an issue's areas as the tracker answers them: Areas, or the
// one Area of a tracker before several areas.
func ViewAreas(v trackerapi.IssueView) []string {
	if len(v.Areas) > 0 {
		return v.Areas
	}
	if v.Area != "" {
		return []string{v.Area}
	}
	return []string{AreaOther}
}
