package file_test

import (
	"reflect"
	"strings"
	"testing"

	"openloc/internal/filterprofile"
	"openloc/internal/parser"
	"openloc/internal/testutil"
)

// An SVG uploaded under an SVG file configuration is read with its skip
// elements, do-not-translate markers, title-and-description switch and tag
// patterns, and the export keeps them after the project goes back to the
// Default.
func TestIntegrationSVGFilterProfile_UploadAndExport(t *testing.T) {
	f := newSnapshotFixture(t, "SVGFilter")
	ctx := testutil.Ctx()
	project := testutil.SeedProject(t, f.q, f.tenant.ID, "Artwork", "en", []string{"fr"})
	profile, err := filterprofile.NewService(f.q, f.pool).Create(ctx, f.tenant.ID, 0, filterprofile.Input{Name: "Brand artwork", Format: "svg", Options: &filterprofile.Options{
		SVG: &parser.SVGOptions{
			SkipElements: []string{"g"},
			NoTranslate:  []parser.XMLAttrValue{{Name: "class", Value: "brand"}},
			TitleAndDesc: false,
		},
		TagPatterns: []parser.TagPattern{{Name: "Code", Pattern: `[A-Z]{2}-[0-9]{4}`}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if err := filterprofile.SetChoices(ctx, f.q, f.tenant.ID, project.SettingsProfileID, map[string]*int64{"svg": &profile.ID}); err != nil {
		t.Fatal(err)
	}
	drawing := `<svg xmlns="http://www.w3.org/2000/svg"><title>Brochure</title>` +
		`<text x="0" y="10">Order AB-1234</text>` +
		`<g><text x="0" y="20">Small print</text></g>` +
		`<text x="0" y="30" class="brand">ACME</text></svg>`
	fileID := f.uploadAs(t, project.ID, "artwork.svg", "image/svg+xml", drawing)
	if got, want := f.sources(t, fileID), []string{"Order "}; !reflect.DeepEqual(got, want) {
		t.Fatalf("segments = %q, want %q", got, want)
	}

	if err := filterprofile.SetChoices(ctx, f.q, f.tenant.ID, project.SettingsProfileID, map[string]*int64{"svg": nil}); err != nil {
		t.Fatal(err)
	}
	out := f.exportRich(t, fileID)
	for _, want := range []string{`>FR:Order AB-1234</text>`, "<title>Brochure</title>", ">Small print<", ">ACME<"} {
		if !strings.Contains(out, want) {
			t.Errorf("export lacks %q:\n%s", want, out)
		}
	}
}
