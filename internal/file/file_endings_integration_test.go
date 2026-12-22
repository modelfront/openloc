package file_test

// A file configuration's extra file endings let an upload OpenLoc does not
// know by its ending (.arb, .pxml, .properties) be read in the
// configuration's format, with that configuration, and exported in its own
// form. Endings belong to one organization only.

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"openloc/internal/filterprofile"
	"openloc/internal/parser"
	"openloc/internal/testutil"
)

func TestIntegrationUploadByFileEnding(t *testing.T) {
	f := newSnapshotFixture(t, "FileEndings")
	ctx := testutil.Ctx()
	svc := filterprofile.NewService(f.q, f.pool)
	off := false
	endings := func(e ...string) *[]string { return &e }

	arb, err := svc.Create(ctx, f.tenant.ID, 0, filterprofile.Input{Name: "ARB", Format: "json_i18n",
		Options: &filterprofile.Options{InlineHTML: &off, JSON: &parser.JSONOptions{ExcludeKeys: []string{"^@"}}}, Extensions: endings(".arb")})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(ctx, f.tenant.ID, 0, filterprofile.Input{Name: "PXML", Format: "xml",
		Options: &filterprofile.Options{XML: &parser.XMLOptions{}}, Extensions: endings("PXML")}); err != nil {
		t.Fatal(err)
	}
	props, err := svc.Create(ctx, f.tenant.ID, 0, filterprofile.Input{Name: "Properties", Format: "txt",
		Options: &filterprofile.Options{TagPatterns: []parser.TagPattern{{Name: "Key", Pattern: `^[^=]+=`}}}, Extensions: endings(".properties")})
	if err != nil {
		t.Fatal(err)
	}
	project := testutil.SeedProject(t, f.q, f.tenant.ID, "Endings", "en", []string{"fr"})
	format := func(t *testing.T, fileID int64) string {
		t.Helper()
		var got string
		if err := f.pool.QueryRow(ctx, `SELECT format::text FROM files WHERE id = $1`, fileID).Scan(&got); err != nil {
			t.Fatal(err)
		}
		return got
	}

	t.Run("arb_reads_as_json_with_its_configuration", func(t *testing.T) {
		const src = `{"@@locale": "en", "title": "Use <b>bold</b> here {n}", "@title": {"description": "Shown on top", "placeholders": {"n": {"type": "String"}}}}`
		id := f.uploadAs(t, project.ID, "app_en.arb", "application/octet-stream", src)
		if got := format(t, id); got != "json_i18n" {
			t.Errorf("format = %s, want json_i18n", got)
		}
		var snapID int64
		if err := f.pool.QueryRow(ctx, `SELECT (filter_profile->>'id')::bigint FROM files WHERE id = $1`, id).Scan(&snapID); err != nil {
			t.Fatal(err)
		}
		if snapID != arb.ID {
			t.Errorf("snapshot id = %d, want the ARB configuration %d", snapID, arb.ID)
		}
		// The ARB configuration reads strings as plain text: the tags stay text.
		if mode, _ := fileMode(t, f.q, id); mode {
			t.Error("files.inline_html = true, want the ARB configuration's plain text")
		}
		// The configuration leaves out the keys that start with @: the
		// metadata is no segment and comes back as it was.
		if got := strings.Join(f.sources(t, id), "|"); got != "Use <b>bold</b> here {n}" {
			t.Errorf("sources = %q, want the message only", got)
		}
		want := strings.Replace(src, `"Use <b>bold</b> here {n}"`, `"FR:Use <b>bold</b> here {n}"`, 1)
		if out := f.export(t, id); out != want {
			t.Errorf("export = %s, want %s", out, want)
		}
	})

	t.Run("pxml_reads_as_xml", func(t *testing.T) {
		id := f.uploadAs(t, project.ID, "Catalog.PXML", "application/xml", `<?xml version="1.0"?><catalog><item>Red chair</item></catalog>`)
		if got := format(t, id); got != "xml" {
			t.Errorf("format = %s, want xml", got)
		}
		if out := f.export(t, id); !strings.Contains(out, "<item>FR:Red chair</item>") {
			t.Errorf("export = %s, want the XML with the translation", out)
		}
	})

	t.Run("properties_reads_as_text_with_its_patterns", func(t *testing.T) {
		id := f.uploadAs(t, project.ID, "messages.properties", "text/plain", "greeting=Hello there\nfarewell=Goodbye\n")
		if got := format(t, id); got != "txt" {
			t.Errorf("format = %s, want txt", got)
		}
		if got := strings.Join(f.sources(t, id), "|"); got != "Hello there|Goodbye" {
			t.Errorf("sources = %q, want the values without their keys", got)
		}
		// Each key is a tag at the start of its translation ("FR:" + the
		// source's rich text), and comes back as written.
		if out := f.exportRich(t, id); out != "FR:greeting=Hello there\nFR:farewell=Goodbye\n" {
			t.Errorf("export = %q, want each line's key back", out)
		}
	})

	// An ending OpenLoc learns to read after an organization stored it keeps
	// the organization's configuration: its files never change format
	// silently. A row for a known ending is what such a stored row looks like.
	t.Run("a_stored_ending_wins_over_one_openloc_reads", func(t *testing.T) {
		if _, err := f.pool.Exec(ctx, `INSERT INTO filter_profile_extensions (tenant_id, extension, filter_profile_id) VALUES ($1, '.md', $2)`, f.tenant.ID, props.ID); err != nil {
			t.Fatal(err)
		}
		id := f.uploadAs(t, project.ID, "keys.md", "text/markdown", "title=Hello there\n")
		if got := format(t, id); got != "txt" {
			t.Errorf("format = %s, want the organization's txt configuration", got)
		}
		if got := strings.Join(f.sources(t, id), "|"); got != "Hello there" {
			t.Errorf("sources = %q, want the value read with the configuration's key pattern", got)
		}
		// The configuration still saves with the ending it has.
		cur, err := svc.Get(ctx, f.tenant.ID, props.ID)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.Update(ctx, f.tenant.ID, props.ID, filterprofile.Input{Name: cur.Name, Options: &cur.Options, Extensions: &cur.Extensions, UpdatedAt: &cur.UpdatedAt}); err != nil {
			t.Errorf("saving the configuration with its stored ending: %v", err)
		}
		// A new known ending is still refused.
		cur, err = svc.Get(ctx, f.tenant.ID, props.ID)
		if err != nil {
			t.Fatal(err)
		}
		more := append([]string{".json"}, cur.Extensions...)
		if _, err := svc.Update(ctx, f.tenant.ID, props.ID, filterprofile.Input{Name: cur.Name, Options: &cur.Options, Extensions: &more, UpdatedAt: &cur.UpdatedAt}); err == nil {
			t.Error("a new known ending was accepted")
		}
	})

	t.Run("upload_pick_wins_over_the_ending", func(t *testing.T) {
		def, err := f.q.GetDefaultFilterProfile(ctx, "json_i18n")
		if err != nil {
			t.Fatal(err)
		}
		rec := testutil.DoMultipartUpload(t, f.router, fmt.Sprintf("/api/projects/%d/files", project.ID), "picked.arb",
			[]byte(taggedJSON), map[string]string{"filter_profile_id": strconv.FormatInt(def.ID, 10)}, f.owner.ID, f.tenant.ID, "")
		testutil.AssertStatus(t, rec, http.StatusCreated)
		if mode, _ := fileMode(t, f.q, uploadID(t, rec)); !mode {
			t.Error("files.inline_html = false, want the picked JSON Default")
		}
	})

	t.Run("other_tenant_does_not_know_the_ending", func(t *testing.T) {
		other := testutil.SeedTenant(t, f.q, "FileEndingsOther")
		user := testutil.SeedUser(t, f.q, other.ID, "u@file-endings-other.test", "pass")
		theirs := testutil.SeedProject(t, f.q, other.ID, "Theirs", "en", []string{"fr"})
		rec := testutil.DoFileUpload(t, f.router, fmt.Sprintf("/api/projects/%d/files", theirs.ID), "app_en.arb", "application/octet-stream", `{"a": "b"}`, user.ID, other.ID)
		assertUnsupported(t, rec)
		// With its own .arb configuration, of another format, it reads its own.
		txt, err := svc.Create(ctx, other.ID, 0, filterprofile.Input{Name: "ARB as text", Format: "txt", Options: &filterprofile.Options{}, Extensions: endings(".arb")})
		if err != nil {
			t.Fatal(err)
		}
		rec = testutil.DoFileUpload(t, f.router, fmt.Sprintf("/api/projects/%d/files", theirs.ID), "app_en.arb", "application/octet-stream", `{"a": "b"}`, user.ID, other.ID)
		testutil.AssertStatus(t, rec, http.StatusCreated)
		var gotFormat string
		var gotProfile int64
		if err := f.pool.QueryRow(ctx, `SELECT format::text, (filter_profile->>'id')::bigint FROM files WHERE id = $1`, uploadID(t, rec)).Scan(&gotFormat, &gotProfile); err != nil {
			t.Fatal(err)
		}
		if gotFormat != "txt" || gotProfile != txt.ID {
			t.Errorf("the other organization's .arb is %s with configuration %d, want txt with its own %d", gotFormat, gotProfile, txt.ID)
		}
	})

	t.Run("deleted_configuration_frees_the_ending", func(t *testing.T) {
		if err := svc.Delete(ctx, f.tenant.ID, arb.ID); err != nil {
			t.Fatal(err)
		}
		rec := testutil.DoFileUpload(t, f.router, fmt.Sprintf("/api/projects/%d/files", project.ID), "late.arb", "application/octet-stream", `{"a": "b"}`, f.owner.ID, f.tenant.ID)
		assertUnsupported(t, rec)
	})
}

