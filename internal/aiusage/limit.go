package aiusage

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/errtrack"
	"openloc/internal/logging"
)

// warnPercent is the share of a limit at which owners and admins are warned.
const warnPercent = 80

// limitCacheTTL is how long a key's month totals are reused before they are
// read again. Calls recorded in this process are added to the cached totals
// as they happen, so the TTL only bounds how late another server's calls
// count: within it, a key can run past its limit by those calls.
const limitCacheTTL = 5 * time.Second

// releaseTimeout bounds giving a warning's claim back, which runs also after
// the caller's context ended.
const releaseTimeout = 5 * time.Second

// LimitError is a call refused because its key reached its monthly limit, or
// the limit of the model it calls (Model set), or because the key has a list
// of the models it may call and Model is not on it (Off).
type LimitError struct {
	TokenID int64
	Model   string
	Limit   int64
	Off     bool
}

func (e *LimitError) Error() string {
	switch {
	case e.Off:
		return fmt.Sprintf("model %s is off for key %d", e.Model, e.TokenID)
	case e.Model != "":
		return fmt.Sprintf("monthly token limit of %d reached for model %s on key %d", e.Limit, e.Model, e.TokenID)
	default:
		return fmt.Sprintf("monthly token limit of %d reached for key %d", e.Limit, e.TokenID)
	}
}

// LimitQuerier is the part of db.Querier the limits read and write.
type LimitQuerier interface {
	GetAIKeyLimitState(ctx context.Context, arg db.GetAIKeyLimitStateParams) (db.GetAIKeyLimitStateRow, error)
	ListAIKeyModelLimitUsage(ctx context.Context, arg db.ListAIKeyModelLimitUsageParams) ([]db.ListAIKeyModelLimitUsageRow, error)
	ClaimAIKeyLimitNotice(ctx context.Context, arg db.ClaimAIKeyLimitNoticeParams) ([]int64, error)
	ReleaseAIKeyLimitNotice(ctx context.Context, arg db.ReleaseAIKeyLimitNoticeParams) error
}

// Warner tells an organization's owners and admins that a key reached a
// level of a limit: the key's one limit (model "") or one model's. An error
// means nobody was told: the warning is sent again on a later call.
type Warner interface {
	WarnKeyLimit(ctx context.Context, tenantID, tokenID int64, model string, level int, limit int64) error
}

// Limiter enforces each key's monthly token limits, on input and output
// tokens together: the key's one limit over every model, or its list of the
// models it may call, each with or without a limit. Check refuses a call that
// reached a limit or calls a model off the list, and warns once per key,
// model, month, level and limit, so a limit raised in the month warns again
// at its own levels. A month is a UTC calendar month.
type Limiter struct {
	q    LimitQuerier
	warn Warner
	now  func() time.Time

	mu    sync.Mutex
	state map[int64]*keyState
	// warned holds the warnings this process sent or found sent, so a key
	// past a level does not claim its warning again on every call.
	warned map[warnKey]bool
}

type keyState struct {
	tenantID int64
	month    time.Time
	readAt   time.Time
	limit    int64 // 0 = no limit
	tokens   int64 // input and output together
	// models is the list of the models the key may call; empty is every model.
	models map[string]*modelLimit
}

// modelLimit is one model's limit on a key (0 = none) and its tokens this month.
type modelLimit struct {
	limit  int64
	tokens int64
}

// checked is what Check compares for one call: the key's limit and tokens,
// and the called model's (modelLimit 0 when it has none). off is a model the
// key's list leaves out.
type checked struct {
	month                   time.Time
	limit, tokens           int64
	off                     bool
	modelLimit, modelTokens int64
}

type warnKey struct {
	tokenID int64
	model   string
	month   time.Time
	level   int
	limit   int64
}

// NewLimiter builds a Limiter; warn may be nil (no warnings).
func NewLimiter(q LimitQuerier, warn Warner) *Limiter {
	return &Limiter{q: q, warn: warn, now: time.Now, state: map[int64]*keyState{}, warned: map[warnKey]bool{}}
}

// SetWarner sets who hears the warnings, for wiring that builds the
// notifications after the limiter.
func (l *Limiter) SetWarner(w Warner) {
	l.mu.Lock()
	l.warn = w
	l.mu.Unlock()
}

// MonthStart is the first instant of t's UTC month.
func MonthStart(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
}

// Check returns a *LimitError when tokenID reached its limit this month, or
// the limit of model on it, or model is off the key's list of models, and nil
// otherwise or for a zero tokenID. A failed
// read lets the call through: the limit guards spend, and a database that
// cannot be read fails the work around the call anyway.
func (l *Limiter) Check(ctx context.Context, tenantID, tokenID int64, model string) error {
	if l == nil || tokenID == 0 || tenantID == 0 {
		return nil
	}
	st, err := l.read(ctx, tenantID, tokenID, model)
	if err != nil {
		// Limits are off while this fails: report it, so a person learns.
		logging.Error(ctx, err, "reading an AI key's token limit failed; the call goes ahead", "ai-key-limit-read-failed",
			logging.Debugf("token_id", tokenID))
		errtrack.Capture(ctx, err, errtrack.CaptureOptions{
			Class: errtrack.ClassDependencyDegraded, Message: "AI key token limit not read; the call went ahead",
			Subsystem: "aiusage", Event: "key-limit-read",
		})
		return nil
	}
	if st.off {
		return &LimitError{TokenID: tokenID, Model: model, Off: true}
	}
	if err := l.enforce(ctx, tenantID, tokenID, "", st.month, st.limit, st.tokens); err != nil {
		return err
	}
	return l.enforce(ctx, tenantID, tokenID, model, st.month, st.modelLimit, st.modelTokens)
}

