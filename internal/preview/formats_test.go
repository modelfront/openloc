package preview

import (
	"os"
	"regexp"
	"slices"
	"testing"
)

// The editor offers the preview pane for the formats in PREVIEW_FORMATS; a
// format missing there says "Preview is not supported" though the server
// renders it.
func TestFormats_MatchTheClientList(t *testing.T) {
	src, err := os.ReadFile("../../web/src/api/editor.ts")
	if err != nil {
		t.Fatal(err)
	}
	list := regexp.MustCompile(`PREVIEW_FORMATS: readonly string\[\] = \[([^\]]*)\]`).FindSubmatch(src)
	if list == nil {
		t.Fatal("PREVIEW_FORMATS not found in web/src/api/editor.ts")
	}
	var client []string
	for _, m := range regexp.MustCompile(`'([a-z_]+)'`).FindAllSubmatch(list[1], -1) {
		client = append(client, string(m[1]))
	}
	server := slices.Clone(Formats)
	slices.Sort(client)
	slices.Sort(server)
	if !slices.Equal(client, server) {
		t.Errorf("PREVIEW_FORMATS = %v, preview.Formats = %v", client, server)
	}
}
