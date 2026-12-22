package file_test

import (
	"reflect"
	"strings"
	"testing"

	"openloc/internal/filterprofile"
	"openloc/internal/parser"
	"openloc/internal/parser/idmltest"
	"openloc/internal/testutil"
)

// An InDesign file gets the InDesign Default, which reads parent pages. One
// uploaded under a configuration without parent pages leaves their text out
// of the segments, and the export keeps it in the source language after the
// project goes back to the Default.
func TestIntegrationIDMLFilterProfile_ParentPages(t *testing.T) {
	f := newSnapshotFixture(t, "IDMLFilter")
	ctx := testutil.Ctx()
	project := testutil.SeedProject(t, f.q, f.tenant.ID, "Brochure", "en", []string{"fr"})
	doc := string(idmltest.Build(idmltest.ParentPagesDoc()))

	byDefault := f.uploadAs(t, project.ID, "default.idml", "application/octet-stream", doc)
	if s := snapshotOf(t, f, byDefault); !s.Builtin || s.Format != filterprofile.FormatIDML || s.Options.IDML == nil || !s.Options.IDML.ParentPages {
		t.Fatalf("snapshot = %+v, want the InDesign Default", s)
	}
	if got := f.sources(t, byDefault); !reflect.DeepEqual(got, idmltest.ParentPagesAll) {
		t.Fatalf("Default segments = %q, want %q", got, idmltest.ParentPagesAll)
	}

	profile, err := filterprofile.NewService(f.q, f.pool).Create(ctx, f.tenant.ID, 0, filterprofile.Input{Name: "No parent pages", Format: "idml",
		Options: &filterprofile.Options{IDML: &parser.IDMLOptions{ParentPages: false}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := filterprofile.SetChoices(ctx, f.q, f.tenant.ID, project.SettingsProfileID, map[string]*int64{"idml": &profile.ID}); err != nil {
		t.Fatal(err)
	}
	fileID := f.uploadAs(t, project.ID, "brochure.idml", "application/octet-stream", doc)
	if got := f.sources(t, fileID); !reflect.DeepEqual(got, idmltest.ParentPagesSkipped) {
		t.Fatalf("segments = %q, want %q", got, idmltest.ParentPagesSkipped)
	}

	if err := filterprofile.SetChoices(ctx, f.q, f.tenant.ID, project.SettingsProfileID, map[string]*int64{"idml": nil}); err != nil {
		t.Fatal(err)
	}
	segs, err := parser.IDML{}.Parse([]byte(f.exportRich(t, fileID)))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, s := range segs {
		got = append(got, s.Text)
	}
	want := []string{"FR:Body text.", "FR:Header", "Designer note.", "Lorem ipsum.", "FR:Unplaced"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("exported texts = %q\nwant %q", strings.Join(got, "|"), strings.Join(want, "|"))
	}
}
