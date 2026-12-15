package pipeline

import (
	"context"
	"strings"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/parser"
)

// An SVG export writes the stored rich text, so each line's <tspan> comes back
// with its position, and drops editor formatting, which SVG text has no
// markup for.
func TestExportFile_SVGLinesAndFormatting(t *testing.T) {
	upload := []byte(`<svg xmlns="http://www.w3.org/2000/svg"><text x="20" y="80">` +
		`<tspan x="0" y="0">The frame keeps the warmth </tspan><tspan x="0" y="16.8">inside the house.</tspan></text></svg>`)
	segs, err := parser.SVG{}.Parse(upload)
	if err != nil {
		t.Fatal(err)
	}
	if len(segs) != 1 || !strings.Contains(segs[0].RichText, `<g id="2" ctype="x-xml-tspan"`) {
		t.Fatalf("source segments %+v", segs)
	}

	const tenantID, fileID = 1, 1
	mq := newMockQuerier()
	mq.addFileProject(fileID, 1, nil, "en", []string{"de"})
	file := mq.files[fileID]
	file.Format = db.FileFormatSvg
	file.Name = "sticker.svg"
	mq.files[fileID] = file
	key, text := segs[0].Key, "Der Rahmen hält die Wärme im Haus."
	rich := `<g id="1" ctype="x-xml-tspan"><strong>Der Rahmen</strong> hält </g><g id="2" ctype="x-xml-tspan">die Wärme im Haus.</g>`
	mq.approvedForExport[fileLangKey(fileID, "de")] = []db.ListApprovedForExportRow{
		{SegmentKey: &key, ActiveText: &text, ActiveRichText: &rich, Status: "approved"},
	}
	svc := NewService(mq, &passthroughTxRunner{q: mq}, memStorage(upload))

	out, name, err := svc.ExportFile(context.Background(), tenantID, fileID, "de")
	if err != nil {
		t.Fatalf("ExportFile: %v", err)
	}
	if name != "sticker.svg" {
		t.Errorf("name = %q", name)
	}
	want := `<text x="20" y="80"><tspan x="0" y="0">Der Rahmen hält </tspan><tspan x="0" y="16.8">die Wärme im Haus.</tspan></text>`
	if !strings.Contains(string(out), want) {
		t.Errorf("export lacks %s\n%s", want, out)
	}
	if strings.Contains(string(out), "strong") {
		t.Error("editor formatting reached the drawing")
	}
}
