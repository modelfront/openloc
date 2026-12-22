package featureuse

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/jackc/pgx/v5/pgtype"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/errtrack"
	"openloc/internal/logging"
)

// FlushEvery is how often the counts in memory go to the database. A pod
// that dies without its graceful shutdown loses at most this much.
const FlushEvery = time.Minute

// flushTimeout bounds one flush.
const flushTimeout = 10 * time.Second

// Writer is what a flush writes with; db.Queries is one.
type Writer interface {
	AddFeatureUses(ctx context.Context, arg db.AddFeatureUsesParams) error
	AddFeatureActiveUsers(ctx context.Context, arg db.AddFeatureActiveUsersParams) error
}

// TenantCheck reports whether the server counts an organization's feature
// use now. It runs on every authenticated request, so it must read cached
// state.
type TenantCheck func(ctx context.Context, tenantID int64) (bool, error)

// Check reports from cached state whether the Store shares this server.
type Check func(ctx context.Context) (bool, error)

type useKey struct {
	tenantID int64
	day      time.Time
	feature  string
}

type userKey struct {
	tenantID int64
	day      time.Time
	userID   int64
}

// Counter keeps the counts of the calls since the last flush.
type Counter struct {
	w      Writer
	counts TenantCheck
	// shared tells the flush's writes that the organizations' settings do
	// not apply.
	shared Check
	now    func() time.Time

	mu    sync.Mutex
	uses  map[useKey]int64
	users map[userKey]struct{}
	// failures is the number of flushes in a row that failed.
	failures int

	started, stopped sync.Once
	running          chan struct{}
	stop, done       chan struct{}
}

// New returns a Counter that writes with w and counts an organization only
// while counts says so; shared says whether the Store shares the server.
// Start begins its flushes.
func New(w Writer, counts TenantCheck, shared Check) *Counter {
	return &Counter{
		w: w, counts: counts, shared: shared, now: time.Now,
		uses: map[useKey]int64{}, users: map[userKey]struct{}{},
		running: make(chan struct{}), stop: make(chan struct{}), done: make(chan struct{}),
	}
}

// PartHeader, set to PartContinued, marks a call as a later part of one
// action the web app sends in several calls (a bulk action on a long
// selection): it makes the person active and is no use, and a run it does
// counts nothing (AddRun), so the action counts once, with its first part.
const (
	PartHeader    = "X-Feature-Use"
	PartContinued = "continued"
)

// mark is what a handler says about its own call (NoUse, CountAs), which the
// route alone cannot tell.
type mark struct {
	noUse bool
	as    string
	// continued: the call is a later part of one action (PartHeader).
	continued bool
}

type markKey struct{}

// NoUse makes the call no use of the web app's feature, though its route is
// one: the person is still active. The same handler behind /api/v1 still
// counts as the API, where every write is a use. A call the Middleware does
// not count ignores it.
func NoUse(ctx context.Context) {
	if m, ok := ctx.Value(markKey{}).(*mark); ok {
		m.noUse = true
	}
}

// CountAs counts the call as one use of feature, in place of what its route
// counts. A call the Middleware does not count ignores it.
func CountAs(ctx context.Context, feature string) {
	if m, ok := ctx.Value(markKey{}).(*mark); ok {
		m.as = feature
	}
}

// Middleware makes a signed-in person active in their organization with each
// successful (2xx) call to a route that maps to a feature or manages the
// organization, and counts the call as a use when it is an action (count),
// while the server counts feature use (counts). The handler may change that
// for its own call (NoUse, CountAs), and a later part of one action is no
// use (PartHeader). The calls the web app makes on its own do neither. It
// sits after the middleware that sets the claims; an impersonated session
// counts nothing. A nil Counter counts nothing, and a count never changes or
// fails the request.
func (c *Counter) Middleware(next http.Handler) http.Handler {
	if c == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		claims, ok := auth.ClaimsFromContext(r.Context())
		if !ok || claims == nil || claims.TenantID == 0 || claims.UserID == 0 || claims.Impersonated {
			next.ServeHTTP(w, r)
			return
		}
		counts, err := c.counts(r.Context(), claims.TenantID)
		if err != nil {
			logging.Warn(r.Context(), err, "feature use: count check failed, call not counted", "feature-use-check-failed")
		}
		if !counts {
			next.ServeHTTP(w, r)
			return
		}
		m := &mark{continued: r.Header.Get(PartHeader) == PartContinued}
		r = r.WithContext(context.WithValue(r.Context(), markKey{}, m))
		ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		next.ServeHTTP(ww, r)
		// net/http answers 200 to a handler that writes nothing.
		status := ww.Status()
		if status != 0 && (status < 200 || status > 299) {
			return
		}
		// chi fills the pattern while it routes, so it is read after the
		// handler ran.
		rc := chi.RouteContext(r.Context())
		if rc == nil {
			return
		}
		use, active := count(r.Method, rc.RoutePattern())
		if m.as != "" {
			use, active = m.as, true
		}
		if (m.noUse && use != API) || m.continued {
			use = ""
		}
		switch {
		case use != "":
			c.Add(claims.TenantID, claims.UserID, use)
		case active:
			c.addActive(claims.TenantID, claims.UserID)
		}
	})
}

// Add counts one use of feature by userID in tenantID, on today's UTC day.
func (c *Counter) Add(tenantID, userID int64, feature string) {
	day := utcDay(c.now())
	c.mu.Lock()
	defer c.mu.Unlock()
	c.uses[useKey{tenantID, day, feature}]++
	c.users[userKey{tenantID, day, userID}] = struct{}{}
}

