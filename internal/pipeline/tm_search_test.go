package pipeline

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/segmentprompt"
	"openloc/internal/tmsearch"
)

// failingFinder is a TM search index that does not answer.
type failingFinder struct{}

func (failingFinder) Find(context.Context, []tmsearch.Lookup) ([][]tmsearch.Hit, error) {
	return nil, tmsearch.Unavailable(errors.New("connection refused"))
}

// waiter records the TMs a run waited for and answers err.
type waiter struct {
	mu  sync.Mutex
	tms [][]int64
	err error
}

func (w *waiter) WaitIndexed(_ context.Context, tmIDs []int64) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.tms = append(w.tms, tmIDs)
	return w.err
}

func tmSearchFixture() *mockQuerier {
	mq := newMockQuerier()
	mq.addFileProject(1, 10, nil, "en", []string{"de"})
	mq.setProjectFuzzyThreshold(10, 0.6)
	mq.untranslated[1] = []db.ListUntranslatedByFileRow{
		{ID: 100, SegmentID: 1, TargetLanguage: "de", SourceText: "Link to reset your password."},
	}
	mq.settingsTMs[langKey(10, "en", "de")] = []db.LookupSettingsTMsRow{{TmID: 50, Mode: "read_write", Priority: 0}}
	return mq
}

// A fuzzy search that cannot run fails the run with the user's message; the
// segment is neither filled from TM nor sent to MT as if TM had no match.
func TestTranslateFile_TMSearchDownFailsTheRun(t *testing.T) {
	for name, svc := range map[string]func(mq *mockQuerier) *Service{
		"index unreachable": func(mq *mockQuerier) *Service {
			return NewService(mq, &passthroughTxRunner{q: mq}, nil).SetTMSearch(failingFinder{}, nil)
		},
		"no index wired": func(mq *mockQuerier) *Service {
			return NewService(mq, &passthroughTxRunner{q: mq}, nil)
		},
	} {
		t.Run(name, func(t *testing.T) {
			mq := tmSearchFixture()
			_, err := svc(mq).TranslateFile(context.Background(), 1, 1, "en", "de", nil, FullPipeline)
			if !tmsearch.IsUnavailable(err) || err.Error() != tmsearch.UnavailableMessage {
				t.Fatalf("TranslateFile error = %v, want the unavailable message", err)
			}
			if IsPermanent(err) {
				t.Error("an unreachable index is marked permanent; the job must be retried")
			}
			if len(mq.updateTMFuzzyCalls) != 0 || len(mq.updateMTCalls) != 0 {
				t.Errorf("wrote %d TM and %d MT fills, want none", len(mq.updateTMFuzzyCalls), len(mq.updateMTCalls))
			}
		})
	}
}

// The TM phase waits for the outbox of exactly the job's TMs before it
// searches, and a wait that runs out fails the run before any search.
func TestTranslateFile_WaitsForTheTMIndex(t *testing.T) {
	// A passing fuzzy match, so a run that searches fills the segment.
	withMatch := func() *mockQuerier {
		mq := tmSearchFixture()
		mq.fuzzyTMEntries["50:en:de:Link to reset your password."] = []db.GetTMEntriesByIDsRow{{
			ID: 1, TmID: 50, SourceLanguage: "en", TargetLanguage: "de",
			SourceText: "Link to reset your password!", TargetText: "Fuzzy",
		}}
		return mq
	}
	mq := withMatch()
	w := &waiter{}
	if _, err := NewService(mq, &passthroughTxRunner{q: mq}, nil).SetTMSearch(mq, w).
		TranslateFile(context.Background(), 1, 1, "en", "de", nil, TranslatePhases{UseTM: true}); err != nil {
		t.Fatal(err)
	}
	if len(w.tms) != 1 || len(w.tms[0]) != 1 || w.tms[0][0] != 50 {
		t.Fatalf("waited for %v, want [[50]]", w.tms)
	}
	if len(mq.updateTMFuzzyCalls) != 1 {
		t.Fatalf("fixture: the run filled %d segments after its wait, want 1", len(mq.updateTMFuzzyCalls))
	}

	// A working index: only the wait can fail this run.
	mq = withMatch()
	notDrained := errors.New("outbox not drained")
	w = &waiter{err: tmsearch.Unavailable(notDrained)}
	_, err := NewService(mq, &passthroughTxRunner{q: mq}, nil).SetTMSearch(mq, w).
		TranslateFile(context.Background(), 1, 1, "en", "de", nil, TranslatePhases{UseTM: true})
	if !errors.Is(err, notDrained) {
		t.Fatalf("a timed-out wait: %v, want the wait's error", err)
	}
	if len(mq.updateTMFuzzyCalls) != 0 {
		t.Fatalf("the run searched and filled %d segments after its wait failed", len(mq.updateTMFuzzyCalls))
	}
}

// With fuzzy matching off (threshold 100%) the phase needs no index: exact
// matches come from Postgres and nothing waits.
func TestTranslateFile_ExactOnlyNeedsNoIndex(t *testing.T) {
	mq := tmSearchFixture()
	mq.setProjectFuzzyThreshold(10, 1.0)
	w := &waiter{}
	if _, err := NewService(mq, &passthroughTxRunner{q: mq}, nil).SetTMSearch(failingFinder{}, w).
		TranslateFile(context.Background(), 1, 1, "en", "de", nil, TranslatePhases{UseTM: true}); err != nil {
		t.Fatalf("exact-only run: %v", err)
	}
	if len(w.tms) != 0 {
		t.Errorf("an exact-only run waited for the index: %v", w.tms)
	}
}