// assertUnsupported checks that an upload was refused because OpenLoc does not
// know its format, not for another reason that is also a 400.
func assertUnsupported(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	testutil.AssertStatus(t, rec, http.StatusBadRequest)
	if body := rec.Body.String(); !strings.Contains(body, "unsupported file format") {
		t.Errorf("refusal = %s, want the unsupported-format message", body)
	}
}

// The inspect step before an upload reads a file by the configuration that
// names its ending: a .pxml is generic XML, with that configuration's limit.
func TestIntegrationInspectByFileEnding(t *testing.T) {
	f := newSnapshotFixture(t, "InspectEndings")
	ctx := testutil.Ctx()
	if _, err := filterprofile.NewService(f.q, f.pool).Create(ctx, f.tenant.ID, 0, filterprofile.Input{Name: "PXML", Format: "xml",
		Options: &filterprofile.Options{XML: &parser.XMLOptions{Limit: parser.XMLLimit{Kind: "attribute", Name: "maxlen"}}},
		Extensions: &[]string{".pxml"}}); err != nil {
		t.Fatal(err)
	}
	project := testutil.SeedProject(t, f.q, f.tenant.ID, "Inspect", "en", []string{"fr"})
	rec := testutil.DoMultipartUpload(t, f.router, fmt.Sprintf("/api/projects/%d/files/inspect", project.ID), "c.pxml",
		[]byte(`<?xml version="1.0"?><c><item maxlen="10">Chair</item></c>`), nil, f.owner.ID, f.tenant.ID, "")
	testutil.AssertStatus(t, rec, http.StatusOK)
	if body := rec.Body.String(); !strings.Contains(body, "maxlen") {
		t.Errorf("inspect = %s, want the configuration's limit attribute", body)
	}
}
