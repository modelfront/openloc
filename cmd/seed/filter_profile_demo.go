package main

import (
	"context"
	"log"

	"github.com/jackc/pgx/v5/pgxpool"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/filterprofile"
	"openloc/internal/parser"
)

// The filter profile demos, so the Filter profiles page shows org profiles
// next to the built-ins and an upload can pick them: an Excel profile that
// translates column B under a header row, and a plain-text profile whose tag
// patterns protect {placeholders} and [buttons].
const (
	demoFilterProfileName  = "Product sheet – column B"
	demoTagPatternsProfile = "App strings – placeholders and buttons"
)

func healFilterProfile(ctx context.Context, q *db.Queries, pool *pgxpool.Pool, tenantID int64) {
	off := false
	healOneFilterProfile(ctx, q, pool, tenantID, filterprofile.Input{
		Name: demoFilterProfileName, Format: filterprofile.FormatXLSX,
		Options: &filterprofile.Options{XLSX: &filterprofile.XLSXRules{HeaderRow: true, Columns: []string{"B"}}},
	})
	healOneFilterProfile(ctx, q, pool, tenantID, filterprofile.Input{
		Name: demoTagPatternsProfile, Format: filterprofile.FormatTXT,
		Options: &filterprofile.Options{InlineHTML: &off, TagPatterns: []parser.TagPattern{
			{Name: "Placeholder", Pattern: `\{[^{}\s]+\}`},
			{Name: "Square brackets", Pattern: `\[[^\[\]]+\]`},
		}},
	})
}

// healOneFilterProfile creates in unless the tenant has an org profile of its
// name and format.
func healOneFilterProfile(ctx context.Context, q *db.Queries, pool *pgxpool.Pool, tenantID int64, in filterprofile.Input) {
	svc := filterprofile.NewService(q, pool)
	profiles, err := svc.List(ctx, tenantID, in.Format)
	if err != nil {
		log.Printf("⚠ Could not list filter profiles: %v", err)
		return
	}
	for _, p := range profiles {
		if p.Name == in.Name && !p.Builtin {
			log.Printf("✓ Filter profile: %s (ID: %d)", p.Name, p.ID)
			return
		}
	}
	profile, err := svc.Create(ctx, tenantID, 0, in)
	if err != nil {
		log.Printf("⚠ Failed to create the filter profile %q: %v", in.Name, err)
		return
	}
	log.Printf("✓ Created filter profile %q", profile.Name)
}
