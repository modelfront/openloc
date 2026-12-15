package pipeline_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"openloc/internal/enginehealth"
	"openloc/internal/extension"
	"openloc/internal/httputil"
	"openloc/internal/pipeline"
	"openloc/internal/testutil"
	"openloc/pkg/extsdk"
)

// notInstalled is an AI integrations double for a server that has not
// installed the provider's integration.
func notInstalled() *testutil.FakeEngines {
	return &testutil.FakeEngines{Reply: func(provider string, _ extsdk.CompleteRequest) (extsdk.CompleteResponse, error) {
		return extsdk.CompleteResponse{}, fmt.Errorf("the %s integration is not installed on this server: %w", provider, extension.ErrNotInstalled)
	}}
}

// assertNotInstalled checks that err names the engine and asks for the
// server's administrator, and that no retry is spent on it.
func assertNotInstalled(t *testing.T, err error, engineName, prefix string) {
	t.Helper()
	var unusable *pipeline.EngineUnusableError
	if !errors.As(err, &unusable) || unusable.Reason != enginehealth.NotInstalled || unusable.EngineName != engineName {
		t.Fatalf("err = %v, want the engine %q unusable: not installed", err, engineName)
	}
	if !pipeline.IsPermanent(err) {
		t.Errorf("err = %v, want Permanent: no retry installs the integration", err)
	}
	if !strings.HasPrefix(err.Error(), prefix) {
		t.Errorf("message = %q, want it to start with %q", err.Error(), prefix)
	}
}

// An AI engine whose integration this server has not installed fails the MT
// step, the AI step, the MT preview and a text with the message that sends
// the user to the server's administrator, as an MT engine does.
func TestIntegrationAIEngine_IntegrationNotInstalled(t *testing.T) {
	ctx := context.Background()

	t.Run("machine translation", func(t *testing.T) {
		e := newAIUsageEnv(t, notInstalled())
		engine := e.engine(t, "GPT translator", "mt", false)
		testutil.SeedMTRouterForProfile(t, e.q, e.tenant.ID, e.project.SettingsProfileID, nil, &engine.ID)
		_, err := e.svc.TranslateFile(ctx, e.tenant.ID, e.file.ID, "en", "fr", nil, pipeline.TranslatePhases{UseMT: true})
		assertNotInstalled(t, err, engine.Name, "Machine translation failed: ")
	})

	t.Run("AI step", func(t *testing.T) {
		e := newAIUsageEnv(t, notInstalled())
		if _, err := e.pool.Exec(ctx, `UPDATE translations SET active_text = 'Bonjour', origin = 'mt' WHERE id = $1`, e.tr.ID); err != nil {
			t.Fatalf("seed MT text: %v", err)
		}
		engine := e.engine(t, "GPT reviewer", "qe_ape", true)
		job := testutil.SeedJob(t, e.q, e.file.ID, "fr")
		routerID := testutil.SeedRouterForEngine(t, e.q, e.tenant.ID, engine.ID)
		testutil.SeedAIJobStepWithRouter(t, e.q, e.project.SettingsProfileID, job.ID, routerID)
		_, err := e.svc.RunAIStep(ctx, e.tenant.ID, job.ID, nil)
		assertNotInstalled(t, err, engine.Name, "The AI step could not complete: ")
	})

	t.Run("MT preview", func(t *testing.T) {
		e := newAIUsageEnv(t, notInstalled())
		engine := e.engine(t, "GPT translator", "mt", false)
		testutil.SeedMTRouterForProfile(t, e.q, e.tenant.ID, e.project.SettingsProfileID, nil, &engine.ID)
		_, err := e.svc.MTPreview(ctx, e.tenant.ID, e.file.ID, "en", "fr", "Hello world", "", e.tr.ID)
		if msg, ok := httputil.AsClientError(err); !ok || !strings.Contains(msg, "has not installed") {
			t.Fatalf("err = %v, want the client error naming the missing integration", err)
		}
	})

	t.Run("text", func(t *testing.T) {
		e := newAIUsageEnv(t, notInstalled())
		engine := e.engine(t, "GPT translator", "mt", false)
		testutil.SeedMTRouterForProfile(t, e.q, e.tenant.ID, e.project.SettingsProfileID, nil, &engine.ID)
		_, err := e.svc.TranslateText(ctx, pipeline.TextInput{TenantID: e.tenant.ID, SettingsProfileID: e.project.SettingsProfileID, SourceLang: "en", TargetLang: "fr", Text: "Hello world"})
		if msg, ok := httputil.AsClientError(err); !ok || !strings.Contains(msg, "has not installed") {
			t.Fatalf("err = %v, want the client error naming the missing integration", err)
		}
	})
}

