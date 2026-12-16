package main

import (
	"context"
	"errors"
	"log"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/ai"
	"openloc/internal/aiusage"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/ptr"
)

// healAIKeyLimitDemo gives the Claude engine key a monthly token limit and
// this month's tokens past 80% of it, so Integrations › Claude
// shows the key's usage, its limits and the "% of limit" chip. A key that
// already has a limit is left as it is.
func healAIKeyLimitDemo(ctx context.Context, pool *pgxpool.Pool, q *db.Queries, tenantID int64) {
	tokens, err := q.ListVendorTokens(ctx, tenantID)
	if err != nil {
		log.Printf("⚠ Could not list AI keys for the limit demo: %v", err)
		return
	}
	var keyID int64
	for _, t := range tokens {
		if t.Provider == ai.ProviderClaude && t.Purpose == ai.PurposeEngine {
			keyID = t.ID
			break
		}
	}
	if keyID == 0 {
		return
	}
	if _, err := q.GetAIKeyLimit(ctx, db.GetAIKeyLimitParams{TokenID: keyID, TenantID: tenantID}); err == nil {
		return
	} else if !errors.Is(err, pgx.ErrNoRows) {
		log.Printf("⚠ Could not read the Claude key's limit: %v", err)
		return
	}
	// Spread over the days of the month so far, in the month's first hour of
	// each day, so the rows never fall into next month.
	month := aiusage.MonthStart(time.Now())
	days := max(int(time.Since(month).Hours()/24), 1)
	rows := []struct {
		model, purpose string
		in, out        int64
	}{
		{"claude-opus-5-5", "mt", 1_420_000, 260_000},
		{"claude-haiku-5-5", "qe_ape", 230_000, 41_000},
		{"claude-sonnet-5-5", "assistant", 18_000, 6_000},
	}
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		for _, r := range rows {
			for d := range days {
				if _, err := tx.Exec(ctx, `
					INSERT INTO ai_usage_events (tenant_id, purpose, provider, model, token_id, input_tokens, output_tokens, created_at)
					VALUES ($1, $2, 'claude', $3, $4, $5, $6, $7)`,
					tenantID, r.purpose, r.model, keyID, r.in/int64(days), r.out/int64(days), month.AddDate(0, 0, d).Add(30*time.Minute)); err != nil {
					return err
				}
			}
		}
		return db.New(tx).UpsertAIKeyLimit(ctx, db.UpsertAIKeyLimitParams{
			TokenID: keyID, TenantID: tenantID,
			// About 1.97M tokens used: past 80% of the limit.
			TokensLimit: ptr.To(int64(2_400_000)),
		})
	})
	if err != nil {
		log.Printf("⚠ Could not seed the Claude key's limit demo: %v", err)
		return
	}
	log.Printf("✓ Claude key: a monthly token limit and this month's usage")
}
