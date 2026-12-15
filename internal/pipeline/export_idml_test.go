package pipeline

import (
	"context"
	"strings"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/parser"
	it "openloc/internal/parser/idmltest"
	pt "openloc/internal/parser/pptxtest"
)

// An InDesign export writes the stored rich text, so a chip brings back its
// run's formatting, and drops editor formatting, which has no place in a
// layout.
func TestExportFile_IDMLChipsAndFormatting(t *testing.T) {
	upload := it.Build(it.Doc{
		Spreads: []string{it.TextFrame("tf1", "u1", it.DefaultLayer, "")},
		Stories: []it.Story{{Self: "u1", Body: it.PSR("$ID/NormalParagraphStyle",
			it.CSR("", it.Content("Click ")),
			it.CSR(`FontStyle="Bold"`, it.Content("Save")),
			it.CSR("", it.Content(" now")),
		)}},
	})
	segs, err := parser.IDML{}.Parse(upload)
	if err != nil {
		t.Fatal(err)
	}
	if segs[0].RichText != `Click <g id="1" ctype="bold">Save</g> now` {
		t.Fatalf("source rich text %q", segs[0].RichText)
	}

	const tenantID, fileID = 1, 1
	mq := newMockQuerier()
	mq.addFileProject(fileID, 1, nil, "en", []string{"fr-ca"})
	file := mq.files[fileID]
	file.Format = db.FileFormatIdml
	file.Name = "brochure.idml"
	mq.files[fileID] = file
	key, text := segs[0].Key, "Cliquez Enregistrer maintenant"
	rich := `<strong>Cliquez</strong> <g id="1" ctype="bold">Enregistrer</g> maintenant`
	mq.approvedForExport[fileLangKey(fileID, "fr-ca")] = []db.ListApprovedForExportRow{
		{SegmentKey: &key, ActiveText: &text, ActiveRichText: &rich, Status: "approved"},
	}
	svc := NewService(mq, &passthroughTxRunner{q: mq}, memStorage(upload))

	out, name, err := svc.ExportFile(context.Background(), tenantID, fileID, "fr-ca")
	if err != nil {
		t.Fatalf("ExportFile: %v", err)
	}
	if name != "brochure.idml" {
		t.Errorf("name = %q", name)
	}
	story := pt.ReadPart(t, out, it.StoryPart("u1"))
	want := `<Content>Cliquez </Content></CharacterStyleRange><CharacterStyleRange AppliedCharacterStyle="CharacterStyle/$ID/[No character style]" FontStyle="Bold"><Content>Enregistrer</Content>`
	if !strings.Contains(story, want) {
		t.Errorf("story is missing %s\n%s", want, story)
	}
	if strings.Contains(story, "strong") {
		t.Error("editor formatting reached the story")
	}
}