// tmMatchStep is a QE+APE job whose prompt asks for the TM match, over n
// segments, with TM 7 assigned.
func tmMatchStep(t *testing.T, n int) *mockQuerier {
	t.Helper()
	mq := llmStepFixture(t, segmentprompt.KeyTMMatch)
	mq.settingsTMs[langKey(10, "en", "de")] = []db.LookupSettingsTMsRow{{TmID: 7, Mode: "read_write", Priority: 0}}
	seedStepRows(mq, n)
	return mq
}

// seedStepRows replaces the step fixture's rows with n pretranslated ones,
// ids from 100.
func seedStepRows(mq *mockQuerier, n int) {
	mt := "Hallo"
	rows := make([]db.ListPreTranslatedByFileRow, n)
	for i := range rows {
		rows[i] = db.ListPreTranslatedByFileRow{
			ID: int64(100 + i), SegmentID: int64(1 + i), Position: int32(i), TargetLanguage: "de",
			SourceText: fmt.Sprintf("Hello %d", i), ActiveText: &mt,
		}
	}
	mq.preTranslated[1] = rows
}

// An AI step waits for the TM index once, before its first batch, not once
// per batch.
func TestRunAIStep_TMMatchWaitsOncePerStep(t *testing.T) {
	mq := tmMatchStep(t, llmPredictBatchSize+5)
	w := &waiter{}
	fp := &fakePredictor{}
	svc := NewService(mq, &passthroughTxRunner{q: mq}, nil).SetTMSearch(mq, w).SetAIProvider(nil, fp, identityDecryptor{})
	if _, err := svc.RunAIStep(context.Background(), 1, 5, nil); err != nil {
		t.Fatalf("RunAIStep: %v", err)
	}
	if len(fp.gotInputs) != 2 {
		t.Fatalf("fixture: %d batches, want 2", len(fp.gotInputs))
	}
	if len(w.tms) != 1 {
		t.Fatalf("waited %d times for 2 batches, want once", len(w.tms))
	}
}

// An AI step whose prompt asks for the TM match fails when the TM search
// cannot run, before any prompt is sent without the match.
func TestRunAIStep_TMSearchDownFailsTheStep(t *testing.T) {
	mq := tmMatchStep(t, 2)
	fp := &fakePredictor{}
	svc := NewService(mq, &passthroughTxRunner{q: mq}, nil).SetTMSearch(failingFinder{}, nil).SetAIProvider(nil, fp, identityDecryptor{})
	_, err := svc.RunAIStep(context.Background(), 1, 5, nil)
	if !tmsearch.IsUnavailable(err) {
		t.Fatalf("RunAIStep error = %v, want the unavailable error", err)
	}
	if len(fp.gotInputs) != 0 {
		t.Fatalf("%d prompts sent without their TM match", len(fp.gotInputs))
	}
}

// The editor's MT preview searches the index as it is: it never waits for the
// outbox, as the TM panel does not.
func TestMTPreview_TMMatchDoesNotWait(t *testing.T) {
	mq := newMockQuerier()
	mq.addFileProject(1, 10, nil, "en", []string{"de"})
	mq.setAIProviderConn(1, "openai", "sk-test")
	mq.addLLMAIEngine(50, 1, "en", "de", "openai", "Translate.", "gpt-4o")
	e := mq.aiEngines[50]
	e.Purpose = "mt"
	mq.aiEngines[50] = e
	p := mq.aiPrompts[51]
	p.OutStatus = false
	p.SegmentContext = []string{segmentprompt.KeyTMMatch}
	mq.aiPrompts[51] = p
	aiEngineID := int64(50)
	mq.mtRouters[9000] = db.MtRouter{ID: 9000, TenantID: 1, Name: "AI router", DefaultAiEngineID: &aiEngineID}
	sp := mq.settingsProfiles[mq.projects[10].SettingsProfileID]
	routerID := int64(9000)
	sp.MtRouterID = &routerID
	mq.settingsProfiles[mq.projects[10].SettingsProfileID] = sp
	mq.settingsTMs[langKey(10, "en", "de")] = []db.LookupSettingsTMsRow{{TmID: 7, Mode: "read_write", Priority: 0}}
	mq.fuzzyTMEntries["7:en:de:Hello B"] = []db.GetTMEntriesByIDsRow{
		{ID: 1, TmID: 7, SourceLanguage: "en", TargetLanguage: "de", SourceText: "Hello B", TargetText: "Hallo B (TM)"},
	}

	w := &waiter{}
	tr := &captureTranslator{}
	svc := NewService(mq, &passthroughTxRunner{q: mq}, nil).SetTMSearch(mq, w).SetAIProvider(tr, nil, identityDecryptor{})
	if _, err := svc.MTPreview(context.Background(), 1, 1, "en", "de", "Hello B", "", 0); err != nil {
		t.Fatalf("MTPreview: %v", err)
	}
	if len(w.tms) != 0 {
		t.Fatalf("the preview waited for the index %d times, want never", len(w.tms))
	}
	if len(tr.rows) != 1 || !strings.Contains(string(tr.rows[0][0].Content), "Hallo B (TM)") {
		t.Fatalf("the preview did not carry its TM match: %+v", tr.rows)
	}
}
