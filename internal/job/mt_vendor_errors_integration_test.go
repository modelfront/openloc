package job_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/errtrack"
	"openloc/internal/errtrack/errtracktest"
	"openloc/internal/extension"
	"openloc/internal/mt"
	"openloc/internal/secrets"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/pkg/extsdk"
)

// failingMT is every MT integration failing a translation with err, while
// it lists en and de.
type failingMT struct{ err error }

func (f failingMT) MTIntegration(context.Context, int64, string, string, string, map[string]any) (mt.Integration, error) {
	return f, nil
}
func (failingMT) TagsXML() bool    { return false }
func (failingMT) Endpoint() string { return "https://mt.example.com" }
func (f failingMT) Translate(context.Context, string, string, string, []string) ([]string, error) {
	return nil, f.err
}
func (failingMT) Languages(context.Context) (extsdk.LanguagesResponse, error) {
	return extsdk.LanguagesResponse{Sources: []string{"en", "de"}, Targets: []string{"en", "de"}}, nil
}

// An MT integration whose vendor rejects the user's key, plan or rate is the
// user's to fix: MT preview and Apply MT answer 400 with a message that says
// so, and Honeybadger hears nothing. A vendor that is down may be our
// integration: 502, and the request is reported.
func TestIntegrationMTVendorErrors(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	enc, err := secrets.NewEncryptor(testutil.TestAISecretsKey)
	if err != nil {
		t.Fatalf("encryptor: %v", err)
	}
	sealed, err := enc.Encrypt("deepl-key")
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}

	cases := []struct {
		name       string
		engineType string
		err        *extension.CallError
		wantStatus int
		wantText   string
		wantNotice bool
	}{
		{"key rejected", "deepl", &extension.CallError{Kind: extsdk.ErrorAuth, VendorStatus: http.StatusForbidden}, http.StatusBadRequest, "DeepL rejected the API key", false},
		{"quota used up", "deepl", &extension.CallError{Kind: extsdk.ErrorQuota, VendorStatus: 456}, http.StatusBadRequest, "has no credit left", false},
		{"rate limited", "deepl", &extension.CallError{Kind: extsdk.ErrorRateLimit, VendorStatus: http.StatusTooManyRequests}, http.StatusBadRequest, "is limiting requests", false},
		{"vendor down", "deepl", &extension.CallError{Kind: extsdk.ErrorProvider, VendorStatus: http.StatusServiceUnavailable}, http.StatusBadGateway, "is having a problem right now", true},
	}
	for i, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			c.err.Msg = "vendor says no"
			router := apptest.NewTestRouterWithMTIntegrations(pool, failingMT{err: c.err})
			tenant := testutil.SeedTenant(t, q, fmt.Sprintf("MTVendorErrCo%d", i))
			owner := testutil.SeedUserWithRole(t, q, tenant.ID, fmt.Sprintf("owner%d@mtvendorerr.test", i), "pass", "owner")
			project := testutil.SeedProject(t, q, tenant.ID, "Vendor errors", "en", []string{"de"})
			file := testutil.SeedFile(t, q, project.ID, "f.json", db.FileFormatJsonI18n)
			seg := testutil.SeedSegment(t, q, file.ID, "Hello world", 0)
			testutil.SeedTranslation(t, q, seg.ID, "de", db.TranslationStatusNeedsReview)
			job := testutil.SeedJob(t, q, file.ID, "de")
			params := db.CreateMTEngineParams{Name: "Vendor", EngineType: c.engineType, Enabled: true, TenantID: tenant.ID}
			tok := testutil.SeedAIVendorTokenBase(t, q, tenant.ID, "deepl", "DeepL key", sealed, "https://api.deepl.com")
			params.TokenID = &tok.ID
			engine, err := q.CreateMTEngine(ctx, params)
			if err != nil {
				t.Fatalf("create engine: %v", err)
			}
			testutil.SeedMTRouterForProfile(t, q, tenant.ID, project.SettingsProfileID, &engine.ID, nil)

			requests := map[string]func() *httptest.ResponseRecorder{
				"preview": func() *httptest.ResponseRecorder {
					return testutil.DoRequestWithRole(t, router, "GET",
						fmt.Sprintf("/api/jobs/%d/mt-preview?source_text=Hello%%20world", job.ID), nil, owner.ID, tenant.ID, "owner")
				},
				"apply": func() *httptest.ResponseRecorder {
					return testutil.DoRequestWithRole(t, router, "POST",
						fmt.Sprintf("/api/jobs/%d/mt-apply", job.ID), nil, owner.ID, tenant.ID, "owner")
				},
			}
			for _, name := range []string{"preview", "apply"} {
				notices := errtracktest.Install(t)
				rec := requests[name]()
				if rec.Code != c.wantStatus {
					t.Fatalf("%s: status %d, want %d (body %s)", name, rec.Code, c.wantStatus, rec.Body.String())
				}
				if !strings.Contains(rec.Body.String(), c.wantText) {
					t.Errorf("%s: body should say %q, got %s", name, c.wantText, rec.Body.String())
				}
				if strings.Contains(rec.Body.String(), "vendor says no") {
					t.Errorf("%s: the vendor's own text reached the client: %s", name, rec.Body.String())
				}
				got := 0
				for _, n := range notices.Notices() {
					if n.ErrorClass == errtrack.ClassHTTPServerError {
						got++
					}
				}
				if want := map[bool]int{true: 1, false: 0}[c.wantNotice]; got != want {
					t.Errorf("%s: %d HTTPServerError notices, want %d", name, got, want)
				}
			}
		})
	}
}
