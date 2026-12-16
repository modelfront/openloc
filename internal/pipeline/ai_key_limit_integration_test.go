package pipeline_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"openloc/internal/aiusage"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/pipeline"
	"openloc/internal/ptr"
	"openloc/internal/testutil"
)

// setKeyLimit gives the env's key a monthly limit; nil is no limit.
func (e *aiUsageEnv) setKeyLimit(t *testing.T, limit *int64) {
	t.Helper()
	if err := e.q.UpsertAIKeyLimit(context.Background(), db.UpsertAIKeyLimitParams{
		TokenID: e.tokenID, TenantID: e.tenant.ID, TokensLimit: limit,
	}); err != nil {
		t.Fatalf("UpsertAIKeyLimit: %v", err)
	}
	e.limits.Forget(e.tokenID)
}

// spend records tokens the env's key spent at the given time.
func (e *aiUsageEnv) spend(t *testing.T, input, output int64, at time.Time) {
	t.Helper()
	if _, err := e.pool.Exec(context.Background(), `
		INSERT INTO ai_usage_events (tenant_id, purpose, provider, model, token_id, input_tokens, output_tokens, created_at)
		VALUES ($1, 'mt', 'openai', 'gpt-4o-mini', $2, $3, $4, $5)`,
		e.tenant.ID, e.tokenID, input, output, at); err != nil {
		t.Fatalf("seed usage: %v", err)
	}
}

func (e *aiUsageEnv) translate(t *testing.T) error {
	t.Helper()
	_, err := e.svc.TranslateFile(context.Background(), e.tenant.ID, e.file.ID, "en", "fr", nil,
		pipeline.TranslatePhases{UseMT: true})
	return err
}

func (e *aiUsageEnv) mtEngine(t *testing.T) {
	t.Helper()
	engine := e.engine(t, "GPT translator", "mt", false)
	testutil.SeedMTRouterForProfile(t, e.q, e.tenant.ID, e.project.SettingsProfileID, nil, &engine.ID)
}

// Every recorded call names the key it spent, which is what the limits sum.
func TestIntegrationAIKeyLimit_UsageNamesTheKey(t *testing.T) {
	e := newAIUsageEnv(t, usageStub(t, func(string) string { return `"target":"Bonjour le monde"` }))
	e.mtEngine(t)
	if err := e.translate(t); err != nil {
		t.Fatalf("TranslateFile: %v", err)
	}
	var tokenID *int64
	if err := e.pool.QueryRow(context.Background(),
		`SELECT token_id FROM ai_usage_events WHERE tenant_id = $1`, e.tenant.ID).Scan(&tokenID); err != nil {
		t.Fatalf("read usage: %v", err)
	}
	if tokenID == nil || *tokenID != e.tokenID {
		t.Errorf("token_id = %s, want %d", idText(tokenID), e.tokenID)
	}
}

// A key at its limit sends nothing: AI translation fails for good with
// the reason, and the provider is never called. Raising the limit lets the
// next run through at once.
func TestIntegrationAIKeyLimit_StopsAIMTAtTheLimit(t *testing.T) {
	engines := usageStub(t, func(string) string { return `"target":"Bonjour le monde"` })
	e := newAIUsageEnv(t, engines)
	e.mtEngine(t)
	e.setKeyLimit(t, ptr.To(int64(1000)))
	e.spend(t, 1000, 0, time.Now())

	err := e.translate(t)
	if !pipeline.IsMTFailure(err) || !strings.Contains(err.Error(), "monthly token limit") {
		t.Fatalf("err = %v, want an MT failure about the monthly token limit", err)
	}
	if !pipeline.IsPermanent(err) {
		t.Error("a reached limit should not be retried")
	}
	if n := len(engines.Calls()); n != 0 {
		t.Fatalf("provider called %d times past the limit, want 0", n)
	}

	e.setKeyLimit(t, ptr.To(int64(5000)))
	if err := e.translate(t); err != nil {
		t.Fatalf("TranslateFile after raising the limit: %v", err)
	}
	if n := len(engines.Calls()); n == 0 {
		t.Error("provider not called after the limit was raised")
	}
}

// setModelLimit gives one model on the env's key a monthly limit.
func (e *aiUsageEnv) setModelLimit(t *testing.T, model string, limit int64) {
	t.Helper()
	if err := e.q.InsertAIKeyModelLimits(context.Background(), db.InsertAIKeyModelLimitsParams{
		TokenID: e.tokenID, TenantID: e.tenant.ID, Models: []string{model}, TokensLimits: []int64{limit},
	}); err != nil {
		t.Fatalf("InsertAIKeyModelLimits: %v", err)
	}
}

