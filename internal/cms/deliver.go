package cms

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"openloc/internal/database"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/extension"
	"openloc/internal/httputil"
	"openloc/internal/llmdebug"
	"openloc/internal/logging"
	"openloc/internal/textutil"
	"openloc/pkg/extsdk"
)

const (
	// maxDeliveryAttempts ends retries of a push that keeps failing; saving
	// the connection again retries it.
	maxDeliveryAttempts = 8
	maxRetryDelaySecs   = 6 * 60 * 60
	maxGroupsPerSweep   = 200
	// One push_translations call carries at most maxPushFiles files or this
	// many bytes, so it finishes well inside the host's two-minute call limit.
	maxPushBytes = 16 << 20
	// deliverLease outlasts deliverTimeout, so a running delivery's rows are
	// never taken by a second one.
	deliverLease = deliverTimeout + 5*time.Minute
	// queuedFor is how long a queued group is not queued again; a task lost
	// on the way is queued again after it.
	queuedFor    = 10 * time.Minute
	markAttempts = 3
)

// closingTimeout bounds the writes that record how a task ended.
var closingTimeout = 15 * time.Second

// maxPushFiles is the most files one push_translations call carries. A
// variable so tests can lower it.
var maxPushFiles = 50

// maxRowsPerDelivery bounds one delivery task, so it ends well inside
// deliverTimeout; the rest of a large group waits for the next sweep.
// A variable so tests can lower it.
var maxRowsPerDelivery = 4 * maxPushFiles

// SweepDeliveries pushes every due (project, language) group: through the
// queue when there is one, otherwise here. The deliveries themselves are
// kept in step with the jobs by the cms_job_status trigger.
func (s *Service) SweepDeliveries(ctx context.Context) error {
	groups, err := s.q.QueueDueCMSDeliveryGroups(ctx, db.QueueDueCMSDeliveryGroupsParams{
		MaxRows: maxGroupsPerSweep, QueuedMinutes: int32(queuedFor / time.Minute),
	})
	if err != nil {
		return fmt.Errorf("list due deliveries: %w", err)
	}
	var errs []error
	for _, g := range groups {
		if s.queue != nil {
			// A group that could not be queued is due again at once: only
			// it waits for the next sweep, not the ones after it.
			if err := enqueueDeliver(s.queue, g.TenantID, g.ProjectID, g.TargetLanguage); err != nil {
				errs = append(errs, err, s.q.UnqueueCMSDeliveries(ctx, db.UnqueueCMSDeliveriesParams{
					TenantID: g.TenantID, ProjectID: g.ProjectID, TargetLanguage: g.TargetLanguage,
				}))
			}
			continue
		}
		if err := s.Deliver(ctx, g.TenantID, g.ProjectID, g.TargetLanguage); err != nil {
			logging.Error(ctx, err, "content connector delivery failed", "cms-deliver-error",
				logging.TenantID(g.TenantID), logging.ProjectID(g.ProjectID), logging.TargetLang(g.TargetLanguage))
		}
	}
	return errors.Join(errs...)
}

