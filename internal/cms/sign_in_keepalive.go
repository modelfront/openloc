package cms

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5/pgtype"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/extension"
	"openloc/internal/logging"
)

// TaskSignInKeepAlive renews the signed-in connections that were not used
// for a while: vendors drop a refresh token left unused (Salesforce after 30
// days by default), and a connection syncing only on request may sit idle.
const TaskSignInKeepAlive = "scheduler:cms-sign-in-keepalive"

// keepAliveAfter is how long a refresh token may sit unused before the
// keep-alive renews it: well inside the shortest idle limit we know of.
const keepAliveAfter = 7 * 24 * time.Hour

// keepAlivePage is how many connections the keep-alive reads at once; a
// variable so a test can lower it.
var keepAlivePage int32 = 500

// NewSignInKeepAliveTask returns the task the scheduler enqueues. No payload.
func NewSignInKeepAliveTask() *asynq.Task { return asynq.NewTask(TaskSignInKeepAlive, nil) }

// KeepSignInsAlive drops sign-ins nobody finished and renews the refresh
// tokens of signed-in connections not renewed for keepAliveAfter. A refused
// one marks its connection's sign-in lost (renewToken). Any other failure
// does not stop the rest: it fails the run at the end, so the task is retried
// for the ones left and reported when the retries fail too.
func (s *Service) KeepSignInsAlive(ctx context.Context) error {
	if _, err := s.q.DeleteExpiredCMSSignInStates(ctx); err != nil {
		return fmt.Errorf("delete expired sign-ins: %w", err)
	}
	before := pgtype.Timestamptz{Time: time.Now().Add(-keepAliveAfter), Valid: true}
	var after int64
	var failed int
	var first error
	for {
		due, err := s.q.ListCMSConnectionsToKeepAlive(ctx, db.ListCMSConnectionsToKeepAliveParams{Before: before, AfterID: after, MaxRows: keepAlivePage})
		if err != nil {
			return fmt.Errorf("list sign-ins to renew: %w", err)
		}
		if len(due) == 0 {
			break
		}
		for _, d := range due {
			after = d.ID
			err := s.keepAlive(ctx, d.TenantID, d.ID)
			var lost *InputError
			if err == nil || errors.As(err, &lost) || errors.Is(err, ErrNotFound) {
				continue // shown on the connection, or removed meanwhile
			}
			logging.Warn(ctx, err, "a connector sign-in could not be renewed", "cms-sign-in-renew-failed",
				logging.TenantID(d.TenantID))
			failed++
			if first == nil {
				first = err
			}
		}
	}
	if first != nil {
		return fmt.Errorf("%d connector sign-ins could not be renewed, the first: %w", failed, first)
	}
	return nil
}

func (s *Service) keepAlive(ctx context.Context, tenantID, id int64) error {
	conn, err := s.Get(ctx, tenantID, id)
	if err != nil {
		return err
	}
	inst, err := s.ext.Get(ctx, tenantID, conn.ExtID)
	if errors.Is(err, extension.ErrNotInstalled) {
		return nil // the connection waits for its connector, as a sync does
	}
	if err != nil {
		return err
	}
	clientID, ok := s.signInClient(inst)
	if !ok {
		return nil
	}
	_, err = s.renewToken(ctx, tenantID, id, inst, conn.SignInLogin, clientID)
	return err
}
