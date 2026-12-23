package tracker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/logging"
	"openloc/internal/notification"
	"openloc/internal/promexport"
	"openloc/pkg/trackerapi"
)

// TaskSync sends the membership changes the tracker must hear of, then tells
// users what the tracker's events say. Producer: the asynq scheduler in
// cmd/server/main.go, every minute. Consumer: Syncer.HandleSync.
const TaskSync = "scheduler:tracker-sync"

// NewSyncTask returns the task the scheduler enqueues.
func NewSyncTask() *asynq.Task { return asynq.NewTask(TaskSync, nil) }

// eventsBatch events are read at a time, eventsPages pages a run.
const (
	eventsBatch = 100
	eventsPages = 10
)

// SyncLastSuccess is when a sync run last ended without error on this
// replica, in Unix seconds: a run that keeps failing shows as a time that
// stops moving.
var SyncLastSuccess = promexport.NewGauge("tracker_sync_last_success_timestamp_seconds",
	"When the issue tracker sync last ended without error, in Unix seconds.")

// Notifier rings the bell and sends the email (*notification.Service).
type Notifier interface {
	Send(ctx context.Context, e notification.Event) error
	SendBells(ctx context.Context, e notification.Event, recipients []int64) error
}

// Syncer runs the sync task.
type Syncer struct {
	svc      *Service
	notifier Notifier
	lock     Locker
}

// NewSyncer returns the task's consumer; lock keeps runs apart.
// The last-success clock starts with the process, so a sync that never
// succeeds after a start still raises the stale alert.
func NewSyncer(svc *Service, notifier Notifier, lock Locker) *Syncer {
	SyncLastSuccess.SetToCurrentTime()
	return &Syncer{svc: svc, notifier: notifier, lock: lock}
}

// RegisterHandlers wires the task onto the shared asynq mux.
func (s *Syncer) RegisterHandlers(mux *asynq.ServeMux) { mux.HandleFunc(TaskSync, s.HandleSync) }

// HandleSync runs one sync. The next minute's run is the retry, so a failure
// is logged and not returned: a task with no retries would count as failed
// for good, with a notice, every minute of an outage. A sync that keeps
// failing shows as SyncLastSuccess standing still, which the alert reads.
func (s *Syncer) HandleSync(ctx context.Context, _ *asynq.Task) error {
	if err := s.Sync(ctx); err != nil {
		logging.Warn(ctx, err, "the issue tracker sync failed", "tracker-sync-failed", logging.TaskType(TaskSync))
	}
	return nil
}

// Sync pushes the outbox, then reads the events, the second even when the
// first fails. A run that finds another one going does nothing. On a server
// that names no tracker it only drops the role changes; without tracker
// access it keeps the changes for later.
func (s *Syncer) Sync(ctx context.Context) error {
	unlock, ok, err := s.lock.TryLock(ctx)
	if err != nil || !ok {
		return err
	}
	defer unlock()
	q := s.svc.q
	if !s.svc.Configured() {
		if err := q.DeleteTrackerOutboxRoles(ctx); err != nil {
			return fmt.Errorf("drop tracker role changes: %w", err)
		}
		SyncLastSuccess.SetToCurrentTime()
		return nil
	}
	if err := q.PruneTrackerOutbox(ctx); err != nil {
		return fmt.Errorf("prune tracker outbox: %w", err)
	}
	if err := q.PruneTrackerEventReceipts(ctx); err != nil {
		return fmt.Errorf("prune tracker receipts: %w", err)
	}
	err = errors.Join(s.pushOutbox(ctx), s.readEvents(ctx))
	var ue *UnavailableError
	if errors.As(err, &ue) {
		// No access is the store connection's state, shown on its page.
		err = nil
	}
	if err == nil {
		SyncLastSuccess.SetToCurrentTime()
	}
	return err
}