// A model limit stops the engine that calls that model, naming it, and the
// provider is never called; a reached limit on another model of the same key
// stops nothing when the engine's model is on the key's list with no limit.
func TestIntegrationAIKeyLimit_ModelLimitStopsAIMT(t *testing.T) {
	engines := usageStub(t, func(string) string { return `"target":"Bonjour le monde"` })
	e := newAIUsageEnv(t, engines)
	e.mtEngine(t)
	e.setModelLimit(t, "gpt-4o-mini", 1000)
	e.spend(t, 1000, 0, time.Now()) // spent on gpt-4o-mini, the engine's model

	err := e.translate(t)
	if !pipeline.IsMTFailure(err) || !strings.Contains(err.Error(), "gpt-4o-mini") {
		t.Fatalf("err = %v, want an MT failure naming the model gpt-4o-mini", err)
	}
	if n := len(engines.Calls()); n != 0 {
		t.Fatalf("provider called %d times past the model limit, want 0", n)
	}

	other := usageStub(t, func(string) string { return `"target":"Bonjour le monde"` })
	o := newAIUsageEnv(t, other)
	o.mtEngine(t)
	o.setModelLimit(t, "gpt-4o", 1000)
	o.setModelLimit(t, "gpt-4o-mini", 0) // on the list, no limit
	if _, err := o.pool.Exec(context.Background(), `
		INSERT INTO ai_usage_events (tenant_id, purpose, provider, model, token_id, input_tokens, output_tokens)
		VALUES ($1, 'mt', 'openai', 'gpt-4o', $2, 1000, 0)`, o.tenant.ID, o.tokenID); err != nil {
		t.Fatalf("seed usage: %v", err)
	}
	if err := o.translate(t); err != nil {
		t.Fatalf("TranslateFile with another model at its limit: %v", err)
	}
	if n := len(other.Calls()); n == 0 {
		t.Error("provider not called, though only another model is at its limit")
	}
}

// A key whose list of models leaves out the engine's model stops the engine,
// naming the model, before any provider call.
func TestIntegrationAIKeyLimit_ModelOffStopsAIMT(t *testing.T) {
	engines := usageStub(t, func(string) string { return `"target":"Bonjour le monde"` })
	e := newAIUsageEnv(t, engines)
	e.mtEngine(t) // calls gpt-4o-mini
	e.setModelLimit(t, "gpt-4o", 0)

	err := e.translate(t)
	if !pipeline.IsMTFailure(err) || !strings.Contains(err.Error(), "gpt-4o-mini is not one of them") {
		t.Fatalf("err = %v, want an MT failure saying gpt-4o-mini is off for the key", err)
	}
	if n := len(engines.Calls()); n != 0 {
		t.Fatalf("provider called %d times for a model off the key's list, want 0", n)
	}
}

// The limit counts input and output tokens together, and only in the UTC
// month under way: last month's tokens do not.
func TestIntegrationAIKeyLimit_InputAndOutputTogetherAndMonth(t *testing.T) {
	t.Run("input and output together", func(t *testing.T) {
		engines := usageStub(t, func(string) string { return `"target":"Bonjour"` })
		e := newAIUsageEnv(t, engines)
		e.mtEngine(t)
		// Neither kind alone reaches 100; together they do.
		e.setKeyLimit(t, ptr.To(int64(100)))
		e.spend(t, 60, 0, time.Now())
		e.spend(t, 0, 40, time.Now())
		if err := e.translate(t); err == nil || !strings.Contains(err.Error(), "monthly token limit") {
			t.Fatalf("err = %v, want the monthly token limit", err)
		}
		if n := len(engines.Calls()); n != 0 {
			t.Errorf("provider called %d times, want 0", n)
		}
	})
	t.Run("last month does not count", func(t *testing.T) {
		engines := usageStub(t, func(string) string { return `"target":"Bonjour"` })
		e := newAIUsageEnv(t, engines)
		e.mtEngine(t)
		e.setKeyLimit(t, ptr.To(int64(1000)))
		e.spend(t, 5000, 5000, aiusage.MonthStart(time.Now()).Add(-time.Hour))
		if err := e.translate(t); err != nil {
			t.Fatalf("TranslateFile: %v", err)
		}
		if n := len(engines.Calls()); n != 1 {
			t.Errorf("provider called %d times, want 1", n)
		}
	})
}

// The QE+APE step stops at the key's limit too, before its first call.
func TestIntegrationAIKeyLimit_StopsTheAIStep(t *testing.T) {
	engines := usageStub(t, func(string) string { return `"approved":true,"score":95` })
	e := newAIUsageEnv(t, engines)
	ctx := context.Background()
	if _, err := e.pool.Exec(ctx,
		`UPDATE translations SET active_text = 'Bonjour le monde', origin = 'mt' WHERE id = $1`, e.tr.ID); err != nil {
		t.Fatalf("seed MT text: %v", err)
	}
	engine := e.engine(t, "GPT reviewer", "qe_ape", true)
	job := testutil.SeedJob(t, e.q, e.file.ID, "fr")
	routerID := testutil.SeedRouterForEngine(t, e.q, e.tenant.ID, engine.ID)
	testutil.SeedAIJobStepWithRouter(t, e.q, e.project.SettingsProfileID, job.ID, routerID)
	e.setKeyLimit(t, ptr.To(int64(100)))
	e.spend(t, 100, 0, time.Now())

	_, err := e.svc.RunAIStep(ctx, e.tenant.ID, job.ID, nil)
	if err == nil || !strings.Contains(err.Error(), "monthly token limit") {
		t.Fatalf("RunAIStep err = %v, want the monthly token limit", err)
	}
	if n := len(engines.Calls()); n != 0 {
		t.Errorf("provider called %d times past the limit, want 0", n)
	}
}

