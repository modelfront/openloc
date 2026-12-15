package mcp_test

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"openloc/internal/analysisbands"
	db "openloc/internal/database/sqlcgen"
)

// The MCP tools follow the analysis bands: the live leverage and a saved
// analysis name the fuzzy bands by their ranges, and the project and template
// tools set a row's own bands or make it follow the organization again.
func TestIntegrationMCPAnalysisBands(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	s := connect(t, f.url, writeToken(t, f, f.tenantA.ID, f.ownerA.ID))
	pid := f.projectA.ID

	// jobA's three segments: TM matches at 95% and 80%, and 50%, below the
	// lowest band. The project groups fuzzy matches as 92–99% and 70–91%.
	for i, pct := range []int{95, 80, 50} {
		if _, err := f.pool.Exec(ctx, `UPDATE translations t SET origin = 'tm', tm_match_percent = $1
			FROM segments s JOIN jobs j ON j.file_id = s.file_id
			WHERE t.segment_id = s.id AND t.target_language = j.target_language AND j.id = $2 AND s.position = $3`,
			pct, f.jobA.ID, i); err != nil {
			t.Fatal(err)
		}
	}
	var settings struct {
		Bands *analysisbands.Setup `json:"analysis_bands"`
	}
	own := bandsAt(92, 70)
	if isErr, text := callTool(t, s, "openloc_update_project_settings", map[string]any{
		"project_id": pid, "analysis_bands": own,
	}, &settings); isErr {
		t.Fatalf("update_project_settings: %s", text)
	}
	if settings.Bands == nil || !slices.Equal(settings.Bands.Cuts(), []int32{92, 70}) || settings.Bands.Fuzzy[1].WeightPct != own.Fuzzy[1].WeightPct {
		t.Fatalf("returned bands = %+v, want %+v", settings.Bands, own)
	}

	var lev struct {
		Bands []struct {
			Band     string `json:"band"`
			Segments int32  `json:"segments"`
		} `json:"bands"`
	}
	if isErr, text := callTool(t, s, "openloc_get_job_leverage", map[string]any{"job_id": f.jobA.ID}, &lev); isErr {
		t.Fatalf("get_job_leverage: %s", text)
	}
	got := map[string]int32{}
	for _, b := range lev.Bands {
		got[b.Band] = b.Segments
	}
	want := map[string]int32{"fuzzy_92_99": 1, "fuzzy_70_91": 1, "new": 1}
	if len(got) != len(want) || got["fuzzy_92_99"] != 1 || got["fuzzy_70_91"] != 1 || got["new"] != 1 {
		t.Errorf("leverage bands = %v, want %v", got, want)
	}

	// A saved analysis names the bands it ran with.
	a, err := f.q.InsertAnalysis(ctx, db.InsertAnalysisParams{
		TenantID: f.tenantA.ID, ProjectID: pid, Name: "Bands", SourceLanguage: "en", JobIds: []int64{f.jobA.ID},
		SettingsSnapshot: []byte(`{}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	stored, err := json.Marshal([]analysisbands.Band{{Min: 92, Max: 99, Words: 7}, {Min: 70, Max: 91, Words: 4}})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.q.InsertJobAnalysis(ctx, db.InsertJobAnalysisParams{
		AnalysisID: a.ID, JobID: &f.jobA.ID, TargetLanguage: "de", JobNameSnapshot: "alpha.txt", FuzzyBands: stored,
	}); err != nil {
		t.Fatal(err)
	}
	var list struct {
		Analyses []struct {
			Breakdowns []struct {
				FuzzyWords []struct {
					Band  string `json:"band"`
					Words int32  `json:"words"`
				} `json:"fuzzy_words"`
			} `json:"breakdowns"`
		} `json:"analyses"`
	}
	if isErr, text := callTool(t, s, "openloc_list_saved_analyses", map[string]any{"project_id": pid, "analysis_id": a.ID}, &list); isErr {
		t.Fatalf("list_saved_analyses: %s", text)
	}
	if len(list.Analyses) != 1 || len(list.Analyses[0].Breakdowns) != 1 {
		t.Fatalf("list_saved_analyses: %+v", list)
	}
	fw := list.Analyses[0].Breakdowns[0].FuzzyWords
	if len(fw) != 2 || fw[0].Band != "fuzzy_92_99" || fw[0].Words != 7 || fw[1].Band != "fuzzy_70_91" || fw[1].Words != 4 {
		t.Errorf("fuzzy_words = %+v, want fuzzy_92_99 7, fuzzy_70_91 4", fw)
	}

	// Both inputs at once are refused; follow_org clears the project's own bands.
	if isErr, text := callTool(t, s, "openloc_update_project_settings", map[string]any{
		"project_id": pid, "analysis_bands": bandsAt(90), "analysis_bands_follow_org": true,
	}, nil); !isErr || !strings.Contains(text, "cannot both be set") {
		t.Fatalf("both inputs accepted: %v %s", isErr, text)
	}
	if isErr, text := callTool(t, s, "openloc_update_project_settings", map[string]any{
		"project_id": pid, "analysis_bands_follow_org": true,
	}, nil); isErr {
		t.Fatalf("follow_org: %s", text)
	}
	profile, err := f.q.GetSettingsProfile(ctx, f.projectA.SettingsProfileID)
	if err != nil {
		t.Fatal(err)
	}
	if profile.AnalysisBands != nil {
		t.Errorf("after follow_org: stored bands = %s, want nil", profile.AnalysisBands)
	}
}

func TestIntegrationMCPTemplateAnalysisBands(t *testing.T) {
	c := newConfigFixture(t)
	var created cfgTemplateOut
	if isErr, text := callTool(t, c.asManager(t), "openloc_create_template", map[string]any{"name": "Bands template"}, &created); isErr {
		t.Fatalf("create_template: %s", text)
	}
	cuts := func() []int32 {
		t.Helper()
		tmpl, err := c.q.GetTemplate(context.Background(), db.GetTemplateParams{ID: created.TemplateID, TenantID: c.tenantA.ID})
		if err != nil {
			t.Fatal(err)
		}
		p, err := c.q.GetSettingsProfile(context.Background(), tmpl.SettingsProfileID)
		if err != nil {
			t.Fatal(err)
		}
		own, err := analysisbands.ParseOwn(p.AnalysisBands)
		if err != nil {
			t.Fatal(err)
		}
		if own == nil {
			return nil
		}
		return own.Cuts()
	}
	var updated struct {
		Bands *analysisbands.Setup `json:"analysis_bands"`
	}
	if isErr, text := confirmedCall(t, c.asManager(t), "openloc_update_template", map[string]any{
		"template_id": created.TemplateID, "analysis_bands": bandsAt(95, 75, 50),
	}, &updated); isErr {
		t.Fatalf("update_template bands: %s", text)
	}
	if updated.Bands == nil || !slices.Equal(updated.Bands.Cuts(), []int32{95, 75, 50}) || !slices.Equal(cuts(), []int32{95, 75, 50}) {
		t.Errorf("template bands = %+v (stored %v), want [95 75 50]", updated.Bands, cuts())
	}
	// The preview refuses bands listed lowest first, and nothing is stored.
	if isErr, text := callTool(t, c.asManager(t), "openloc_update_template", map[string]any{
		"template_id": created.TemplateID, "analysis_bands": bandsAt(50, 75),
	}, nil); !isErr || !strings.Contains(text, "highest to the lowest") {
		t.Errorf("bands lowest first: want the band order refused, got %v %s", isErr, text)
	}
	if got := cuts(); !slices.Equal(got, []int32{95, 75, 50}) {
		t.Errorf("after the refused edit: stored bands = %v, want [95 75 50]", got)
	}
	if isErr, text := confirmedCall(t, c.asManager(t), "openloc_update_template", map[string]any{
		"template_id": created.TemplateID, "analysis_bands_follow_org": true,
	}, nil); isErr {
		t.Fatalf("update_template follow_org: %s", text)
	}
	if got := cuts(); got != nil {
		t.Errorf("after follow_org: stored bands = %v, want nil", got)
	}
}

// bandsAt is the default setup with fuzzy bands starting at cuts, each at a
// weight of its own.
func bandsAt(cuts ...int32) analysisbands.Setup {
	s := analysisbands.DefaultSetup
	s.Fuzzy = nil
	for i, c := range cuts {
		s.Fuzzy = append(s.Fuzzy, analysisbands.FuzzyWeight{Min: c, WeightPct: int32(30 + 10*i)})
	}
	return s
}
