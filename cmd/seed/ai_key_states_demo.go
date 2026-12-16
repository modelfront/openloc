package main

import (
	"context"
	"log"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/ai"
	"openloc/internal/aiusage"
)

// demoKeyUse is one model's tokens on a demo key; lastMonth puts them in the
// month before this one.
type demoKeyUse struct {
	model, purpose string
	in, out        int64
	lastMonth      bool
}

// demoKeyState is one extra Claude key that shows a state of the key row and
// its Usage box.
type demoKeyState struct {
	name  string
	limit *int64 // nil: no limit
	// modelLimits are limits per model; a key has these or limit, never both.
	modelLimits map[string]int64
	uses        []demoKeyUse
}

func demoLimit(n int64) *int64 { return &n }

var demoKeyStates = []demoKeyState{
	{name: "Under 80%", limit: demoLimit(1_000_000), uses: []demoKeyUse{
		{"claude-opus-5-5", "mt", 300_000, 60_000, false},
		{"claude-opus-5-5", "mt", 410_000, 82_000, true},
	}},
	{name: "At the limit", limit: demoLimit(100_000), uses: []demoKeyUse{
		{"claude-haiku-5-5", "qe_ape", 80_000, 20_000, false},
		{"claude-sonnet-5-5", "mt", 90_000, 9_000, true},
	}},
	{name: "No limit", uses: []demoKeyUse{
		{"claude-opus-5-5", "mt", 120_000, 30_000, false},
		{"claude-haiku-5-5", "qe_ape", 45_000, 5_000, false},
		{"claude-sonnet-5-5", "assistant", 40_000, 12_000, false},
	}},
	{name: "Unused", limit: demoLimit(500_000)},
	{name: "Overnight batch key for the marketing site translations (EU)", limit: demoLimit(500_000), uses: []demoKeyUse{
		{"claude-opus-5-5", "mt", 200_000, 50_000, false},
	}},
	{name: "Limits per model", modelLimits: map[string]int64{"claude-opus-5-5": 200_000, "claude-haiku-5-5": 100_000}, uses: []demoKeyUse{
		{"claude-opus-5-5", "mt", 140_000, 30_000, false},
		{"claude-haiku-5-5", "qe_ape", 20_000, 5_000, false},
		{"claude-sonnet-5-5", "assistant", 60_000, 10_000, false},
	}},
	{name: "Used last month only", limit: demoLimit(200_000), uses: []demoKeyUse{
		{"claude-sonnet-5-5", "mt", 150_000, 30_000, true},
	}},
}

// healAIKeyStatesDemo adds the Claude keys in demoKeyStates next to the
// Default key, so Integrations › Claude shows every limit chip (none, under
// 80%, from 80%, reached), limits per model, a key with no usage, a long name
// and usage last month. A key already there by name is left as it is.
func healAIKeyStatesDemo(ctx context.Context, pool *pgxpool.Pool, tenantID int64) {
	month := aiusage.MonthStart(time.Now())
	added := 0
	for _, k := range demoKeyStates {
		err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			var keyID int64
			err := tx.QueryRow(ctx, `
				INSERT INTO ai_vendor_tokens (vendor_id, name, api_key_encrypted, connection_id, key_last4, purpose)
				SELECT t.vendor_id, $3, t.api_key_encrypted, t.connection_id, t.key_last4, t.purpose
				FROM ai_vendor_tokens t JOIN ai_vendors v ON v.id = t.vendor_id
				WHERE v.tenant_id = $1 AND v.provider = $2 AND t.purpose = $4 AND t.name = $5
				  AND NOT EXISTS (SELECT 1 FROM ai_vendor_tokens o WHERE o.vendor_id = t.vendor_id AND o.name = $3)
				LIMIT 1
				RETURNING id`,
				tenantID, ai.ProviderClaude, k.name, ai.PurposeEngine, ai.DefaultTokenName).Scan(&keyID)
			if err == pgx.ErrNoRows {
				return nil // already there, or no Default key to copy
			}
			if err != nil {
				return err
			}
			if k.limit != nil {
				if _, err := tx.Exec(ctx, `INSERT INTO ai_key_limits (token_id, tenant_id, tokens_limit) VALUES ($1, $2, $3)`,
					keyID, tenantID, *k.limit); err != nil {
					return err
				}
			}
			for model, n := range k.modelLimits {
				if _, err := tx.Exec(ctx, `INSERT INTO ai_key_model_limits (token_id, tenant_id, model, tokens_limit) VALUES ($1, $2, $3, $4)`,
					keyID, tenantID, model, n); err != nil {
					return err
				}
			}
			for _, u := range k.uses {
				at := month.Add(30 * time.Minute)
				if u.lastMonth {
					at = month.AddDate(0, -1, 0).Add(30 * time.Minute)
				}
				if _, err := tx.Exec(ctx, `
					INSERT INTO ai_usage_events (tenant_id, purpose, provider, model, token_id, input_tokens, output_tokens, created_at)
					VALUES ($1, $2, 'claude', $3, $4, $5, $6, $7)`,
					tenantID, u.purpose, u.model, keyID, u.in, u.out, at); err != nil {
					return err
				}
			}
			added++
			return nil
		})
		if err != nil {
			log.Printf("⚠ Could not seed the demo Claude key %q: %v", k.name, err)
		}
	}
	if added > 0 {
		log.Printf("✓ Claude: %d demo keys, one for each limit and usage state", added)
	}
}
