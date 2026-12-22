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
// translates column B under a header row, a plain-text profile whose tag
// patterns protect {placeholders} and [buttons], a profile that reads Java
// .properties files, an ending OpenLoc does not know, as plain text with each
// line's key protected, and a regex text profile whose rules read .lng
// files: tab-separated key, text and translation. The demos add no JSON
// profile: an org profile of a format makes a New project upload of that
// format ask for its profile, and the e2e suite drops .json files straight in.
const (
	demoFilterProfileName  = "Product sheet – column B"
	demoTagPatternsProfile = "App strings – placeholders and buttons"
	demoPropertiesProfile  = "Java properties"
	demoRegexTextProfile   = "Game strings (.lng)"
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
	healOneFilterProfile(ctx, q, pool, tenantID, filterprofile.Input{
		Name: demoPropertiesProfile, Format: filterprofile.FormatTXT,
		Options:    &filterprofile.Options{InlineHTML: &off, TagPatterns: []parser.TagPattern{{Name: "Key", Pattern: `^[^=:#!]+[=:]`}}},
		Extensions: &[]string{".properties"},
	})
	healOneFilterProfile(ctx, q, pool, tenantID, filterprofile.Input{
		Name: demoRegexTextProfile, Format: filterprofile.FormatRegex,
		Options: &filterprofile.Options{
			Regex: &parser.RegexOptions{Rules: []parser.RegexRule{
				{Name: "Key, text and translation", Pattern: `^(?P<key>[^\t\n]*)\t(?P<source>[^\t\n]*)\t(?P<target>[^\t\n]*)$`},
			}},
			TagPatterns: []parser.TagPattern{{Name: "Placeholder", Pattern: `\{[^{}\s]+\}`}},
		},
		Extensions: &[]string{".lng"},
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
