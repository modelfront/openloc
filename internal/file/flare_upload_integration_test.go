package file_test

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"openloc/internal/filterprofile"
	"openloc/internal/parser"
	"openloc/internal/testutil"
)

func flareFixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("../parser/testdata/flare/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// A Flare topic is an .htm file: it is stored as a Flare file, read with the
// Flare Default, and its export names the target language and keeps
// everything but the text. Variables and cross-references are tags.
func TestIntegrationFlare_UploadAndExport(t *testing.T) {
	f := newSnapshotFixture(t, "FlareUpload")
	project := testutil.SeedProject(t, f.q, f.tenant.ID, "Printer help", "en", []string{"fr"})
	topic := flareFixture(t, "topic.htm")
	fileID := f.uploadAs(t, project.ID, "Install.htm", "text/html", topic)

	var format string
	if err := f.pool.QueryRow(context.Background(), `SELECT format FROM files WHERE id = $1`, fileID).Scan(&format); err != nil || format != "flare" {
		t.Fatalf("format = %q (%v), want flare", format, err)
	}
	s := snapshotOf(t, f, fileID)
	if !s.Builtin || s.Format != filterprofile.FormatFlare || s.Options.XML == nil || !reflect.DeepEqual(*s.Options.XML, parser.DefaultFlareOptions()) {
		t.Fatalf("snapshot = %+v, want the Flare Default", s)
	}
	want := []string{
		"Install the printer", "Install the printer", "Printer;Setup",
		"Welcome to .", "This guide takes five minutes.",
		"Keep the power cable away from water & heat.",
		"For the paper sizes, see .",
		"Open the Printers page.", "Press .", "Add printer", "Add",
		"More options", "Choose a tray.", "The Pro model has three.",
		"A4", "210 × 297 mm",
	}
	if got := f.sources(t, fileID); !reflect.DeepEqual(got, want) {
		t.Fatalf("segments = %q\nwant %q", got, want)
	}

	out := f.exportRich(t, fileID)
	for _, want := range []string{
		` xml:lang="fr" MadCap:conditions="Default.Online">`,
		`<title>FR:Install the printer</title>`,
		`<p>FR:Welcome to <MadCap:variable name="General.ProductName" />. FR:This guide takes five minutes.</p>`,
		`<p class="note" MadCap:conditions="Default.Print">FR:Keep the <b>power cable</b> away from water &amp; heat.</p>`,
		`<p>FR:For the paper sizes, see <MadCap:xref href="Paper.htm">"Paper sizes" on page 4</MadCap:xref>.</p>`,
		`<p><MadCap:xref href="Safety.htm">See "Safety"</MadCap:xref></p>`,
		`<MadCap:keyword term="FR:Printer;Setup" />`,
		`alt="FR:Add printer" title="FR:Add" />`,
		`<pre>lpadmin -p office -E</pre>`,
		`<p translate="no">ACME-PRN-2000</p>`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("export lacks %s\n%s", want, out)
		}
	}
}

// The other Flare files are known by their extension. A variable set's
// export keeps each variable's cached value in step with its translation.
func TestIntegrationFlare_VariableSet(t *testing.T) {
	f := newSnapshotFixture(t, "FlareVariables")
	project := testutil.SeedProject(t, f.q, f.tenant.ID, "Printer help", "en", []string{"fr"})
	fileID := f.uploadAs(t, project.ID, "General.flvar", "application/octet-stream", flareFixture(t, "general.flvar"))
	if got, want := f.sources(t, fileID), []string{"Acme Printer", "Prints & scans", "Pro"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("segments = %q, want %q", got, want)
	}
	out := f.exportRich(t, fileID)
	for _, want := range []string{
		`EvaluatedDefinition="FR:Acme Printer">FR:Acme Printer</Variable>`,
		`EvaluatedDefinition="FR:Prints &amp; scans">FR:Prints &amp; scans</Variable>`,
		`EvaluatedDefinition="Acme Printer Pro"><MadCap:variable name="General.ProductName" /> FR:Pro</Variable>`,
		`EvaluatedDefinition="yyyy">yyyy</Variable>`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("export lacks %s\n%s", want, out)
		}
	}
}