// enforce compares one limit (model "" for the key's own) with its tokens:
// a *LimitError at the limit, a warning from warnPercent.
func (l *Limiter) enforce(ctx context.Context, tenantID, tokenID int64, model string, month time.Time, limit, tokens int64) error {
	switch {
	case limit <= 0:
		return nil
	case tokens >= limit:
		l.warnOnce(ctx, tenantID, tokenID, model, month, 100, limit)
		return &LimitError{TokenID: tokenID, Model: model, Limit: limit}
	case tokens*100 >= limit*warnPercent:
		l.warnOnce(ctx, tenantID, tokenID, model, month, warnPercent, limit)
	}
	return nil
}

// read returns what Check compares for model, from the key's cached state,
// reading that again when it is older than limitCacheTTL or from another
// month.
func (l *Limiter) read(ctx context.Context, tenantID, tokenID int64, model string) (checked, error) {
	now := l.now()
	month := MonthStart(now)
	l.mu.Lock()
	if st, ok := l.state[tokenID]; ok && st.tenantID == tenantID && st.month.Equal(month) && now.Sub(st.readAt) < limitCacheTTL {
		out := st.checked(model)
		l.mu.Unlock()
		return out, nil
	}
	l.mu.Unlock()

	from := pgtype.Timestamptz{Time: month, Valid: true}
	to := pgtype.Timestamptz{Time: month.AddDate(0, 1, 0), Valid: true}
	row, err := l.q.GetAIKeyLimitState(ctx, db.GetAIKeyLimitStateParams{TokenID: tokenID, TenantID: tenantID, FromAt: from, ToAt: to})
	st := &keyState{tenantID: tenantID, month: month, readAt: now, models: map[string]*modelLimit{}}
	switch {
	case errors.Is(err, pgx.ErrNoRows):
	case err != nil:
		return checked{}, err
	default:
		st.limit, st.tokens = deref(row.TokensLimit), row.Tokens
	}
	models, err := l.q.ListAIKeyModelLimitUsage(ctx, db.ListAIKeyModelLimitUsageParams{TokenID: &tokenID, TenantID: tenantID, FromAt: from, ToAt: to})
	if err != nil {
		return checked{}, err
	}
	for _, m := range models {
		st.models[m.Model] = &modelLimit{limit: deref(m.TokensLimit), tokens: m.Tokens}
	}
	l.mu.Lock()
	l.state[tokenID] = st
	out := st.checked(model)
	l.mu.Unlock()
	return out, nil
}

// checked is the state Check compares for model. The caller holds l.mu.
func (st *keyState) checked(model string) checked {
	out := checked{month: st.month, limit: st.limit, tokens: st.tokens}
	m, ok := st.models[model]
	switch {
	case ok:
		out.modelLimit, out.modelTokens = m.limit, m.tokens
	case len(st.models) > 0 && model != "":
		out.off = true
	}
	return out
}

// added counts a call recorded in this process into the key's cached totals.
func (l *Limiter) added(tokenID int64, model string, u Usage) {
	if l == nil || tokenID == 0 {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if st, ok := l.state[tokenID]; ok && st.month.Equal(MonthStart(l.now())) {
		st.tokens += u.InputTokens + u.OutputTokens
		if m, ok := st.models[model]; ok {
			m.tokens += u.InputTokens + u.OutputTokens
		}
	}
}

// Forget drops the key's cached state, so the next Check reads its new
// limits.
func (l *Limiter) Forget(tokenID int64) {
	if l == nil {
		return
	}
	l.mu.Lock()
	delete(l.state, tokenID)
	l.mu.Unlock()
}

// warnOnce sends the warning for one key, model ("" for the key's own
// limit), month, level and limit, unless it was sent already (by this process
// or another). A warning that could not be sent gives its claim back, so a
// later call sends it.
func (l *Limiter) warnOnce(ctx context.Context, tenantID, tokenID int64, model string, month time.Time, level int, limit int64) {
	l.mu.Lock()
	warn := l.warn
	l.mu.Unlock()
	if warn == nil {
		return
	}
	k := warnKey{tokenID: tokenID, model: model, month: month, level: level, limit: limit}
	l.mu.Lock()
	done := l.warned[k]
	l.warned[k] = true
	l.mu.Unlock()
	if done {
		return
	}
	notice := db.ClaimAIKeyLimitNoticeParams{
		TokenID: tokenID, Month: pgtype.Date{Time: month, Valid: true}, Model: model, Level: int16(level), LimitValue: limit,
	}
	claimed, err := l.q.ClaimAIKeyLimitNotice(ctx, notice)
	if err == nil && len(claimed) == 0 {
		return
	}
	if err == nil {
		if err = warn.WarnKeyLimit(ctx, tenantID, tokenID, model, level, limit); err != nil {
			rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), releaseTimeout)
			rerr := l.q.ReleaseAIKeyLimitNotice(rctx, db.ReleaseAIKeyLimitNoticeParams(notice))
			cancel()
			if rerr != nil {
				err = errors.Join(err, rerr)
			}
		}
	}
	if err == nil {
		return
	}
	l.mu.Lock()
	delete(l.warned, k)
	l.mu.Unlock()
	logging.Error(ctx, err, "an AI key token limit warning was not sent; a later call tries again", "ai-key-limit-warn-failed",
		logging.Debugf("token_id", tokenID))
	errtrack.Capture(ctx, err, errtrack.CaptureOptions{
		Class: errtrack.ClassStateWriteFailed, Message: "AI key token limit warning not sent",
		Subsystem: "aiusage", Event: "key-limit-warn",
	})
}

func deref(p *int64) int64 {
	if p == nil {
		return 0
	}
	return *p
}
