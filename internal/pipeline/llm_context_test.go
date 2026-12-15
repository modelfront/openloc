package pipeline

import (
	"context"
	"fmt"
	"testing"

	"openloc/internal/ai"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/segmentprompt"
)

// captureTranslator records what the MT path hands the AI client.
type captureTranslator struct {
	cfgs []ai.TranslateConfig
	rows [][]ai.TranslateInput
}

func (c *captureTranslator) TranslateBatch(_ context.Context, cfg ai.TranslateConfig, rows []ai.TranslateInput) ([]ai.TranslateResult, error) {
	c.cfgs = append(c.cfgs, cfg)
	c.rows = append(c.rows, rows)
	out := make([]ai.TranslateResult, len(rows))
	for i := range out {
		out[i] = ai.TranslateResult{Text: "x"}
	}
	return out, nil
}

func setDocumentContext(mq *mockQuerier, promptID int64, mode string) {
	p := mq.aiPrompts[promptID]
	p.DocumentContext, p.NeighborCount, p.TmMatchLimit = mode, 1, 1
	mq.aiPrompts[promptID] = p
}

func seedJobDocument(mq *mockQuerier, fileID int64, lang string) {
	done := "Fertig"
	mq.jobDocument[jobDocKey(fileID, lang)] = []db.ListJobDocumentContextRow{
		{TranslationID: 100, Position: 0, SourceText: "Hello A", ActiveText: &done},
		{TranslationID: 101, Position: 1, SourceText: "Hello B"},
		{TranslationID: 102, Position: 2, SourceText: "Hello C"},
	}
}

func jobDocKey(fileID int64, lang string) string {
	return fmt.Sprintf("%d:%s", fileID, lang)
}

// The AI step hands the client the project and file values and the job as
// document context, with the step's segment numbers as ids.
func TestRunAIStep_SendsVarsAndDocument(t *testing.T) {
	mq := llmStepFixture(t)
	setDocumentContext(mq, fixtureSystemPromptID, segmentprompt.DocumentFile)
	seedJobDocument(mq, 1, "de")
	mq.setProjectLabels(10, "Acme", "Legal")
	mq.projectLabels[10] = []db.ListProjectLabelsRow{{LabelName: "Customer", LabelValue: "Acme"}, {LabelName: "Tier", LabelValue: "Gold"}}

	fp := &fakePredictor{results: map[string]ai.PredictResult{"1": {Approved: true}, "2": {Approved: true}}}
	if _, err := newLLMAIStepService(mq, fp).RunAIStep(context.Background(), 1, 5, nil); err != nil {
		t.Fatalf("RunAIStep: %v", err)
	}
	if len(fp.gotCfgs) != 1 {
		t.Fatalf("want 1 batch, got %d", len(fp.gotCfgs))
	}
	cfg := fp.gotCfgs[0]
	if cfg.Vars.Customer != "Acme" || cfg.Vars.Domain != "Legal" || cfg.Vars.FileName != mq.files[1].Name ||
		cfg.Vars.ProjectName != mq.projects[10].Name || cfg.Vars.Labels != "Customer: Acme\nTier: Gold" {
		t.Errorf("vars = %+v", cfg.Vars)
	}
	if cfg.Document.Mode != segmentprompt.DocumentFile || len(cfg.Document.Segments) != 3 {
		t.Fatalf("document = %+v, want the whole file", cfg.Document)
	}
	first := cfg.Document.Segments[0]
	if first.ID != "1" || first.Source != "Hello A" || first.Translation != "Fertig" {
		t.Errorf("first context segment = %+v, want segment number 1 with its translation", first)
	}
	// The ids must line up with the batch's, or the model cannot place it.
	if got := fp.gotInputs[0][0].ID; got != cfg.Document.Segments[0].ID {
		t.Errorf("batch id %q does not match the document's %q", got, cfg.Document.Segments[0].ID)
	}
}

// A prompt without document context costs no document query.
func TestRunAIStep_NoDocumentByDefault(t *testing.T) {
	mq := llmStepFixture(t)
	seedJobDocument(mq, 1, "de")
	fp := &fakePredictor{results: map[string]ai.PredictResult{"1": {Approved: true}, "2": {Approved: true}}}
	if _, err := newLLMAIStepService(mq, fp).RunAIStep(context.Background(), 1, 5, nil); err != nil {
		t.Fatalf("RunAIStep: %v", err)
	}
	if d := fp.gotCfgs[0].Document; d.Mode != "" || len(d.Segments) != 0 {
		t.Errorf("document = %+v, want none", d)
	}
}