type warning struct {
	tokenID int64
	level   int
	limit   int64
}

// recordingWarner records the warnings it is asked to send; the first fail
// of them fail, as a bell that could not be rung.
type recordingWarner struct {
	mu   sync.Mutex
	fail int
	sent []warning
}

func (w *recordingWarner) WarnKeyLimit(_ context.Context, _, tokenID int64, _ string, level int, limit int64) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.fail > 0 {
		w.fail--
		return errors.New("bells down")
	}
	w.sent = append(w.sent, warning{tokenID, level, limit})
	return nil
}

func (w *recordingWarner) list() []warning {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]warning(nil), w.sent...)
}

// Owners and admins hear once at 80% of a limit and once when a call is
// refused at it, however many calls follow — also from a second server
// process, whose own memory has not seen the warning.
func TestIntegrationAIKeyLimit_WarnsOncePerLevel(t *testing.T) {
	engines := usageStub(t, func(string) string { return `"target":"Bonjour"` })
	e := newAIUsageEnv(t, engines)
	w := &recordingWarner{}
	e.limits.SetWarner(w)
	e.mtEngine(t)
	// 800 is 80% of 1000; the run's one call (150 tokens) takes it to 95%.
	e.setKeyLimit(t, ptr.To(int64(1000)))
	e.spend(t, 800, 0, time.Now())

	if err := e.translate(t); err != nil {
		t.Fatalf("first run: %v", err)
	}
	if got := w.list(); len(got) != 1 || got[0] != (warning{e.tokenID, 80, 1000}) {
		t.Fatalf("warnings after 80%% = %+v, want one warning at 80", got)
	}

	// Another process: a fresh limiter on the same database.
	other := aiusage.NewLimiter(e.q, w)
	if err := other.Check(context.Background(), e.tenant.ID, e.tokenID, ""); err != nil {
		t.Fatalf("Check at 95%%: %v", err)
	}
	// The first run translated the only segment, so further calls go
	// through the check itself, as the next run's would.
	e.spend(t, 100, 0, time.Now())
	e.limits.Forget(e.tokenID)
	for range 2 {
		var le *aiusage.LimitError
		if err := e.limits.Check(context.Background(), e.tenant.ID, e.tokenID, ""); !errors.As(err, &le) || le.Limit != 1000 {
			t.Fatalf("Check past the limit = %v, want a LimitError at 1000", err)
		}
	}
	got := w.list()
	if len(got) != 2 || got[1] != (warning{e.tokenID, 100, 1000}) {
		t.Fatalf("warnings = %+v, want the 80 warning, then one at 100", got)
	}
}

// A limit raised in the month warns again at its own 80%: owners and admins
// are not left without a warning before the stop.
func TestIntegrationAIKeyLimit_RaisedLimitWarnsAgain(t *testing.T) {
	e := newAIUsageEnv(t, usageStub(t, func(string) string { return `"target":"Bonjour"` }))
	w := &recordingWarner{}
	e.limits.SetWarner(w)
	ctx := context.Background()
	e.setKeyLimit(t, ptr.To(int64(1000)))
	e.spend(t, 900, 0, time.Now())
	if err := e.limits.Check(ctx, e.tenant.ID, e.tokenID, ""); err != nil {
		t.Fatalf("Check at 90%%: %v", err)
	}
	e.setKeyLimit(t, ptr.To(int64(2000)))
	e.spend(t, 800, 0, time.Now())
	// Another process too: its memory holds none of the warnings.
	for _, l := range []*aiusage.Limiter{e.limits, aiusage.NewLimiter(e.q, w)} {
		if err := l.Check(ctx, e.tenant.ID, e.tokenID, ""); err != nil {
			t.Fatalf("Check at 85%% of the raised limit: %v", err)
		}
	}
	want := []warning{{e.tokenID, 80, 1000}, {e.tokenID, 80, 2000}}
	if got := w.list(); !slices.Equal(got, want) {
		t.Fatalf("warnings = %+v, want %+v", got, want)
	}
}

// A warning whose bell could not be rung is sent by a later call, once.
func TestIntegrationAIKeyLimit_UnsentWarningIsSentLater(t *testing.T) {
	e := newAIUsageEnv(t, usageStub(t, func(string) string { return `"target":"Bonjour"` }))
	w := &recordingWarner{fail: 1}
	e.limits.SetWarner(w)
	ctx := context.Background()
	e.setKeyLimit(t, ptr.To(int64(1000)))
	e.spend(t, 900, 0, time.Now())
	for range 3 {
		if err := e.limits.Check(ctx, e.tenant.ID, e.tokenID, ""); err != nil {
			t.Fatalf("Check at 90%%: %v", err)
		}
	}
	want := []warning{{e.tokenID, 80, 1000}}
	if got := w.list(); !slices.Equal(got, want) {
		t.Fatalf("warnings = %+v, want %+v", got, want)
	}
}
