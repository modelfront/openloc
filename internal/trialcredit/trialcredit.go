// Package trialcredit is the trial AI credit: on a server we host and share,
// an organization in its trial may turn on a credit for the built-in
// Assistant and one for AI translation and review, each a budget of its own,
// so it needs no AI key of its own. The model runs at Amazon
// Bedrock with the server's own AWS credentials; the Store gives each
// organization its limit, and the server counts what it spends.
package trialcredit

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go/option"
	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/jackc/pgx/v5"

	"openloc/internal/config"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/errtrack"
	"openloc/internal/logging"
)

// Settings is the credit's model: a Bedrock model id and region, and its
// price in US dollars per million tokens, which is millionths of a dollar
// per token.
type Settings struct {
	Model       string
	Region      string
	InputPrice  float64
	OutputPrice float64
}

// Parse reads the server's settings. ok is false when the server offers no
// credit: none set, or a group that is half set, has a price that is not a
// number above 0, or a model id starting with "global." (it may run outside
// the server's geography); those are logged, and the server runs without it.
func Parse(ctx context.Context, c config.TrialAICredit) (Settings, bool) {
	vals := []string{c.Model, c.Region, c.InputPrice, c.OutputPrice}
	set := 0
	for i, v := range vals {
		vals[i] = strings.TrimSpace(v)
		if vals[i] != "" {
			set++
		}
	}
	if set == 0 {
		return Settings{}, false
	}
	off := func(why string) (Settings, bool) {
		reportOff(ctx, nil, why)
		return Settings{}, false
	}
	if set < len(vals) {
		return off("set all four TRIAL_AI_CREDIT_ settings, or none")
	}
	if strings.HasPrefix(vals[0], "global.") {
		return off("a global. model id may run outside the server's geography")
	}
	in, inErr := strconv.ParseFloat(vals[2], 64)
	out, outErr := strconv.ParseFloat(vals[3], 64)
	if inErr != nil || outErr != nil || !(in > 0) || !(out > 0) || math.IsInf(in, 0) || math.IsInf(out, 0) {
		return off("its prices must be numbers above 0")
	}
	return Settings{Model: vals[0], Region: vals[1], InputPrice: in, OutputPrice: out}, true
}

// Area is where the credit's model runs, as the Start page names it: "eu"
// or "us" by the Bedrock region, empty for any other region.
func (s Settings) Area() string {
	for _, a := range []string{"eu", "us"} {
		if strings.HasPrefix(s.Region, a+"-") {
			return a
		}
	}
	return ""
}

// reportOff tells the team that settings meant to turn the credit on left
// it off: every trial on the server is then without it.
func reportOff(ctx context.Context, err error, why string) {
	logging.Warn(ctx, err, "trial AI credit off: "+why, "trial-ai-credit-settings-invalid")
	errtrack.Capture(ctx, err, errtrack.CaptureOptions{Class: errtrack.ClassDependencyDegraded,
		Message: "trial AI credit off: " + why, Subsystem: "trialcredit", Event: "settings"})
}

// Service answers an organization's credit and counts what it spends. A nil
// Service is a server without the credit: nothing is offered.
type Service struct {
	q        db.Querier
	settings Settings
	aws      aws.Config
	// shared reports whether the Store shares this server.
	shared func(ctx context.Context) (bool, error)
	// clientOptions are added to each engine call's client; empty outside
	// tests.
	clientOptions []option.RequestOption
}

// New returns the credit, or nil when the settings turn it off or the AWS
// configuration does not load.
func New(ctx context.Context, q db.Querier, c config.TrialAICredit, shared func(ctx context.Context) (bool, error)) *Service {
	s, ok := Parse(ctx, c)
	if !ok {
		return nil
	}
	awsCfg, err := awsconfig.LoadDefaultConfig(ctx, awsconfig.WithRegion(s.Region))
	if err != nil {
		reportOff(ctx, err, "the AWS configuration did not load")
		return nil
	}
	return &Service{q: q, settings: s, aws: awsCfg, shared: shared}
}

// Model is the credit's Bedrock model id.
func (s *Service) Model() string { return s.settings.Model }

// AWS is the configuration the credit's model calls are signed with.
func (s *Service) AWS() aws.Config { return s.aws }

// microsPerCent: the spent amount is kept in millionths of a dollar.
const microsPerCent = 10_000

// Use is what one of the credit's two budgets pays for.
type Use string

const (
	// Assistant: the built-in chat.
	Assistant Use = "assistant"
	// Translation: AI engines that translate and review in projects.
	Translation Use = "translation"
)

// ErrUnknownUse refuses a use that is neither Assistant nor Translation.
var ErrUnknownUse = errors.New("unknown trial AI credit use")

// Budget is one use's part of the credit: its own limit from the Store, its
// own switch and what it spent.
type Budget struct {
	// Offered: a shared server, the organization's own trial that has not
	// ended, and a limit above 0.
	Offered    bool  `json:"offered"`
	LimitCents int64 `json:"limit_cents"`
	On         bool  `json:"on"`
	// SpentCents is rounded up, so any use shows.
	SpentCents  int64 `json:"spent_cents"`
	spentMicros int64
}