// The MT path names segments by translation id, and its document must too.
func TestMTPreview_AIEngineSendsVarsAndDocument(t *testing.T) {
	mq := newMockQuerier()
	mq.addFileProject(1, 10, nil, "en", []string{"de"})
	mq.setAIProviderConn(1, "openai", "sk-test")
	mq.addLLMAIEngine(50, 1, "en", "de", "openai", "Translate <file_name> for <project_name>.", "gpt-4o")
	e := mq.aiEngines[50]
	e.Purpose = "mt"
	mq.aiEngines[50] = e
	promptID := int64(51)
	p := mq.aiPrompts[promptID]
	p.OutStatus = false
	mq.aiPrompts[promptID] = p
	setDocumentContext(mq, promptID, segmentprompt.DocumentNeighbors)
	seedJobDocument(mq, 1, "de")
	aiEngineID := int64(50)
	routerID := int64(9000)
	mq.mtRouters[routerID] = db.MtRouter{ID: routerID, TenantID: 1, Name: "AI router", DefaultAiEngineID: &aiEngineID}
	sp := mq.settingsProfiles[mq.projects[10].SettingsProfileID]
	sp.MtRouterID = &routerID
	mq.settingsProfiles[mq.projects[10].SettingsProfileID] = sp

	tr := &captureTranslator{}
	svc := NewService(mq, &passthroughTxRunner{q: mq}, nil).SetTMSearch(mq, nil).SetAIProvider(tr, nil, identityDecryptor{})
	if _, err := svc.MTPreview(context.Background(), 1, 1, "en", "de", "Hello B", "", 101); err != nil {
		t.Fatalf("MTPreview: %v", err)
	}
	if len(tr.cfgs) != 1 {
		t.Fatalf("want 1 translate call, got %d", len(tr.cfgs))
	}
	cfg := tr.cfgs[0]
	if cfg.Vars.FileName != mq.files[1].Name || cfg.Vars.ProjectName != mq.projects[10].Name {
		t.Errorf("vars = %+v", cfg.Vars)
	}
	if cfg.Document.Mode != segmentprompt.DocumentNeighbors || len(cfg.Document.Segments) != 3 {
		t.Fatalf("document = %+v", cfg.Document)
	}
	if got, want := tr.rows[0][0].ID, cfg.Document.Segments[1].ID; got != want || want != "101" {
		t.Errorf("batch id %q, document id %q: both must be the translation id 101", got, want)
	}
}

// Each context segment says where its translation came from and whether it is
// approved, so the model can trust an ICE match and not copy a fuzzy one.
func TestContextSegmentOf_MarksOriginAndApproval(t *testing.T) {
	text := "Hallo"
	pct := func(n int16) *int16 { return &n }
	origin := func(o db.TranslationOrigin) db.NullTranslationOrigin {
		return db.NullTranslationOrigin{TranslationOrigin: o, Valid: true}
	}
	for name, tc := range map[string]struct {
		row          db.ListJobDocumentContextRow
		wantOrigin   string
		wantApproved bool
	}{
		"ice, auto-approved": {db.ListJobDocumentContextRow{ActiveText: &text, Origin: origin(db.TranslationOriginTm), TmMatchPercent: pct(101), Status: db.TranslationStatusAutoApproved, TextFromOrigin: true}, "ice", true},
		"exact match":        {db.ListJobDocumentContextRow{ActiveText: &text, Origin: origin(db.TranslationOriginTm), TmMatchPercent: pct(100), Status: db.TranslationStatusNeedsReview, TextFromOrigin: true}, "exact", false},
		"fuzzy match":        {db.ListJobDocumentContextRow{ActiveText: &text, Origin: origin(db.TranslationOriginTm), TmMatchPercent: pct(85), Status: db.TranslationStatusNeedsReview, TextFromOrigin: true}, "fuzzy", false},
		"machine, approved":  {db.ListJobDocumentContextRow{ActiveText: &text, Origin: origin(db.TranslationOriginMt), Status: db.TranslationStatusApproved, TextFromOrigin: true}, "mt", true},
		"locked import":      {db.ListJobDocumentContextRow{ActiveText: &text, Origin: origin(db.TranslationOriginFileImport), Locked: true, Status: db.TranslationStatusNeedsReview, TextFromOrigin: true}, "imported", true},
		"no translation":     {db.ListJobDocumentContextRow{Origin: origin(db.TranslationOriginTm), TmMatchPercent: pct(101), Status: db.TranslationStatusAutoApproved}, "", false},
		// A person rewrote the ICE match: the text is theirs, not the match's.
		"rewritten ice": {db.ListJobDocumentContextRow{ActiveText: &text, Origin: origin(db.TranslationOriginTm), TmMatchPercent: pct(101), Status: db.TranslationStatusNeedsReview, TextFromOrigin: false}, "", false},
		// Confirmed without a change: still the exact match.
		"exact, confirmed unchanged": {db.ListJobDocumentContextRow{ActiveText: &text, Origin: origin(db.TranslationOriginTm), TmMatchPercent: pct(100), Status: db.TranslationStatusApproved, TextFromOrigin: true}, "exact", true},
	} {
		got := contextSegmentOf(tc.row, "7")
		if got.Origin != tc.wantOrigin || got.Approved != tc.wantApproved {
			t.Errorf("%s: origin %q approved %v, want %q %v", name, got.Origin, got.Approved, tc.wantOrigin, tc.wantApproved)
		}
	}
}
