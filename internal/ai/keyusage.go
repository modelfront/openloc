package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"openloc/internal/aiusage"
	"openloc/internal/auth"
	"openloc/internal/database"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/extension"
	"openloc/internal/httputil"
	"openloc/internal/logging"
	"openloc/pkg/extsdk"
)

// The token use and monthly limits of the language model keys (an LLM
// provider's, or an organization's own ai_engine integration's). Owner and
// admin only, wired in api.go. A month is a UTC calendar month.

// maxTokenLimit bounds a limit to a number every client can hold exactly
// (below 2^53).
const maxTokenLimit = 1_000_000_000_000_000

// usageMonths is how many months back the usage can be read, this one
// included.
const usageMonths = 12

// WithKeyLimits forgets a key's cached limit state when its limits change.
// Returns h.
func (h *Handler) WithKeyLimits(l *aiusage.Limiter) *Handler {
	h.limits = l
	return h
}

// Bounds on one save: a provider lists far fewer models than 200, and no
// model id comes near 200 characters.
const (
	maxModelLimits = 200
	maxModelName   = 200
)

// keyUsage is one key's tokens this month against its limits, each on the
// input and output tokens together: its one limit over every model (nil is
// none), or the list of the models it may call, each with or without a limit.
// A key has one kind or the other.
type keyUsage struct {
	TokenID      int64        `json:"token_id"`
	InputTokens  int64        `json:"input_tokens"`
	OutputTokens int64        `json:"output_tokens"`
	TokensLimit  *int64       `json:"tokens_limit"`
	ModelLimits  []modelLimit `json:"model_limits"`
}

// modelLimit is a model a key may call, with its limit (nil is none) and its
// tokens in the month.
type modelLimit struct {
	Model       string `json:"model"`
	TokensLimit *int64 `json:"tokens_limit"`
	Tokens      int64  `json:"tokens"`
}

// modelUsage is one model's tokens in a month, for one purpose ("mt",
// "qe_ape", "assistant").
type modelUsage struct {
	Model        string `json:"model"`
	Purpose      string `json:"purpose"`
	InputTokens  int64  `json:"input_tokens"`
	OutputTokens int64  `json:"output_tokens"`
	Calls        int64  `json:"calls"`
}

type keyMonthUsage struct {
	keyUsage
	// Month is "YYYY-MM".
	Month  string       `json:"month"`
	Models []modelUsage `json:"models"`
}

// keyLimitInput is the body of a limit change: exactly one of tokens_limit
// (the key's one limit; null clears it) or model_limits (the models the key
// may call, each with a limit or null for none; any other model is refused;
// empty clears the list). Saving one kind clears the other. A body with neither
// is refused, so a client that sends other fields never clears a limit by
// accident.
type keyLimitInput struct {
	TokensLimit requiredLimit      `json:"tokens_limit"`
	ModelLimits *[]modelLimitInput `json:"model_limits"`
}

type modelLimitInput struct {
	Model       string `json:"model"`
	TokensLimit *int64 `json:"tokens_limit"`
}

// requiredLimit tells a missing tokens_limit from an explicit null.
type requiredLimit struct {
	Set   bool
	Value *int64
}

// UnmarshalJSON runs only when the field is in the body, null included.
func (l *requiredLimit) UnmarshalJSON(b []byte) error {
	l.Set = true
	return json.Unmarshal(b, &l.Value)
}

// HandleListKeyUsage is GET /api/ai/vendors/key-usage: every language model
// key of the organization with its tokens this month and its limits.
func (h *Handler) HandleListKeyUsage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	tenantID := auth.TenantIDFromContext(ctx)
	from, to := monthRange(aiusage.MonthStart(time.Now()))
	rows, err := h.queries.ListAIKeyUsage(ctx, db.ListAIKeyUsageParams{TenantID: tenantID, FromAt: from, ToAt: to})
	if err != nil {
		logging.Error(ctx, err, "listing AI key usage failed", "ai-key-usage-list-failed")
		httputil.ServerError(w, "list", "key usage")
		return
	}
	modelRows, err := h.queries.ListAIKeyModelLimitUsage(ctx, db.ListAIKeyModelLimitUsageParams{TenantID: tenantID, FromAt: from, ToAt: to})
	if err != nil {
		logging.Error(ctx, err, "listing AI key model limits failed", "ai-key-usage-list-failed")
		httputil.ServerError(w, "list", "key usage")
		return
	}
	byKey := map[int64][]modelLimit{}
	for _, m := range modelRows {
		byKey[m.TokenID] = append(byKey[m.TokenID], modelLimit{Model: m.Model, TokensLimit: m.TokensLimit, Tokens: m.Tokens})
	}
	llm := map[string]bool{}
	out := make([]keyUsage, 0, len(rows))
	for _, row := range rows {
		ok, seen := llm[row.Provider]
		if !seen {
			ok = h.isLanguageModel(ctx, tenantID, row.Provider)
			llm[row.Provider] = ok
		}
		if !ok {
			continue
		}
		out = append(out, keyUsage{
			TokenID: row.TokenID, InputTokens: row.InputTokens, OutputTokens: row.OutputTokens, TokensLimit: row.TokensLimit,
			ModelLimits: nonNil(byKey[row.TokenID]),
		})
	}
	httputil.Data(w, out)
}

