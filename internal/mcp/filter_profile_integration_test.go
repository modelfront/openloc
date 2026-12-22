package mcp_test

// Filter profiles through the MCP project settings and template tools: each
// write is checked in the database and read back by the tool. inline_html,
// the older switch, still picks the string formats' built-ins.

import (
	"context"
	"reflect"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/filterprofile"
	"openloc/internal/mcp"
	"openloc/internal/parser"
	"openloc/internal/testutil"
)

func TestIntegrationMCPFilterProfiles(t *testing.T) {
	c := newConfigFixture(t)
	ctx := context.Background()
	plainJSON := testutil.BuiltinFilterProfile(t, c.q, "builtin:json_i18n-plain@1")
	plainXLSX := testutil.BuiltinFilterProfile(t, c.q, "builtin:xlsx-plain@1")
	type settingsOut struct {
		FilterProfiles []filterprofile.Choice `json:"filter_profiles"`
	}

	// A project's configuration per format comes from its template or the
	// organization: the settings tool takes none and still reports it.
	t.Run("project_settings_refuse_a_pick", func(t *testing.T) {
		pid := c.projectA.ID
		for name, args := range map[string]map[string]any{
			"filter_profile_ids": {"project_id": pid, "filter_profile_ids": map[string]any{"json_i18n": plainJSON}},
			"inline_html":        {"project_id": pid, "inline_html": false},
		} {
			if isErr, text := callTool(t, c.asManager(t), "openloc_update_project_settings", args, nil); !isErr {
				t.Errorf("%s: accepted (%s), want refused", name, text)
			}
		}
		if got := testutil.FilterChoices(t, c.q, c.projectA.SettingsProfileID); len(got) != 0 {
			t.Errorf("stored %v after refused calls, want none", got)
		}
		if err := filterprofile.SetChoices(ctx, c.q, c.tenantA.ID, c.projectA.SettingsProfileID, map[string]*int64{"xlsx": &plainXLSX}); err != nil {
			t.Fatal(err)
		}
		var out settingsOut
		if isErr, text := callTool(t, c.asManager(t), "openloc_get_project_settings", map[string]any{"project_id": pid}, &out); isErr {
			t.Fatalf("get_project_settings: %s", text)
		}
		if got := testutil.ChoiceIDs(out.FilterProfiles)["xlsx"]; got != plainXLSX {
			t.Errorf("get returned xlsx = %d, want %d", got, plainXLSX)
		}
		if err := filterprofile.SetChoices(ctx, c.q, c.tenantA.ID, c.projectA.SettingsProfileID, map[string]*int64{"xlsx": nil}); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("templates", func(t *testing.T) {
		c.refresh(t)
		var created struct {
			TemplateID     int64                  `json:"template_id"`
			FilterProfiles []filterprofile.Choice `json:"filter_profiles"`
		}
		if isErr, text := callTool(t, c.asManager(t), "openloc_create_template", map[string]any{
			"name": "Plain strings", "filter_profile_ids": map[string]any{"xlsx": plainXLSX},
			"workflow_id": testutil.LibraryWorkflow(t, c.q, c.tenantA.ID),
		}, &created); isErr {
			t.Fatalf("create_template: %s", text)
		}
		if got := testutil.ChoiceIDs(created.FilterProfiles)["xlsx"]; got != plainXLSX {
			t.Errorf("create_template returned xlsx = %d, want %d", got, plainXLSX)
		}
		tmpl, err := c.q.GetTemplate(ctx, db.GetTemplateParams{ID: created.TemplateID, TenantID: c.tenantA.ID})
		if err != nil {
			t.Fatal(err)
		}
		if got := testutil.FilterChoices(t, c.q, tmpl.SettingsProfileID)["xlsx"]; got != plainXLSX {
			t.Errorf("create_template stored xlsx = %d, want %d", got, plainXLSX)
		}
		if isErr, text := confirmedCall(t, c.asManager(t), "openloc_update_template", map[string]any{
			"template_id": created.TemplateID, "filter_profile_ids": map[string]any{"xlsx": 0},
		}, nil); isErr {
			t.Fatalf("update_template: %s", text)
		}
		var got settingsOut
		if isErr, text := callTool(t, c.asManager(t), "openloc_get_template", map[string]any{"template_id": created.TemplateID}, &got); isErr {
			t.Fatalf("get_template: %s", text)
		}
		if _, ok := testutil.ChoiceIDs(got.FilterProfiles)["xlsx"]; ok {
			t.Errorf("get_template after 0 returned %v, want no xlsx pick", got.FilterProfiles)
		}
	})

	t.Run("inline_html_on_template_tools", func(t *testing.T) {
		c.refresh(t)
		var created struct {
			TemplateID int64 `json:"template_id"`
		}
		if isErr, text := callTool(t, c.asManager(t), "openloc_create_template", map[string]any{
			"name": "Plain via inline_html", "inline_html": false, "workflow_id": testutil.LibraryWorkflow(t, c.q, c.tenantA.ID),
		}, &created); isErr {
			t.Fatalf("create_template: %s", text)
		}
		tmpl, err := c.q.GetTemplate(ctx, db.GetTemplateParams{ID: created.TemplateID, TenantID: c.tenantA.ID})
		if err != nil {
			t.Fatal(err)
		}
		if got := testutil.FilterChoices(t, c.q, tmpl.SettingsProfileID); got["json_i18n"] != plainJSON || got["xlsx"] != plainXLSX {
			t.Errorf("create_template inline_html false stored %v, want the plain built-ins", got)
		}
		if isErr, text := confirmedCall(t, c.asManager(t), "openloc_update_template", map[string]any{
			"template_id": created.TemplateID, "inline_html": true,
		}, nil); isErr {
			t.Fatalf("update_template: %s", text)
		}
		if got := testutil.FilterChoices(t, c.q, tmpl.SettingsProfileID); len(got) != 0 {
			t.Errorf("update_template inline_html true left %v, want every Default", got)
		}
	})

	t.Run("org_default", func(t *testing.T) {
		c.refresh(t)
		cfgMustRefuse(t, c.asReadOnly(t), "openloc_set_filter_profile_default", map[string]any{"format": "json_i18n", "profile_id": plainJSON}, "write access")
		var set mcp.FilterProfileDefaults
		if isErr, text := callTool(t, c.asManager(t), "openloc_set_filter_profile_default", map[string]any{
			"format": "json_i18n", "profile_id": plainJSON,
		}, &set); isErr {
			t.Fatalf("set_filter_profile_default: %s", text)
		}
		if len(set.Defaults) != 1 || set.Defaults[0].ProfileID != plainJSON {
			t.Fatalf("set_filter_profile_default returned %+v", set.Defaults)
		}
		t.Cleanup(func() {
			if err := filterprofile.SetOrgDefault(ctx, c.q, c.tenantA.ID, 0, "json_i18n", nil); err != nil {
				t.Error(err)
			}
		})
		var created struct {
			TemplateID int64 `json:"template_id"`
		}
		if isErr, text := callTool(t, c.asManager(t), "openloc_create_template", map[string]any{
			"name": "Defaulted", "workflow_id": testutil.LibraryWorkflow(t, c.q, c.tenantA.ID),
		}, &created); isErr {
			t.Fatalf("create_template: %s", text)
		}
		tmpl, err := c.q.GetTemplate(ctx, db.GetTemplateParams{ID: created.TemplateID, TenantID: c.tenantA.ID})
		if err != nil {
			t.Fatal(err)
		}
		if got := testutil.FilterChoices(t, c.q, tmpl.SettingsProfileID)["json_i18n"]; got != plainJSON {
			t.Errorf("a template created without picks stored json_i18n = %d, want the org default %d", got, plainJSON)
		}
	})
}

// Filter profile tools over the real protocol: every member reads; managers
// create, edit and delete, with the guarded two-call confirm; built-ins stay
// read-only; another tenant's profile is not found.
func TestIntegrationMCPFilterProfileTools(t *testing.T) {
	c := newConfigFixture(t)
	asLinguist := connect(t, c.url, writeToken(t, c.fixture, c.tenantA.ID, c.linguistA.ID))

	var list mcp.FilterProfileList
	if isErr, text := callTool(t, asLinguist, "openloc_list_filter_profiles", map[string]any{"format": "xlsx"}, &list); isErr {
		t.Fatalf("list as a linguist: %s", text)
	}
	var xlsxDefault int64
	for _, p := range list.Profiles {
		if p.Format != "xlsx" {
			t.Errorf("an xlsx list holds %+v", p)
		}
		if p.BuiltinKey == "builtin:xlsx-default@1" {
			xlsxDefault = p.ProfileID
		}
	}
	if xlsxDefault == 0 {
		t.Fatalf("no xlsx Default in %+v", list.Profiles)
	}
	cfgMustRefuse(t, c.asReadOnly(t), "openloc_create_filter_profile", map[string]any{"name": "x", "from_profile_id": xlsxDefault}, "write access")

	var created mcp.FilterProfileDetail
	if isErr, text := callTool(t, c.asManager(t), "openloc_create_filter_profile", map[string]any{
		"name": "Column B", "from_profile_id": xlsxDefault, "options": map[string]any{"xlsx": map[string]any{"columns": []string{"b"}, "target_columns": []map[string]string{{"language": "fr", "column": "c"}}, "context_column": "d", "limit_column": "e"}},
	}, &created); isErr {
		t.Fatalf("create: %s", text)
	}
	if created.Format != "xlsx" || created.Options.XLSX == nil || len(created.Options.XLSX.Columns) != 1 || created.Options.XLSX.Columns[0] != "B" ||
		len(created.Options.XLSX.TargetColumns) != 1 || created.Options.XLSX.TargetColumns[0] != (parser.XLSXTargetColumn{Language: "fr", Column: "C"}) ||
		created.Options.XLSX.ContextColumn != "D" || created.Options.XLSX.LimitColumn != "E" {
		t.Errorf("created = %+v", created)
	}
	// An SVG configuration takes its own options through the tool.
	var svgProfile mcp.FilterProfileDetail
	if isErr, text := callTool(t, c.asManager(t), "openloc_create_filter_profile", map[string]any{
		"name": "Artwork", "format": "svg", "options": map[string]any{"svg": map[string]any{
			"skip_elements": []string{"g"}, "no_translate": []map[string]string{{"name": "class", "value": "logo"}}, "title_and_desc": false,
		}},
	}, &svgProfile); isErr {
		t.Fatalf("create svg: %s", text)
	}
	if want := (parser.SVGOptions{SkipElements: []string{"g"}, NoTranslate: []parser.XMLAttrValue{{Name: "class", Value: "logo"}}}); svgProfile.Format != "svg" ||
		svgProfile.Options.SVG == nil || !reflect.DeepEqual(*svgProfile.Options.SVG, want) {
		t.Errorf("created svg = %+v, want options %+v", svgProfile, want)
	}
	// A JSON configuration takes its key patterns through the tool.
	var jsonProfile mcp.FilterProfileDetail
	if isErr, text := callTool(t, c.asManager(t), "openloc_create_filter_profile", map[string]any{
		"name": "ARB metadata left out", "format": "json_i18n", "options": map[string]any{"json": map[string]any{"exclude_keys": []string{"^@"}}},
	}, &jsonProfile); isErr {
		t.Fatalf("create json: %s", text)
	}
	if jsonProfile.Options.JSON == nil || !reflect.DeepEqual(jsonProfile.Options.JSON.ExcludeKeys, []string{"^@"}) {
		t.Errorf("created json = %+v, want exclude_keys [^@]", jsonProfile.Options)
	}
	// An InDesign configuration can leave parent pages out; left out, they are translated.
	var idmlProfile mcp.FilterProfileDetail
	if isErr, text := callTool(t, c.asManager(t), "openloc_create_filter_profile", map[string]any{
		"name": "No parent pages", "format": "idml", "options": map[string]any{"idml": map[string]any{"parent_pages": false}},
	}, &idmlProfile); isErr {
		t.Fatalf("create idml: %s", text)
	}
	if idmlProfile.Format != "idml" || idmlProfile.Options.IDML == nil || idmlProfile.Options.IDML.ParentPages {
		t.Errorf("created idml = %+v, want parent pages off", idmlProfile)
	}
	var idmlDefault mcp.FilterProfileDetail
	if isErr, text := callTool(t, c.asManager(t), "openloc_create_filter_profile", map[string]any{"name": "Brochures", "format": "idml", "options": map[string]any{}}, &idmlDefault); isErr {
		t.Fatalf("create idml with no options: %s", text)
	}
	if idmlDefault.Options.IDML == nil || !idmlDefault.Options.IDML.ParentPages {
		t.Errorf("created idml with no options = %+v, want parent pages on", idmlDefault.Options.IDML)
	}
	// A MadCap Flare configuration holds XML options; left out, they are Flare's defaults.
	var flareProfile mcp.FilterProfileDetail
	if isErr, text := callTool(t, c.asManager(t), "openloc_create_filter_profile", map[string]any{"name": "Help topics", "format": "flare", "options": map[string]any{}}, &flareProfile); isErr {
		t.Fatalf("create flare: %s", text)
	}
	if flareProfile.Format != "flare" || flareProfile.Options.XML == nil || !reflect.DeepEqual(*flareProfile.Options.XML, parser.DefaultFlareOptions()) {
		t.Errorf("created flare = %+v, want Flare's defaults", flareProfile)
	}
	var noCode mcp.FilterProfileDetail
	if isErr, text := callTool(t, c.asManager(t), "openloc_create_filter_profile", map[string]any{
		"name": "Help topics, no code", "format": "flare", "options": map[string]any{"xml": map[string]any{
			"inline_elements": []string{"b", "variable"}, "no_translate": []map[string]string{}, "ref_elements": []string{"xref"},
			"ref_attributes": []string{}, "skip_elements": []string{"pre", "code"}, "attributes": map[string][]string{"TocEntry": {"Title"}},
		}},
	}, &noCode); isErr {
		t.Fatalf("create flare with options: %s", text)
	}
	if x := noCode.Options.XML; x == nil || !reflect.DeepEqual(x.SkipElements, []string{"pre", "code"}) || !reflect.DeepEqual(x.Attributes, map[string][]string{"TocEntry": {"Title"}}) {
		t.Errorf("created flare with options = %+v", noCode.Options.XML)
	}
	if isErr, _ := confirmedCall(t, c.asManager(t), "openloc_update_filter_profile", map[string]any{"profile_id": xlsxDefault, "name": "Mine"}, nil); !isErr {
		t.Error("updating a built-in succeeded")
	}
	// Extra file endings: stored as the ending, kept by an update that leaves
	// them out, and replaced by one that sends them.
	var arb mcp.FilterProfileDetail
	if isErr, text := callTool(t, c.asManager(t), "openloc_create_filter_profile", map[string]any{
		"name": "ARB", "format": "json_i18n", "options": map[string]any{}, "extensions": []string{"ARB"},
	}, &arb); isErr {
		t.Fatalf("create with endings: %s", text)
	}
	if !reflect.DeepEqual(arb.Extensions, []string{".arb"}) {
		t.Errorf("created extensions = %v, want [.arb]", arb.Extensions)
	}
	if isErr, text := confirmedCall(t, c.asManager(t), "openloc_update_filter_profile", map[string]any{"profile_id": arb.ProfileID, "name": "ARB files"}, nil); isErr {
		t.Fatalf("update without endings: %s", text)
	}
	if isErr, text := confirmedCall(t, c.asManager(t), "openloc_update_filter_profile", map[string]any{"profile_id": arb.ProfileID, "extensions": []string{".arb", "arb-src"}}, nil); isErr {
		t.Fatalf("update endings: %s", text)
	}
	var arbNow mcp.FilterProfileDetail
	if isErr, _ := callTool(t, asLinguist, "openloc_get_filter_profile", map[string]any{"profile_id": arb.ProfileID}, &arbNow); isErr ||
		arbNow.Name != "ARB files" || !reflect.DeepEqual(arbNow.Extensions, []string{".arb", ".arb-src"}) {
		t.Errorf("after the updates = %+v, want the new name and [.arb .arb-src]", arbNow)
	}

	if isErr, text := confirmedCall(t, c.asManager(t), "openloc_update_filter_profile", map[string]any{"profile_id": created.ProfileID, "name": "Column B only"}, nil); isErr {
		t.Fatalf("update: %s", text)
	}
	var cur mcp.FilterProfileDetail
	if isErr, _ := callTool(t, asLinguist, "openloc_get_filter_profile", map[string]any{"profile_id": created.ProfileID}, &cur); isErr ||
		cur.Name != "Column B only" || cur.Options.XLSX == nil || len(cur.Options.XLSX.Columns) != 1 {
		t.Errorf("after a name-only update = %+v, want the new name and the same options", cur)
	}

	c.refresh(t)
	for _, tool := range []string{"openloc_get_filter_profile", "openloc_delete_filter_profile"} {
		cfgMustNotFind(t, c.asOwnerB(t), tool, map[string]any{"profile_id": created.ProfileID})
	}
	cfgMustNotFind(t, c.asOwnerB(t), "openloc_update_filter_profile", map[string]any{"profile_id": created.ProfileID, "name": "Stolen"})

	// The org default is refused at the preview, before anyone confirms.
	if err := filterprofile.SetOrgDefault(context.Background(), c.q, c.tenantA.ID, 0, "xlsx", &created.ProfileID); err != nil {
		t.Fatal(err)
	}
	cfgMustRefuse(t, c.asManager(t), "openloc_delete_filter_profile", map[string]any{"profile_id": created.ProfileID}, "organization's default")
	if err := filterprofile.SetOrgDefault(context.Background(), c.q, c.tenantA.ID, 0, "xlsx", nil); err != nil {
		t.Fatal(err)
	}

	if isErr, text := confirmedCall(t, c.asManager(t), "openloc_delete_filter_profile", map[string]any{"profile_id": created.ProfileID}, nil); isErr {
		t.Fatalf("delete: %s", text)
	}
	if !c.softDeleted(t, "filter_profiles", created.ProfileID) {
		t.Error("the deleted profile is gone for good, want a soft delete")
	}
	cfgMustNotFind(t, c.asManager(t), "openloc_get_filter_profile", map[string]any{"profile_id": created.ProfileID})
}