// A project's Flare configuration decides how its Flare files are read, and
// the export keeps it after the project goes back to the Default. A caller
// can send a pick that does not match what an .htm file is: an HTML pick
// for a topic, or a Flare pick for a web page, is ignored; a pick of any
// other format, or of another organization, is refused.
func TestIntegrationFlare_FileConfiguration(t *testing.T) {
	f := newSnapshotFixture(t, "FlareFilter")
	ctx := testutil.Ctx()
	project := testutil.SeedProject(t, f.q, f.tenant.ID, "Printer help", "en", []string{"fr"})
	svc := filterprofile.NewService(f.q, f.pool)
	o := parser.DefaultFlareOptions()
	o.SkipElements = append(o.SkipElements, "table", "head", "ol", "dropDown")
	o.Attributes = map[string][]string{}
	noTables, err := svc.Create(ctx, f.tenant.ID, 0, filterprofile.Input{Name: "No tables", Format: "flare", Options: &filterprofile.Options{XML: &o}})
	if err != nil {
		t.Fatal(err)
	}
	if err := filterprofile.SetChoices(ctx, f.q, f.tenant.ID, project.SettingsProfileID, map[string]*int64{"flare": &noTables.ID}); err != nil {
		t.Fatal(err)
	}
	topic := flareFixture(t, "topic.htm")
	fileID := f.uploadAs(t, project.ID, "Install.htm", "text/html", topic)
	want := []string{
		"Install the printer", "Welcome to .", "This guide takes five minutes.",
		"Keep the power cable away from water & heat.", "For the paper sizes, see .",
	}
	if got := f.sources(t, fileID); !reflect.DeepEqual(got, want) {
		t.Fatalf("segments = %q\nwant %q", got, want)
	}
	if err := filterprofile.SetChoices(ctx, f.q, f.tenant.ID, project.SettingsProfileID, map[string]*int64{"flare": nil}); err != nil {
		t.Fatal(err)
	}
	out := f.exportRich(t, fileID)
	for _, want := range []string{`<h1>FR:Install the printer<MadCap:keyword term="Printer;Setup" /></h1>`, `<td>A4</td>`, `<title>Install the printer</title>`} {
		if !strings.Contains(out, want) {
			t.Errorf("export lacks %s\n%s", want, out)
		}
	}

	uploadFile := func(name, content string, pick int64) (int, int64) {
		rec := testutil.DoMultipartUpload(t, f.router, fmt.Sprintf("/api/projects/%d/files", project.ID), name, []byte(content),
			map[string]string{"filter_profile_id": strconv.FormatInt(pick, 10)}, f.owner.ID, f.tenant.ID, "")
		if rec.Code != http.StatusCreated {
			return rec.Code, 0
		}
		return rec.Code, uploadID(t, rec)
	}
	upload := func(name string, pick int64) (int, int64) { return uploadFile(name, string(topic), pick) }
	htmlProfile, err := svc.Create(ctx, f.tenant.ID, 0, filterprofile.Input{Name: "Web pages", Format: "html", Options: &filterprofile.Options{}})
	if err != nil {
		t.Fatal(err)
	}
	code, id := upload("Paper.htm", htmlProfile.ID)
	if code != http.StatusCreated {
		t.Fatalf("a topic with an HTML pick: status = %d, want 201", code)
	}
	if s := snapshotOf(t, f, id); !s.Builtin || s.Format != filterprofile.FormatFlare {
		t.Errorf("a topic with an HTML pick was read with %+v, want the Flare Default", s)
	}
	jsonProfile, err := svc.Create(ctx, f.tenant.ID, 0, filterprofile.Input{Name: "Strings", Format: "json_i18n", Options: &filterprofile.Options{}})
	if err != nil {
		t.Fatal(err)
	}
	if code, _ := upload("Ink.htm", jsonProfile.ID); code != http.StatusBadRequest {
		t.Errorf("a topic with a JSON pick: status = %d, want 400", code)
	}
	// A Flare pick is taken as it is.
	code, id = upload("Trays.htm", noTables.ID)
	if code != http.StatusCreated {
		t.Fatalf("a topic with a Flare pick: status = %d, want 201", code)
	}
	if s := snapshotOf(t, f, id); s.ID != noTables.ID {
		t.Errorf("a topic with a Flare pick was read with %+v, want %d", s, noTables.ID)
	}
	// Another organization's HTML configuration is not a pick of this one.
	other := testutil.SeedTenant(t, f.q, "FlareFilterOther")
	theirs, err := svc.Create(ctx, other.ID, 0, filterprofile.Input{Name: "Theirs", Format: "html", Options: &filterprofile.Options{}})
	if err != nil {
		t.Fatal(err)
	}
	if code, _ := upload("Safety.htm", theirs.ID); code != http.StatusBadRequest {
		t.Errorf("a topic with another organization's HTML pick: status = %d, want 400", code)
	}

	// A web page with a Flare pick is read as HTML, with the project's HTML
	// configuration.
	page := `<html><body><p>Opening hours</p></body></html>`
	code, id = uploadFile("Hours.htm", page, noTables.ID)
	if code != http.StatusCreated {
		t.Fatalf("a web page with a Flare pick: status = %d, want 201", code)
	}
	if s := snapshotOf(t, f, id); s.Format != filterprofile.FormatHTML {
		t.Errorf("a web page with a Flare pick was read with %+v, want an HTML configuration", s)
	}
	theirFlare, err := svc.Create(ctx, other.ID, 0, filterprofile.Input{Name: "Their topics", Format: "flare", Options: &filterprofile.Options{XML: &o}})
	if err != nil {
		t.Fatal(err)
	}
	if code, _ := uploadFile("Map.htm", page, theirFlare.ID); code != http.StatusBadRequest {
		t.Errorf("a web page with another organization's Flare pick: status = %d, want 400", code)
	}
}