// HandleGetKeyUsage is GET /api/ai/vendors/{provider}/tokens/{tokenID}/usage
// ?month=YYYY-MM: one key's tokens per model in a month (default this one),
// within the last usageMonths, and its limit.
func (h *Handler) HandleGetKeyUsage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	tenantID := auth.TenantIDFromContext(ctx)
	tok, ok := h.languageModelKey(w, r)
	if !ok {
		return
	}
	month, err := parseUsageMonth(r.URL.Query().Get("month"), time.Now())
	if err != nil {
		httputil.BadRequest(w, err.Error())
		return
	}
	from, to := monthRange(month)
	models, err := h.queries.ListAIKeyUsageByModel(ctx, db.ListAIKeyUsageByModelParams{TokenID: tok.ID, TenantID: tenantID, FromAt: from, ToAt: to})
	if err != nil {
		logging.Error(ctx, err, "reading AI key usage failed", "ai-key-usage-read-failed", logging.Debugf("token_id", tok.ID))
		httputil.ServerError(w, "load", "key usage")
		return
	}
	limit, err := h.queries.GetAIKeyLimit(ctx, db.GetAIKeyLimitParams{TokenID: tok.ID, TenantID: tenantID})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		logging.Error(ctx, err, "reading an AI key's limit failed", "ai-key-usage-read-failed", logging.Debugf("token_id", tok.ID))
		httputil.ServerError(w, "load", "key limit")
		return
	}
	modelRows, err := h.queries.ListAIKeyModelLimitUsage(ctx, db.ListAIKeyModelLimitUsageParams{TokenID: &tok.ID, TenantID: tenantID, FromAt: from, ToAt: to})
	if err != nil {
		logging.Error(ctx, err, "reading an AI key's model limits failed", "ai-key-usage-read-failed", logging.Debugf("token_id", tok.ID))
		httputil.ServerError(w, "load", "key limit")
		return
	}
	limits := make([]modelLimit, 0, len(modelRows))
	for _, m := range modelRows {
		limits = append(limits, modelLimit{Model: m.Model, TokensLimit: m.TokensLimit, Tokens: m.Tokens})
	}
	out := keyMonthUsage{
		keyUsage: keyUsage{TokenID: tok.ID, TokensLimit: limit, ModelLimits: limits},
		Month:    month.Format("2006-01"),
		Models:   make([]modelUsage, 0, len(models)),
	}
	for _, m := range models {
		out.InputTokens += m.InputTokens
		out.OutputTokens += m.OutputTokens
		out.Models = append(out.Models, modelUsage{Model: m.Model, Purpose: m.Purpose, InputTokens: m.InputTokens, OutputTokens: m.OutputTokens, Calls: m.Calls})
	}
	httputil.Data(w, out)
}

// HandlePutKeyLimit is PUT /api/ai/vendors/{provider}/tokens/{tokenID}/limit:
// sets the key's monthly limits on input and output tokens together, either
// its one limit or a limit per model (see keyLimitInput). It takes effect at
// once, in the month under way.
func (h *Handler) HandlePutKeyLimit(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	tenantID := auth.TenantIDFromContext(ctx)
	tok, ok := h.languageModelKey(w, r)
	if !ok {
		return
	}
	var in keyLimitInput
	if err := httputil.Decode(r, &in); err != nil {
		httputil.BadRequest(w, "invalid request body")
		return
	}
	if in.TokensLimit.Set == (in.ModelLimits != nil) {
		httputil.FieldError(w, http.StatusBadRequest, "tokens_limit", "Send either tokens_limit (a whole number above 0, or null for no limit) or model_limits.")
		return
	}
	if v := in.TokensLimit.Value; v != nil && !validTokenLimit(*v) {
		httputil.FieldError(w, http.StatusBadRequest, "tokens_limit", "Enter a whole number of tokens above 0, or leave it empty for no limit.")
		return
	}
	var models []string
	var limits []int64
	if in.ModelLimits != nil {
		var msg string
		models, limits, msg = parseModelLimits(*in.ModelLimits)
		if msg != "" {
			httputil.FieldError(w, http.StatusBadRequest, "model_limits", msg)
			return
		}
	}
	var by *int64
	if claims, ok := auth.ClaimsFromContext(ctx); ok && claims.UserID != 0 {
		by = &claims.UserID
	}
	err := database.InTx(ctx, h.pool, func(_ pgx.Tx, q db.Querier) error {
		// The one limit is NULL while the key has limits per model.
		if err := q.UpsertAIKeyLimit(ctx, db.UpsertAIKeyLimitParams{
			TokenID: tok.ID, TenantID: tenantID, TokensLimit: in.TokensLimit.Value, UpdatedBy: by,
		}); err != nil {
			return err
		}
		if err := q.DeleteAIKeyModelLimits(ctx, db.DeleteAIKeyModelLimitsParams{TokenID: tok.ID, TenantID: tenantID}); err != nil {
			return err
		}
		if len(models) == 0 {
			return nil
		}
		return q.InsertAIKeyModelLimits(ctx, db.InsertAIKeyModelLimitsParams{
			TokenID: tok.ID, TenantID: tenantID, UpdatedBy: by, Models: models, TokensLimits: limits,
		})
	})
	if err != nil {
		logging.Error(ctx, err, "saving an AI key's limit failed", "ai-key-limit-save-failed", logging.Debugf("token_id", tok.ID))
		httputil.ServerError(w, "save", "key limit")
		return
	}
	h.limits.Forget(tok.ID)
	httputil.NoContent(w)
}

