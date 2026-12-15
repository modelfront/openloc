package apptest

import (
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/api"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/file"
	"openloc/internal/notification"
	"openloc/internal/testutil"
)

// NewTestRouterWithNotifications is the router with notifications written for
// real: emails land in the returned outbox. operators are the platform admins.
func NewTestRouterWithNotifications(pool *pgxpool.Pool, store file.BlobStore, operators []string) (chi.Router, *notification.Outbox) {
	outbox := notification.NewOutbox(100)
	sender := &notification.RecordingSender{Next: &notification.ConsoleSender{}, Outbox: outbox}
	deps := testDeps(pool, nil, "", testutil.TestAICatalog(pool), store)
	deps.PlatformAdminEmails = operators
	deps.EmailSender = sender
	deps.NotificationService = notification.NewService(db.New(pool), sender)
	return api.NewRouter(deps), outbox
}

// NewTestRouterWithNotificationService is NewTestRouterWithStorage that sends
// its notices through notif, as the server does.
func NewTestRouterWithNotificationService(pool *pgxpool.Pool, enqueuer api.TaskEnqueuer, store file.BlobStore, notif *notification.Service) chi.Router {
	deps := testDeps(pool, enqueuer, "", testutil.TestAICatalog(pool), store)
	deps.NotificationService = notif
	return api.NewRouter(deps)
}