// An AI engine on an integration from the Store whose Store access stopped
// fails the MT step, the AI step, the MT preview and a text with the
// message that says so, once, as a missing integration does.
func TestIntegrationAIEngine_StoreStopped(t *testing.T) {
	ctx := context.Background()
	stopped := func() *testutil.FakeEngines {
		return &testutil.FakeEngines{Reply: func(string, extsdk.CompleteRequest) (extsdk.CompleteResponse, error) {
			return extsdk.CompleteResponse{}, fmt.Errorf("complete: %w", &extension.StoreAccessError{Msg: "stopped"})
		}}
	}
	assertStopped := func(t *testing.T, err error, engineName, prefix string) {
		t.Helper()
		var unusable *pipeline.EngineUnusableError
		if !errors.As(err, &unusable) || unusable.Reason != enginehealth.StoreStopped || unusable.EngineName != engineName {
			t.Fatalf("err = %v, want the engine %q unusable: Store access stopped", err, engineName)
		}
		if !pipeline.IsPermanent(err) || !strings.HasPrefix(err.Error(), prefix) {
			t.Errorf("err = %v, want Permanent, starting with %q", err, prefix)
		}
	}

	t.Run("machine translation", func(t *testing.T) {
		e := newAIUsageEnv(t, stopped())
		engine := e.engine(t, "GPT translator", "mt", false)
		testutil.SeedMTRouterForProfile(t, e.q, e.tenant.ID, e.project.SettingsProfileID, nil, &engine.ID)
		_, err := e.svc.TranslateFile(ctx, e.tenant.ID, e.file.ID, "en", "fr", nil, pipeline.TranslatePhases{UseMT: true})
		assertStopped(t, err, engine.Name, "Machine translation failed: ")
	})

	t.Run("AI step", func(t *testing.T) {
		e := newAIUsageEnv(t, stopped())
		if _, err := e.pool.Exec(ctx, `UPDATE translations SET active_text = 'Bonjour', origin = 'mt' WHERE id = $1`, e.tr.ID); err != nil {
			t.Fatalf("seed MT text: %v", err)
		}
		engine := e.engine(t, "GPT reviewer", "qe_ape", true)
		job := testutil.SeedJob(t, e.q, e.file.ID, "fr")
		routerID := testutil.SeedRouterForEngine(t, e.q, e.tenant.ID, engine.ID)
		testutil.SeedAIJobStepWithRouter(t, e.q, e.project.SettingsProfileID, job.ID, routerID)
		_, err := e.svc.RunAIStep(ctx, e.tenant.ID, job.ID, nil)
		assertStopped(t, err, engine.Name, "The AI step could not complete: ")
	})

	for name, run := range map[string]func(e *aiUsageEnv) error{
		"MT preview": func(e *aiUsageEnv) error {
			_, err := e.svc.MTPreview(ctx, e.tenant.ID, e.file.ID, "en", "fr", "Hello world", "", e.tr.ID)
			return err
		},
		"text": func(e *aiUsageEnv) error {
			_, err := e.svc.TranslateText(ctx, pipeline.TextInput{TenantID: e.tenant.ID, SettingsProfileID: e.project.SettingsProfileID, SourceLang: "en", TargetLang: "fr", Text: "Hello world"})
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := newAIUsageEnv(t, stopped())
			engine := e.engine(t, "GPT translator", "mt", false)
			testutil.SeedMTRouterForProfile(t, e.q, e.tenant.ID, e.project.SettingsProfileID, nil, &engine.ID)
			if msg, ok := httputil.AsClientError(run(e)); !ok || !strings.Contains(msg, "Store access it needs has stopped") {
				t.Fatalf("got %q (client error %v), want the client error naming the stopped Store access", msg, ok)
			}
		})
	}
}

// An engine on the organization's own integration that is no longer a
// language model (an update dropped ai_engine) fails machine translation and
// the AI step once, with a message that names the engine and where to fix it.
func TestIntegrationAIEngine_NotALanguageModel(t *testing.T) {
	ctx := context.Background()
	assertRefused := func(t *testing.T, err error, engineName, prefix string) {
		t.Helper()
		msg, ok := httputil.AsClientError(err)
		if !ok || !strings.HasPrefix(msg, prefix) || !strings.Contains(msg, `"`+engineName+`"`) || !strings.Contains(msg, "no longer a language model") {
			t.Fatalf("err = %v, want the client message for %q starting with %q", err, engineName, prefix)
		}
		if !pipeline.IsPermanent(err) {
			t.Errorf("err = %v, want Permanent: no retry makes it a language model", err)
		}
	}
	// FakeEngines answers that no ext: provider is the organization's
	// language model.
	ownKey := func(e *aiUsageEnv) {
		var enc string
		if err := e.pool.QueryRow(ctx, `SELECT api_key_encrypted FROM ai_vendor_tokens WHERE id = $1`, e.tokenID).Scan(&enc); err != nil {
			t.Fatalf("read key: %v", err)
		}
		e.tokenID = testutil.SeedAIVendorToken(t, e.q, e.tenant.ID, "ext:gone-ai", "Gone", enc).ID
	}

	t.Run("machine translation", func(t *testing.T) {
		e := newAIUsageEnv(t, &testutil.FakeEngines{})
		ownKey(e)
		engine := e.engine(t, "Own translator", "mt", false)
		testutil.SeedMTRouterForProfile(t, e.q, e.tenant.ID, e.project.SettingsProfileID, nil, &engine.ID)
		_, err := e.svc.TranslateFile(ctx, e.tenant.ID, e.file.ID, "en", "fr", nil, pipeline.TranslatePhases{UseMT: true})
		assertRefused(t, err, engine.Name, "Machine translation failed: ")
	})

	t.Run("AI step", func(t *testing.T) {
		e := newAIUsageEnv(t, &testutil.FakeEngines{})
		ownKey(e)
		if _, err := e.pool.Exec(ctx, `UPDATE translations SET active_text = 'Bonjour', origin = 'mt' WHERE id = $1`, e.tr.ID); err != nil {
			t.Fatalf("seed MT text: %v", err)
		}
		engine := e.engine(t, "Own reviewer", "qe_ape", true)
		job := testutil.SeedJob(t, e.q, e.file.ID, "fr")
		routerID := testutil.SeedRouterForEngine(t, e.q, e.tenant.ID, engine.ID)
		testutil.SeedAIJobStepWithRouter(t, e.q, e.project.SettingsProfileID, job.ID, routerID)
		_, err := e.svc.RunAIStep(ctx, e.tenant.ID, job.ID, nil)
		assertRefused(t, err, engine.Name, "The AI step could not complete: ")
	})
}