func validTokenLimit(v int64) bool { return v > 0 && v <= maxTokenLimit }

// parseModelLimits checks a per-model limit list and returns it as the two
// columns the insert takes, or the message for the client.
func parseModelLimits(in []modelLimitInput) (models []string, limits []int64, msg string) {
	if len(in) > maxModelLimits {
		return nil, nil, fmt.Sprintf("Set at most %d model limits on one key.", maxModelLimits)
	}
	seen := map[string]bool{}
	for _, m := range in {
		name := strings.TrimSpace(m.Model)
		switch {
		case name == "" || len(name) > maxModelName:
			return nil, nil, "Each model limit needs a model name."
		case seen[name]:
			return nil, nil, fmt.Sprintf("The model %s has more than one limit.", name)
		case m.TokensLimit != nil && !validTokenLimit(*m.TokensLimit):
			return nil, nil, fmt.Sprintf("Enter a whole number of tokens above 0 for %s, or leave it empty for no limit.", name)
		}
		seen[name] = true
		models = append(models, name)
		var limit int64 // 0 is no limit
		if m.TokensLimit != nil {
			limit = *m.TokensLimit
		}
		limits = append(limits, limit)
	}
	return models, limits, ""
}

func nonNil(ms []modelLimit) []modelLimit {
	if ms == nil {
		return []modelLimit{}
	}
	return ms
}

// languageModelKey loads the {tokenID} key of the organization under the
// {provider} of the path, and answers 404 unless both match and the provider
// is a language model.
func (h *Handler) languageModelKey(w http.ResponseWriter, r *http.Request) (db.GetVendorTokenRow, bool) {
	tokenID, err := httputil.ParseID(r, "tokenID")
	if err != nil {
		httputil.BadRequest(w, "invalid token ID")
		return db.GetVendorTokenRow{}, false
	}
	tenantID := auth.TenantIDFromContext(r.Context())
	tok, err := h.queries.GetVendorToken(r.Context(), db.GetVendorTokenParams{ID: tokenID, TenantID: tenantID})
	if err != nil {
		httputil.DBError(w, err, "token")
		return db.GetVendorTokenRow{}, false
	}
	if tok.Provider != chi.URLParam(r, "provider") || !h.isLanguageModel(r.Context(), tenantID, tok.Provider) {
		httputil.NotFound(w, "token")
		return db.GetVendorTokenRow{}, false
	}
	return tok, true
}

// isLanguageModel reports whether provider's keys pay for model tokens: an
// LLM provider, or the organization's own ai_engine integration.
func (h *Handler) isLanguageModel(ctx context.Context, tenantID int64, provider string) bool {
	if IsLLMProvider(provider) {
		return true
	}
	if _, own := extension.IDFromProvider(provider); !own || h.ext == nil {
		return false
	}
	inst, err := h.ext.GetByProvider(ctx, tenantID, provider)
	if err != nil {
		return false
	}
	return extension.HasCapability(inst.Manifest, extsdk.CapabilityAI)
}

// parseUsageMonth reads "YYYY-MM" ("" is this month) as its first instant in
// UTC, refusing a month after now's or more than usageMonths back.
func parseUsageMonth(s string, now time.Time) (time.Time, error) {
	cur := aiusage.MonthStart(now)
	if s == "" {
		return cur, nil
	}
	t, err := time.Parse("2006-01", s)
	if err != nil {
		return time.Time{}, errors.New("month must be YYYY-MM")
	}
	if t.After(cur) || t.Before(cur.AddDate(0, -(usageMonths-1), 0)) {
		return time.Time{}, errors.New("month must be one of the last 12 months")
	}
	return t, nil
}

func monthRange(month time.Time) (from, to pgtype.Timestamptz) {
	return pgtype.Timestamptz{Time: month, Valid: true}, pgtype.Timestamptz{Time: month.AddDate(0, 1, 0), Valid: true}
}
