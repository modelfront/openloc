// Package cms runs content connectors: a connection binds an installed
// cms_connector extension (pkg/extsdk) to one place in an external content
// system. A sync lists that place's items, fetches the new and changed ones
// and creates one project from the connection's template; every completed
// job is pushed back through the connector. The extension only speaks the
// content system's API; scheduling, change detection, project creation and
// delivery state live here.
package cms

import (
	"context"
	"errors"

	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/extension"
	"openloc/internal/file"
	"openloc/internal/limiter"
	"openloc/internal/planlimit"
	"openloc/internal/secrets"
)

// Ingester adds a document to a live project (implemented by *file.Handler).
type Ingester interface {
	Ingest(ctx context.Context, project db.Project, filename string, content []byte, opts file.IngestOptions) (file.IngestResult, error)
}

// Exporter renders one file's translation (implemented by
// *pipeline.Service).
type Exporter interface {
	ExportFile(ctx context.Context, tenantID, fileID int64, targetLang string) ([]byte, string, error)
}

// TaskEnqueuer queues sync and delivery tasks (implemented by
// *worker.Enqueuer): a sync, which may hold a worker for an hour, on the
// long-task queue; a delivery on the connector queue, whose small pool keeps
// deliveries from holding the short tasks' workers. Nil runs them in the
// caller.
type TaskEnqueuer interface {
	EnqueueLongTask(task *asynq.Task, opts ...asynq.Option) error
	EnqueueConnectorTask(task *asynq.Task, opts ...asynq.Option) error
}

// Service manages connections and runs syncs and deliveries.
type Service struct {
	q       db.Querier
	pool    *pgxpool.Pool
	enc     *secrets.Encryptor
	ext     *extension.Service
	files   Ingester
	limits  planlimit.Checker
	export  Exporter
	queue   TaskEnqueuer
	baseURL string
	// signInClients are the operator's client ids by integration id, and
	// relay the registered sign-in redirect address (connector sign-in).
	signInClients map[string]string
	relay         auth.OAuthRelay
	// tokens are signed-in connections' access tokens by connection id, and
	// renewing gives each sign-in server one renewal at a time, so one that
	// hangs delays only its own connections; renewAll is the total.
	tokens   extension.TokenCache[int64]
	renewing *limiter.Slots
	renewAll chan struct{}
}

// Deps wires a Service.
type Deps struct {
	Queries    db.Querier
	Pool       *pgxpool.Pool
	Encryptor  *secrets.Encryptor
	Extensions *extension.Service
	Files      Ingester
	// Limits stops a sync before it makes a project while the plan's storage
	// is full; nil limits nothing. Files refuses each file by itself.
	Limits planlimit.Checker
	Export Exporter
	// Queue is nil when tasks cannot be queued; they then run in the caller.
	Queue TaskEnqueuer
	// BaseURL is the app's address, for project links in pushes.
	BaseURL string
	// SignInClients are config.IntegrationSignInClients; Relay the sign-in
	// redirect address, shared with every staging host.
	SignInClients map[string]string
	Relay         auth.OAuthRelay
}

// New builds the service.
func New(d Deps) *Service {
	return &Service{
		q: d.Queries, pool: d.Pool, enc: d.Encryptor, ext: d.Extensions,
		files: d.Files, limits: d.Limits, export: d.Export, queue: d.Queue, baseURL: d.BaseURL,
		signInClients: d.SignInClients, relay: d.Relay, renewing: limiter.NewSlots(1), renewAll: make(chan struct{}, maxRenewals),
	}
}

// ErrNotFound means the tenant has no live connection with that id.
var ErrNotFound = errors.New("connection not found")

// InputError is a connection value the admin must fix. Field names the form
// field; the message is safe to show.
type InputError struct{ Field, Msg string }

func (e *InputError) Error() string { return e.Msg }

func inputErr(field, msg string) error { return &InputError{Field: field, Msg: msg} }

// Run kinds and statuses, as stored in cms_runs.
const (
	KindSync    = "sync"
	KindDeliver = "deliver"

	RunRunning   = "running"
	RunSucceeded = "succeeded"
	RunNoChanges = "no_changes"
	RunFailed    = "failed"
)