// addActive makes userID active in tenantID on today's UTC day, with no use.
func (c *Counter) addActive(tenantID, userID int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.users[userKey{tenantID, utcDay(c.now()), userID}] = struct{}{}
}

// AddRun counts one use of feature by a run that did its work in tenantID:
// the TM or MT phase or the AI step of one job, or a text translated, whoever
// or whatever started it. It makes nobody active. A run inside a call that is
// a later part of one action (PartHeader) counts nothing: the first part
// counted it. A nil Counter counts nothing, and a count never fails the run.
func (c *Counter) AddRun(ctx context.Context, tenantID int64, feature string) {
	if c == nil {
		return
	}
	if m, ok := ctx.Value(markKey{}).(*mark); ok && m.continued {
		return
	}
	counts, err := c.counts(ctx, tenantID)
	if err != nil {
		logging.Warn(ctx, err, "feature use: count check failed, run not counted", "feature-use-check-failed")
	}
	if !counts {
		return
	}
	day := utcDay(c.now())
	c.mu.Lock()
	defer c.mu.Unlock()
	c.uses[useKey{tenantID, day, feature}]++
}

// Start flushes every FlushEvery until Close.
func (c *Counter) Start() {
	c.started.Do(func() {
		close(c.running)
		go c.run()
	})
}

func (c *Counter) run() {
	defer close(c.done)
	tick := time.NewTicker(FlushEvery)
	defer tick.Stop()
	for {
		select {
		case <-tick.C:
			c.flushLogged(context.Background())
		case <-c.stop:
			return
		}
	}
}

// Close stops the flushes and writes what is left, within ctx. Call it once
// the HTTP server has drained, so the last calls are in.
func (c *Counter) Close(ctx context.Context) {
	if c == nil {
		return
	}
	c.stopped.Do(func() { close(c.stop) })
	select {
	case <-c.running:
		select {
		case <-c.done:
		case <-ctx.Done():
		}
	default:
	}
	c.flushLogged(ctx)
}

// failuresBeforeNotice is how many flushes in a row may fail before one
// notice goes to errtrack: a database blip is only logged.
const failuresBeforeNotice = 3

// flushLogged is Flush for the timer and Close: a failure is logged, and
// the failuresBeforeNotice-th in a row also goes to errtrack, once per run
// of failures.
func (c *Counter) flushLogged(ctx context.Context) {
	err := c.Flush(ctx)
	c.mu.Lock()
	if err == nil {
		c.failures = 0
	} else {
		c.failures++
	}
	failures := c.failures
	c.mu.Unlock()
	if err == nil {
		return
	}
	const message, event = "feature use counts not written, kept for the next flush", "feature-use-flush-failed"
	logging.Error(ctx, err, message, event, logging.Label("failures_in_a_row", strconv.Itoa(failures)))
	if failures == failuresBeforeNotice {
		errtrack.Capture(ctx, err, errtrack.CaptureOptions{
			Class: errtrack.ClassStateWriteFailed, Message: message, Subsystem: "featureuse", Event: event,
		})
	}
}

// Flush writes the counts in memory and clears them. Counts it could not
// write go back into memory for the next flush. The writes skip an
// organization whose stored setting is off on a server the Store does not
// share, so counts kept from before the switch went off are never written.
func (c *Counter) Flush(ctx context.Context) error {
	c.mu.Lock()
	uses, users := c.uses, c.users
	c.uses, c.users = map[useKey]int64{}, map[userKey]struct{}{}
	c.mu.Unlock()
	if len(uses) == 0 && len(users) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, flushTimeout)
	defer cancel()
	shared, err := c.shared(ctx)
	if err != nil {
		c.putBack(uses, users)
		return fmt.Errorf("shared check: %w", err)
	}
	if err := c.writeUses(ctx, uses, shared); err != nil {
		c.putBack(uses, users)
		return err
	}
	if err := c.writeUsers(ctx, users, shared); err != nil {
		c.putBack(nil, users)
		return err
	}
	return nil
}

func (c *Counter) writeUses(ctx context.Context, uses map[useKey]int64, shared bool) error {
	if len(uses) == 0 {
		return nil
	}
	p := db.AddFeatureUsesParams{Shared: shared}
	for k, n := range uses {
		p.TenantIds = append(p.TenantIds, k.tenantID)
		p.Days = append(p.Days, pgtype.Date{Time: k.day, Valid: true})
		p.Features = append(p.Features, k.feature)
		p.Uses = append(p.Uses, n)
	}
	if err := c.w.AddFeatureUses(ctx, p); err != nil {
		return fmt.Errorf("add feature uses: %w", err)
	}
	return nil
}

func (c *Counter) writeUsers(ctx context.Context, users map[userKey]struct{}, shared bool) error {
	if len(users) == 0 {
		return nil
	}
	p := db.AddFeatureActiveUsersParams{Shared: shared}
	for k := range users {
		p.TenantIds = append(p.TenantIds, k.tenantID)
		p.Days = append(p.Days, pgtype.Date{Time: k.day, Valid: true})
		p.UserIds = append(p.UserIds, k.userID)
	}
	if err := c.w.AddFeatureActiveUsers(ctx, p); err != nil {
		return fmt.Errorf("add feature active users: %w", err)
	}
	return nil
}

// putBack merges counts a flush could not write into those counted since.
func (c *Counter) putBack(uses map[useKey]int64, users map[userKey]struct{}) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for k, n := range uses {
		c.uses[k] += n
	}
	for k := range users {
		c.users[k] = struct{}{}
	}
}

// utcDay is the start of t's UTC day.
func utcDay(t time.Time) time.Time {
	y, m, d := t.UTC().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}
