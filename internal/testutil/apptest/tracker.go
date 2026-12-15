package apptest

import (
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/api"
	"openloc/internal/appstore"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/file"
	"openloc/internal/notification"
	"openloc/internal/secrets"
	"openloc/internal/testutil"
	"openloc/internal/tracker"
)

// TrackerBaseURL is the test router's BASE_URL: the origin the embedded
// issue pages are framed by.
const TrackerBaseURL = "http://localhost:5173"

// NewTestRouterWithTracker is the router with the issue tracker at trackerURL
// (a trackertest.Fake), reached with the Store connection the test saves
// (trackertest.Connect). Notifications are written for real, emails land in
// the outbox. operators are the platform admins.
func NewTestRouterWithTracker(t testing.TB, pool *pgxpool.Pool, store file.BlobStore, trackerURL string, operators []string) (chi.Router, *tracker.Service, *notification.Outbox) {
	t.Helper()
	enc, err := secrets.NewEncryptor(testutil.TestAISecretsKey)
	if err != nil {
		t.Fatal(err)
	}
	q := db.New(pool)
	outbox := notification.NewOutbox(100)
	sender := &notification.RecordingSender{Next: &notification.ConsoleSender{}, Outbox: outbox}
	deps := testDeps(pool, nil, "", testutil.TestAICatalog(pool), store)
	deps.PlatformAdminEmails = operators
	deps.EmailSender = sender
	deps.NotificationService = notification.NewService(q, sender)
	deps.AppStore = appstore.NewService(q, enc, appstore.Config{StoreURL: "http://localhost:1", BaseURL: deps.BaseURL})
	deps.Tracker = tracker.NewService(q, deps.AppStore, trackerURL, deps.BaseURL,
		tracker.DeriveVerificationKey([]byte(deps.JWTSecret)))
	return api.NewRouter(deps), deps.Tracker, outbox
}
