// Package trialcredit is the trial AI credit: on a server we host and share,
// an organization in its trial may turn on a credit for the built-in
// Assistant, so it needs no AI key of its own. The model runs at Amazon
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

// Status is one organization's credit.
type Status struct {
	// Offered: a shared server, the organization's own trial that has not
	// ended, and a limit above 0.
	Offered    bool  `json:"offered"`
	On         bool  `json:"on"`
	LimitCents int64 `json:"limit_cents"`
	// SpentCents is rounded up, so any use shows.
	SpentCents  int64 `json:"spent_cents"`
	spentMicros int64
}

// Active: the Assistant may run on the credit.
func (st Status) Active() bool {
	return st.Offered && st.On && st.spentMicros < st.LimitCents*microsPerCent
}

// UsedUp: on and offered, and the limit is spent.
func (st Status) UsedUp() bool { return st.Offered && st.On && !st.Active() }

// Ended: on, and no longer offered, as when the trial ended.
func (st Status) Ended() bool { return st.On && !st.Offered }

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
	return Status{
		Offered: shared && row.InTrial && row.AiCreditCents > 0,
		On:      row.AiCreditOn, LimitCents: row.AiCreditCents,
		SpentCents: SpentCents(row.AiCreditSpentMicros), spentMicros: row.AiCreditSpentMicros,
	}, nil
}

// SpentCents is an amount in millionths of a dollar as US cents, rounded up.
func SpentCents(micros int64) int64 { return (micros + microsPerCent - 1) / microsPerCent }

// ErrNotOffered refuses to turn on a credit the organization is not offered.
var ErrNotOffered = errors.New("trial AI credit not offered")

// SetOn turns the organization's credit on or off; userID turned it on.
func (s *Service) SetOn(ctx context.Context, tenantID, userID int64, on bool) (Status, error) {
	st, err := s.Status(ctx, tenantID)
	if err != nil {
		return Status{}, err
	}
	if on && !st.Offered {
		return Status{}, ErrNotOffered
	}
	if s == nil || st.On == on {
		return st, nil
	}
	if err := s.q.SetTrialAICreditOn(ctx, db.SetTrialAICreditOnParams{TenantID: tenantID, UserID: userID, CreditOn: on}); err != nil {
		return Status{}, fmt.Errorf("set trial AI credit: %w", err)
	}
	return s.Status(ctx, tenantID)
}

// countTimeout bounds the write of one call's cost, which outlives the
// request.
const countTimeout = 5 * time.Second

// Count adds one model call's cost, its tokens times the price. It runs on
// a context that outlives ctx, so a cut call is counted too.
func (s *Service) Count(ctx context.Context, tenantID, inputTokens, outputTokens int64) {
	micros := int64(math.Ceil(float64(inputTokens)*s.settings.InputPrice + float64(outputTokens)*s.settings.OutputPrice))
	if micros <= 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), countTimeout)
	defer cancel()
	if err := s.q.AddTrialAICreditSpent(ctx, db.AddTrialAICreditSpentParams{TenantID: tenantID, Micros: micros}); err != nil {
		logging.Error(ctx, err, "trial AI credit spend not counted", "trial-ai-credit-count-failed", logging.TenantID(tenantID))
	}
}