// Deliver pushes the completed, undelivered jobs of one project and language
// and records it as one run. The files go in chunks of at most maxPushFiles
// files or maxPushBytes bytes, one push_translations call each, so a large
// project never outgrows one call's time limit; each chunk is marked
// delivered as it lands. A push that fails is retried later with a growing
// delay, unless the content system refused it.
func (s *Service) Deliver(ctx context.Context, tenantID, projectID int64, lang string) error {
	// The connector's calls land in the org's LLM call log.
	ctx = llmdebug.WithMeta(ctx, llmdebug.Meta{TenantID: tenantID})
	// The group's queued task is running: its rows may be queued again as
	// soon as they are due, also when another delivery of the project holds
	// the lock and this one leaves them for the next sweep.
	if err := s.q.UnqueueCMSDeliveries(ctx, db.UnqueueCMSDeliveriesParams{
		TenantID: tenantID, ProjectID: projectID, TargetLanguage: lang,
	}); err != nil {
		return fmt.Errorf("unqueue deliveries: %w", err)
	}
	release, locked, err := s.lockProject(ctx, projectID)
	if err != nil {
		return err
	}
	if !locked {
		return nil // another delivery of the project runs; these rows stay due
	}
	defer release()
	rows, err := s.q.ClaimPendingCMSDeliveries(ctx, db.ClaimPendingCMSDeliveriesParams{
		TenantID: tenantID, ProjectID: projectID, TargetLanguage: lang, LeaseSeconds: deliverLease.Seconds(),
		MaxRows: int32(maxRowsPerDelivery),
	})
	if err != nil || len(rows) == 0 {
		return err
	}
	sort.Slice(rows, func(i, j int) bool {
		return rows[i].Path < rows[j].Path || rows[i].Path == rows[j].Path && rows[i].ID < rows[j].ID
	})
	ids := make([]int64, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	conn, err := s.Get(ctx, tenantID, rows[0].ConnectionID)
	if errors.Is(err, ErrNotFound) {
		return s.q.FailCMSDeliveries(ctx, db.FailCMSDeliveriesParams{TenantID: tenantID, Ids: ids, Error: "The connection was removed."})
	}
	if err != nil {
		return err // the lease ends and the group is due again
	}
	// Any other reason the connector cannot be loaded fails the push below
	// and is recorded like one.
	c, connErr := s.connector(ctx, conn)
	if errors.Is(connErr, errConnectorMissing) {
		// Removed after the sweep queued the group: the rows wait, untried,
		// and the sweep skips them until the connector is uploaded again.
		return s.q.ReleaseCMSDeliveries(ctx, db.ReleaseCMSDeliveriesParams{TenantID: tenantID, Ids: ids})
	}
	proj, err := s.q.GetProject(ctx, db.GetProjectParams{ID: projectID, TenantID: tenantID})
	if errors.Is(err, pgx.ErrNoRows) {
		return s.q.FailCMSDeliveries(ctx, db.FailCMSDeliveriesParams{TenantID: tenantID, Ids: ids, Error: "The project was deleted."})
	}
	if err != nil {
		return fmt.Errorf("get project: %w", err)
	}
	run, err := s.q.CreateCMSRun(ctx, db.CreateCMSRunParams{
		TenantID: tenantID, ConnectionID: conn.ID, Kind: KindDeliver, ProjectID: &projectID, TargetLanguage: lang,
	})
	if err != nil {
		return fmt.Errorf("record delivery: %w", err)
	}
	var res pushResult
	pushErr := connErr
	if connErr == nil {
		res, pushErr = s.push(ctx, c, conn, proj, lang, rows)
	}

	// The run's end is written even when the task's context ran out.
	wctx, cancel := closingContext(ctx)
	defer cancel()
	finish := db.FinishCMSRunParams{
		TenantID: tenantID, ID: run.ID, Status: RunSucceeded, ItemsChanged: int32(res.delivered), Skipped: []byte("[]"), ExternalUrl: res.link,
	}
	// The rows not handled get the push error alone; the run's error adds
	// the refused files, whose rows keep their own reasons.
	var msgs []string
	if pushErr != nil {
		logging.Warn(ctx, pushErr, "content connector push failed", "cms-push-failed",
			logging.TenantID(tenantID), logging.ProjectID(projectID), logging.TargetLang(lang),
			logging.Provider(extension.Provider(conn.ExtID)))
		rowErr := userMessage(pushErr, "Sending the translations failed.")
		rest := ids[res.done:]
		if refused(pushErr) || rows[0].Attempts+1 >= maxDeliveryAttempts {
			err = s.q.FailCMSDeliveries(wctx, db.FailCMSDeliveriesParams{TenantID: tenantID, Ids: rest, Error: rowErr})
		} else {
			rowErr += " It is tried again later."
			err = s.q.RetryCMSDeliveries(wctx, db.RetryCMSDeliveriesParams{
				TenantID: tenantID, Ids: rest, Error: rowErr, DelaySeconds: nextTryDelay(pushErr, rows[0].Attempts),
			})
		}
		if err != nil {
			return fmt.Errorf("record failed delivery: %w", err)
		}
		msgs = append(msgs, rowErr)
	}
	if len(res.refused) > 0 {
		msgs = append(msgs, refusedMessage(res.refused))
	}
	if len(msgs) > 0 {
		finish.Status = RunFailed
		finish.Error = strings.Join(msgs, " ")
	}
	return s.q.FinishCMSRun(wctx, finish)
}

// pushResult is how far a push got.
type pushResult struct {
	// done is how many rows were handled, delivered or refused: a prefix of
	// the rows.
	done      int
	delivered int
	// link is the last link the content system gave.
	link string
	// refused are the rows the content system refused for good, as
	// "path: reason".
	refused []string
}

// maxReasonRunes bounds the content system's reason kept for a refused file.
const maxReasonRunes = 500

// maxRefusedListed is how many refused files the run's error names; each
// refused row keeps its own reason.
const maxRefusedListed = 5

// refusedMessage is the run's error for refused files.
func refusedMessage(refused []string) string {
	what := "1 file was"
	if len(refused) != 1 {
		what = fmt.Sprintf("%d files were", len(refused))
	}
	listed := refused
	if len(listed) > maxRefusedListed {
		listed = listed[:maxRefusedListed]
	}
	msg := fmt.Sprintf("%s refused by the content system: %s", what, strings.Join(listed, "; "))
	if n := len(refused) - len(listed); n > 0 {
		msg += fmt.Sprintf("; and %d more", n)
	}
	return msg
}

// push sends rows in chunks. Each chunk's files are marked delivered,
// except the ones the content system refused, which fail with its reason
// and are not tried again. It returns how far it got and the error that
// stopped it.
func (s *Service) push(ctx context.Context, c *extension.Connector, conn db.CmsConnection, proj db.Project, lang string, rows []db.ClaimPendingCMSDeliveriesRow) (pushResult, error) {
	meta := extsdk.PushMeta{ProjectID: strconv.FormatInt(proj.ID, 10), ProjectName: proj.Name, ConnectionName: conn.Name}
	if s.baseURL != "" {
		meta.ProjectURL = fmt.Sprintf("%s/projects/%d", strings.TrimRight(s.baseURL, "/"), proj.ID)
	}
	var res pushResult
	var files []extsdk.TargetFile
	size := 0
	flush := func() error {
		if len(files) == 0 {
			return nil
		}
		out, err := c.PushTranslations(ctx, lang, meta, files)
		if err != nil {
			return err
		}
		reasons := make(map[string]string, len(out.Refused))
		for _, r := range out.Refused {
			reasons[r.ItemID] = r.Reason
		}
		sent := make(map[string]bool, len(files))
		for _, f := range files {
			sent[f.ItemID] = true
		}
		for id := range reasons {
			if !sent[id] {
				// A connector fault: which file it meant is unknown, so none
				// of the call's files counts as delivered.
				return fmt.Errorf("the connector refused an item it was not sent: %q", id)
			}
		}
		var ids []int64
		refused := map[string][]int64{}
		var notes []string
		for i, file := range files {
			row := rows[res.done+i]
			reason, ok := reasons[file.ItemID]
			if !ok {
				ids = append(ids, row.ID)
				continue
			}
			reason = textutil.ClipRunes(strings.TrimSpace(reason), maxReasonRunes)
			if reason == "" {
				reason = "no reason given"
			}
			refused[reason] = append(refused[reason], row.ID)
			notes = append(notes, row.Path+": "+reason)
		}
		if u := httpsLink(out.URL); u != "" {
			res.link = u
		}
		// The files have landed: record it even when the task's context ran
		// out, trying a few times. When it cannot be recorded the rows stay
		// due and are pushed again, within the retry limit, so the run says so.
		if err := s.recordPushed(ctx, conn.TenantID, ids, res.link, refused); err != nil {
			logging.Error(ctx, err, "pushed files could not be marked delivered", "cms-mark-delivered-failed",
				logging.TenantID(conn.TenantID), logging.ProjectID(proj.ID), logging.TargetLang(lang), logging.Count(len(files)))
			return httputil.NewClientError("The files were sent, but this could not be recorded. They may be sent again.")
		}
		res.done += len(files)
		res.delivered += len(ids)
		res.refused = append(res.refused, notes...)
		files, size = nil, 0
		return nil
	}
	for _, r := range rows {
		content, _, err := s.export.ExportFile(ctx, conn.TenantID, r.FileID, lang)
		if err != nil {
			return res, fmt.Errorf("export %s: %w", r.Path, err)
		}
		if len(files) > 0 && size+len(content) > maxPushBytes {
			if err := flush(); err != nil {
				return res, err
			}
		}
		files = append(files, extsdk.TargetFile{ItemID: r.ExternalID, SourcePath: r.Path, TargetLang: lang, Content: content})
		size += len(content)
		if len(files) == maxPushFiles {
			if err := flush(); err != nil {
				return res, err
			}
		}
	}
	err := flush()
	return res, err
}

// recordPushed records a pushed chunk in one transaction, on a context that
// outlives the task, trying markAttempts times: the delivered rows, and the
// refused ones failed with their reasons (by reason).
func (s *Service) recordPushed(ctx context.Context, tenantID int64, delivered []int64, link string, refused map[string][]int64) error {
	wctx, cancel := closingContext(ctx)
	defer cancel()
	var err error
	for i := 0; i < markAttempts; i++ {
		if i > 0 {
			time.Sleep(time.Duration(i) * 200 * time.Millisecond)
		}
		err = database.InTx(wctx, s.pool, func(_ pgx.Tx, q db.Querier) error {
			if len(delivered) > 0 {
				if err := q.MarkCMSDeliveriesDelivered(wctx, db.MarkCMSDeliveriesDeliveredParams{
					TenantID: tenantID, Ids: delivered, ExternalUrl: link,
				}); err != nil {
					return err
				}
			}
			for reason, ids := range refused {
				if err := q.FailCMSDeliveries(wctx, db.FailCMSDeliveriesParams{TenantID: tenantID, Ids: ids, Error: reason}); err != nil {
					return err
				}
			}
			return nil
		})
		if err == nil {
			return nil
		}
	}
	return err
}

// lockProject takes the project's delivery lock on a connection of its own;
// locked is false when another delivery holds it. release frees it, and a
// connection whose unlock failed is closed, so the lock can never stay on a
// pooled connection.
func (s *Service) lockProject(ctx context.Context, projectID int64) (release func(), locked bool, err error) {
	c, err := s.pool.Acquire(ctx)
	if err != nil {
		return nil, false, fmt.Errorf("acquire connection: %w", err)
	}
	q := db.New(c)
	if locked, err = q.TryLockCMSProjectDelivery(ctx, projectID); err != nil || !locked {
		c.Release()
		return nil, false, err
	}
	return func() {
		wctx, cancel := closingContext(ctx)
		defer cancel()
		if ok, err := q.UnlockCMSProjectDelivery(wctx, projectID); err != nil || !ok {
			if cerr := c.Conn().Close(wctx); cerr != nil {
				logging.Error(ctx, errors.Join(err, cerr), "delivery lock connection could not be closed", "cms-unlock-failed",
					logging.ProjectID(projectID))
			}
		}
		c.Release()
	}, true, nil
}

// httpsLink keeps a link from the connector only when it is an https URL
// with a host; anything else is not shown to users.
func httpsLink(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return ""
	}
	return u.String()
}