// readEvents reads the events after the stored cursor and tells users. An
// event is recorded once told, so one delivered twice tells nobody twice; a
// failure to tell stops the run before the cursor moves, and the next run
// tells it again.
func (s *Syncer) readEvents(ctx context.Context) error {
	q := s.svc.q
	for range eventsPages {
		st, err := q.GetTrackerClientState(ctx)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("get tracker state: %w", err)
		}
		var page trackerapi.Events
		query := url.Values{trackerapi.QueryAfter: {strconv.FormatInt(st.EventsAfter, 10)},
			trackerapi.QueryLimit: {strconv.Itoa(eventsBatch)}}
		if err := s.svc.callWith(ctx, request{method: http.MethodGet, path: trackerapi.PathEvents, query: query, retry: true},
			&page, true); err != nil {
			return err
		}
		for _, e := range page.Data {
			if err := s.tellOnce(ctx, e); err != nil {
				return err
			}
			if err := q.SetTrackerEventsAfter(ctx, e.ID); err != nil {
				return fmt.Errorf("save tracker cursor: %w", err)
			}
		}
		if page.Next > st.EventsAfter {
			if err := q.SetTrackerEventsAfter(ctx, page.Next); err != nil {
				return fmt.Errorf("save tracker cursor: %w", err)
			}
		}
		if !page.HasMore {
			return nil
		}
	}
	return nil
}

func (s *Syncer) tellOnce(ctx context.Context, e trackerapi.Event) error {
	q := s.svc.q
	told, err := q.TrackerEventTold(ctx, e.ID)
	if err != nil {
		return fmt.Errorf("get tracker event: %w", err)
	}
	if told {
		return nil
	}
	if err := s.tell(ctx, e); err != nil {
		return err
	}
	if err := q.RecordTrackerEvent(ctx, e.ID); err != nil {
		return fmt.Errorf("record tracker event: %w", err)
	}
	return nil
}

// tell rings the bell and sends the email an event asks for, as the
// built-in tracker did. An event of an org or a reporter gone from this
// server tells nobody.
func (s *Syncer) tell(ctx context.Context, e trackerapi.Event) error {
	var p trackerapi.EventPayload
	if err := json.Unmarshal(e.Payload, &p); err != nil {
		logging.Warn(ctx, err, "skipped a tracker event that does not decode", "tracker-event-invalid")
		return nil
	}
	q := s.svc.q
	if _, err := q.GetTrackerEventTenant(ctx, e.OrgID); errors.Is(err, pgx.ErrNoRows) {
		return nil
	} else if err != nil {
		return fmt.Errorf("get event org: %w", err)
	}
	ev := notification.Event{TenantID: e.OrgID, ActorName: p.ActorName, IssueID: e.IssueID, IssueTitle: p.Title,
		Link: s.svc.link(e.IssueID)}
	switch e.Kind {
	case trackerapi.EventIssueUpdated:
		live, err := q.TrackerMemberIsLive(ctx, db.TrackerMemberIsLiveParams{TenantID: e.OrgID, UserID: p.ReporterID})
		if err != nil {
			return fmt.Errorf("get event reporter: %w", err)
		}
		if !live {
			return nil
		}
		ev.Type, ev.RecipientID = notification.EventIssueUpdated, p.ReporterID
		ev.IssueSubjectTitle, ev.IssueStatus, ev.Reason = p.SubjectTitle, p.Status, p.Reason
		ev.Thread = IssueThread(s.svc.hosts.App, e.IssueID, p.CreatedAt)
		return s.notifier.Send(ctx, ev)
	case trackerapi.EventIssueResolved:
		managers, err := q.ListTrackerTenantManagerIDs(ctx, e.OrgID)
		if err != nil {
			return fmt.Errorf("list org managers: %w", err)
		}
		recipients := make([]int64, 0, len(managers))
		for _, id := range managers {
			if id != p.ReporterID {
				recipients = append(recipients, id)
			}
		}
		ev.Type = notification.EventIssueResolved
		return s.notifier.SendBells(ctx, ev, recipients)
	}
	return nil
}