// Active: this use may run on the credit.
func (b Budget) Active() bool {
	return b.Offered && b.On && b.spentMicros < b.LimitCents*microsPerCent
}

// UsedUp: on and offered, and this budget's limit is spent.
func (b Budget) UsedUp() bool { return b.Offered && b.On && !b.Active() }

// Ended: on, and no longer offered, as when the trial ended.
func (b Budget) Ended() bool { return b.On && !b.Offered }

// Status is one organization's credit: two budgets, one for the assistant
// and one for AI translation, each with its own limit, turned on and used up
// on its own.
type Status struct {
	// Offered: at least one budget is offered.
	Offered     bool   `json:"offered"`
	Assistant   Budget `json:"assistant"`
	Translation Budget `json:"translation"`
	// Area is where its model runs: Settings.Area.
	Area string `json:"area,omitempty"`
}

// Budget is the budget of a use.
func (st Status) Budget(u Use) Budget {
	if u == Translation {
		return st.Translation
	}
	return st.Assistant
}

// Status reads the organization's credit.
func (s *Service) Status(ctx context.Context, tenantID int64) (Status, error) {
	if s == nil {
		return Status{}, nil
	}
	row, err := s.q.GetTrialAICredit(ctx, tenantID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Status{}, nil
	}
	if err != nil {
		return Status{}, fmt.Errorf("read trial AI credit: %w", err)
	}
	shared, err := s.shared(ctx)
	if err != nil {
		return Status{}, err
	}
	budget := func(limitCents int64, on bool, micros int64) Budget {
		return Budget{Offered: shared && row.InTrial && limitCents > 0, LimitCents: limitCents,
			On: on, SpentCents: SpentCents(micros), spentMicros: micros}
	}
	st := Status{
		Assistant:   budget(row.AiCreditCents, row.AiCreditOn, row.AiCreditSpentMicros),
		Translation: budget(row.AiCreditTranslationCents, row.AiCreditTranslationOn, row.AiCreditTranslationSpentMicros),
		Area:        s.settings.Area(),
	}
	st.Offered = st.Assistant.Offered || st.Translation.Offered
	return st, nil
}

// SpentCents is an amount in millionths of a dollar as US cents, rounded up.
func SpentCents(micros int64) int64 { return (micros + microsPerCent - 1) / microsPerCent }

// ErrNotOffered refuses to turn on a budget the organization is not offered.
var ErrNotOffered = errors.New("trial AI credit not offered")

// SetOn turns one use's budget on or off; userID turned it on. The other
// budget stays as it is.
func (s *Service) SetOn(ctx context.Context, tenantID, userID int64, u Use, on bool) (Status, error) {
	if u != Assistant && u != Translation {
		return Status{}, ErrUnknownUse
	}
	st, err := s.Status(ctx, tenantID)
	if err != nil {
		return Status{}, err
	}
	if on && !st.Budget(u).Offered {
		return Status{}, ErrNotOffered
	}
	if s == nil || st.Budget(u).On == on {
		return st, nil
	}
	set := s.q.SetTrialAICreditAssistantOn
	if u == Translation {
		set = func(ctx context.Context, p db.SetTrialAICreditAssistantOnParams) error {
			return s.q.SetTrialAICreditTranslationOn(ctx, db.SetTrialAICreditTranslationOnParams(p))
		}
	}
	if err := set(ctx, db.SetTrialAICreditAssistantOnParams{TenantID: tenantID, UserID: userID, CreditOn: on}); err != nil {
		return Status{}, fmt.Errorf("set trial AI credit: %w", err)
	}
	return s.Status(ctx, tenantID)
}

// countTimeout bounds the write of one call's cost, which outlives the
// request.
const countTimeout = 5 * time.Second

// Count adds one model call's cost, its tokens times the price, to the
// budget of its use. It runs on a context that outlives ctx, so a cut call is
// counted too.
func (s *Service) Count(ctx context.Context, tenantID int64, u Use, inputTokens, outputTokens int64) {
	micros := int64(math.Ceil(float64(inputTokens)*s.settings.InputPrice + float64(outputTokens)*s.settings.OutputPrice))
	if micros <= 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), countTimeout)
	defer cancel()
	add := s.q.AddTrialAICreditAssistantSpent
	if u == Translation {
		add = func(ctx context.Context, p db.AddTrialAICreditAssistantSpentParams) error {
			return s.q.AddTrialAICreditTranslationSpent(ctx, db.AddTrialAICreditTranslationSpentParams(p))
		}
	}
	if err := add(ctx, db.AddTrialAICreditAssistantSpentParams{TenantID: tenantID, Micros: micros}); err != nil {
		logging.Error(ctx, err, "trial AI credit spend not counted", "trial-ai-credit-count-failed", logging.TenantID(tenantID))
	}
}
