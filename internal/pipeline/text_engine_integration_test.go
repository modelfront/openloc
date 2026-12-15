package pipeline_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"openloc/internal/extension"
	"openloc/internal/httputil"
	"openloc/internal/mt"
	"openloc/internal/pipeline"
	"openloc/internal/testutil"
)

// A text says which kind of engine translated it: an AI engine or an MT
// engine. The portal counts its words by that kind.
func TestIntegrationTranslateText_SaysTheEngineKind(t *testing.T) {
	engines := usageStub(t, func(string) string { return `"target":"Bonjour le monde"` })
	e := newAIUsageEnv(t, engines)
	ctx := context.Background()
	in := pipeline.TextInput{TenantID: e.tenant.ID, SettingsProfileID: e.project.SettingsProfileID, SourceLang: "en", TargetLang: "fr", Text: "Hello world"}

	ai := e.engine(t, "GPT translator", "mt", false)
	testutil.SeedMTRouterForProfile(t, e.q, e.tenant.ID, e.project.SettingsProfileID, nil, &ai.ID)
	out, err := e.svc.TranslateText(ctx, in)
	if err != nil || !out.AIEngine || out.EngineName == "" {
		t.Fatalf("AI engine: %+v, %v; want AIEngine with a name", out, err)
	}

	mock := testutil.SeedMTEngine(t, e.q, e.tenant.ID, "Mock", "mock")
	router := testutil.SeedMTRouter(t, e.q, e.tenant.ID, "Mock router", &mock.ID, nil)
	testutil.SetProfileMTRouter(t, e.q, e.project.SettingsProfileID, &router)
	out, err = e.svc.TranslateText(ctx, in)
	if err != nil || out.AIEngine || out.EngineName == "" {
		t.Fatalf("MT engine: %+v, %v; want an MT engine with a name", out, err)
	}
}

// failingIntegrations binds no MT integration: every call fails with err.
type failingIntegrations struct{ err error }

func (f failingIntegrations) MTIntegration(context.Context, int64, string, string, string, map[string]any) (mt.Integration, error) {
	return nil, f.err
}

// A text on an engine whose integration is not installed is refused with
// the reason; any other failure to build the engine is an error, not "no
// engine".
func TestIntegrationTranslateText_EngineWithoutIntegration(t *testing.T) {
	e := newAIUsageEnv(t, usageStub(t, func(string) string { return `"target":"x"` }))
	ctx := context.Background()
	in := pipeline.TextInput{TenantID: e.tenant.ID, SettingsProfileID: e.project.SettingsProfileID, SourceLang: "en", TargetLang: "fr", Text: "Hello world"}
	eng := testutil.SeedMTEngine(t, e.q, e.tenant.ID, "Mock", "mock")
	router := testutil.SeedMTRouter(t, e.q, e.tenant.ID, "Mock router", &eng.ID, nil)
	testutil.SetProfileMTRouter(t, e.q, e.project.SettingsProfileID, &router)

	_, err := e.svc.SetMTIntegrations(failingIntegrations{fmt.Errorf("mock: %w", extension.ErrNotInstalled)}).TranslateText(ctx, in)
	if msg, ok := httputil.AsClientError(err); !ok || !strings.Contains(msg, "has not installed") {
		t.Fatalf("not installed: err = %v, want the client error naming the missing integration", err)
	}

	dbErr := errors.New("connection reset")
	_, err = e.svc.SetMTIntegrations(failingIntegrations{dbErr}).TranslateText(ctx, in)
	if _, ok := httputil.AsClientError(err); ok || !errors.Is(err, dbErr) {
		t.Fatalf("build error: err = %v, want the build error, not a client error", err)
	}
}
