package pipeline

import (
	"context"
	"errors"
	"fmt"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/extension"
	"openloc/internal/mt"
)

// failingFactory is an engine factory that always fails with err.
func failingFactory(err error) engineFactory {
	return func(context.Context, int64, string, string, string, map[string]any) (mt.Engine, error) {
		return nil, err
	}
}

func newMissingEngineService(factory engineFactory, engineType string) *Service {
	mq := newMockQuerier()
	mq.addFileProject(1, 10, nil, "en", []string{"de"})
	eng := mq.mtEngines[10]
	eng.EngineType = engineType
	mq.mtEngines[10] = eng
	mq.untranslated[1] = []db.ListUntranslatedByFileRow{
		{ID: 100, SegmentID: 1, TargetLanguage: "de", SourceText: "Hello"},
	}
	svc := newService(mq, &passthroughTxRunner{q: mq}, nil, factory).SetTMSearch(mq, nil)
	if factory == nil {
		svc.engineFactory = svc.integrationEngine
	}
	return svc
}

// A router that points at an engine whose integration cannot be used fails
// the run, naming the engine and who can fix it, instead of skipping MT as
// if no engine were set up. No retry fixes it.
func TestTranslateFile_MTEngineWithoutIntegrationFails(t *testing.T) {
	const notInstalled = `Machine translation failed: the engine "mock" uses an integration this server has not installed. Ask your server administrator to install it.`
	const noIntegration = `Machine translation failed: the engine "mock" uses a provider OpenLoc has no integration for. Choose another engine in the MT router that uses it.`
	const removed = `Machine translation failed: the engine "mock" uses a custom provider that is no longer added. Install it again on Integrations.`
	cases := []struct {
		name, engineType, want string
		err                    error
	}{
		{"pre-installed, not installed", "mock", notInstalled, fmt.Errorf("mock: %w", extension.ErrNotInstalled)},
		{"not an MT engine", "mock", notInstalled, fmt.Errorf("integration x: %w", extension.ErrNotMTEngine)},
		{"no integration in OpenLoc", "libretranslate", noIntegration, fmt.Errorf("libretranslate: %w", extension.ErrNotInstalled)},
		{"own integration removed", "ext:own", removed, fmt.Errorf("ext:own: %w", extension.ErrNotInstalled)},
		// No integrations wired on this server.
		{"not configured", "ext:own", notInstalled, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			factory := failingFactory(tc.err)
			if tc.err == nil {
				factory = nil
			}
			out, err := newMissingEngineService(factory, tc.engineType).TranslateFile(context.Background(), 1, 1, "en", "de", nil, FullPipeline)
			if err == nil {
				t.Fatalf("TranslateFile succeeded (MT skip %q), want the run to fail", out.MTSkipReason)
			}
			if err.Error() != tc.want {
				t.Errorf("err = %q\nwant %q", err.Error(), tc.want)
			}
			var unusable *EngineUnusableError
			if !errors.As(err, &unusable) || !IsPermanent(err) {
				t.Errorf("err = %v, want a Permanent *EngineUnusableError", err)
			}
		})
	}
}

// Any other failure to build the engine (a database error) fails the run so
// the worker retries it, instead of skipping MT.
func TestTranslateFile_MTEngineBuildErrorIsARunError(t *testing.T) {
	dbErr := errors.New("connection reset")
	out, err := newMissingEngineService(failingFactory(dbErr), "mock").TranslateFile(context.Background(), 1, 1, "en", "de", nil, FullPipeline)
	if !errors.Is(err, dbErr) {
		t.Fatalf("err = %v (MT skip %q), want the build error", err, out.MTSkipReason)
	}
	if IsPermanent(err) {
		t.Error("a database error must stay retryable")
	}
}
