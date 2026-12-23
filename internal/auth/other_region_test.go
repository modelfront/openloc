package auth_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"openloc/internal/auth"
	"openloc/internal/config"
	"openloc/internal/errtrack"
	"openloc/internal/errtrack/errtracktest"
	"openloc/internal/testutil"
)

// silentStore never answers: it reports the time it was given.
type silentStore struct{ given time.Duration }

func (s *silentStore) FindOrganization(ctx context.Context, _ string) ([]string, error) {
	if deadline, ok := ctx.Deadline(); ok {
		s.given = time.Until(deadline)
	}
	return nil, context.DeadlineExceeded
}

// A Store that never answers holds a sign-up for a few seconds at most, and
// error tracking hears of it.
func TestCreateOrg_SilentStoreIsNotWaitedFor(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	h := auth.NewHandler(q, pool, testutil.TestJWTSecret, appBase, false, nil, nil)
	h.SetHosting("eu", []config.HostingInstance{{Region: "us", URL: "https://us.openloc.example"}})
	store := &silentStore{}
	h.SetOrgFinder(store)
	r := chi.NewRouter()
	r.Use(auth.RequireIdentity(testutil.TestJWTSecret, auth.SessionUserLookup(q), func(context.Context, int64, int64) (string, error) { return "", nil }))
	r.Post("/api/auth/orgs", h.HandleCreateOrg)

	notices := errtracktest.Install(t)
	person := testutil.IdentityJWT(testutil.SeedIdentity(t, q, "ana@acme.example").ID)
	rec := testutil.DoRequestWithRawToken(t, r, "POST", "/api/auth/orgs", map[string]any{"accept_store_terms": true}, person)
	testutil.AssertStatus(t, rec, http.StatusCreated)
	if store.given <= 0 || store.given > 5*time.Second {
		t.Errorf("the Store got %v to answer, want a few seconds", store.given)
	}
	if n := notices.One(t); n.ErrorClass != errtrack.ClassDependencyDegraded {
		t.Errorf("notice class = %q", n.ErrorClass)
	}
}