// closingContext is ctx without its cancellation, for the writes that record
// how a task ended after its own deadline passed.
func closingContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), closingTimeout)
}

// refused is a failure that a retry cannot fix: the admin's to fix (the
// connector is gone, the token unreadable) or the content system said no
// (a 4xx other than 429). A refused access token is not one: the host
// dropped it, and the retry gets a new one. Nor is a limit the connector
// names (rate_limit, quota), whatever the status: some systems answer a
// used-up daily allowance with a 403.
func refused(err error) bool {
	var ie *InputError
	if errors.As(err, &ie) {
		return true
	}
	var ce *extension.CallError
	if errors.As(err, &ce) {
		if ce.TokenRefused || ce.Kind == extsdk.ErrorRateLimit || ce.Kind == extsdk.ErrorQuota {
			return false
		}
		return ce.VendorStatus >= 400 && ce.VendorStatus < 500 && ce.VendorStatus != 429
	}
	return false
}

// nextTryDelay is how long a failed push waits: the longest delay after a
// used-up quota, whose daily allowance takes up to a day to free up, so
// the tries last about two days; else retryDelay.
func nextTryDelay(err error, attempts int32) float64 {
	var ce *extension.CallError
	if errors.As(err, &ce) && ce.Kind == extsdk.ErrorQuota {
		return maxRetryDelaySecs
	}
	return retryDelay(attempts)
}

// retryDelay doubles from one minute, up to six hours.
func retryDelay(attempts int32) float64 {
	return math.Min(60*math.Pow(2, float64(attempts)), maxRetryDelaySecs)
}
