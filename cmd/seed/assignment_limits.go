package main

import (
	"context"
	"fmt"
	"log"

	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/assignlimit"
	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/seedid"
)

// seedAssignmentLimits shows the assignment limits. The in-house linguist
// gets every language pair the demo projects use, so tasks still go to them;
// a reviewer may take Review only, in en→de; a newcomer has no pair, so the
// Members tab's banner names them. Globex Linguistics may work on Finance and
// Legal only, and its active admin on Finance only, so its Members page warns
// that nobody can work on Legal. Runs after every demo project exists.
func seedAssignmentLimits(ctx context.Context, q *db.Queries, pool *pgxpool.Pool, clientID int64) {
	if err := seedLinguistPairs(ctx, q, pool, clientID); err != nil {
		log.Printf("⚠ Failed to give the in-house linguist the demo pairs: %v", err)
	}
	if err := seedReviewer(ctx, q, clientID); err != nil {
		log.Printf("⚠ Failed to seed the Review-only member: %v", err)
	}
	newcomer, err := ensureSeedUser(ctx, q, seedid.NewcomerEmail, seedid.NewcomerName)
	if err == nil {
		err = ensureSeedMember(ctx, q, newcomer.ID, clientID, auth.RoleLinguist)
	}
	if err != nil {
		log.Printf("⚠ Failed to seed the member with no pairs: %v", err)
	}
	if err := seedVendorDomains(ctx, q, pool, clientID); err != nil {
		log.Printf("⚠ Failed to seed the vendor org's domains: %v", err)
	}
	log.Printf("✓ Assignment limits: %s Review only, %s no pairs, %s Finance and Legal only",
		seedid.ReviewerName, seedid.NewcomerName, seedid.VendorPartlyIdleOrgName)
}

// linguistTargets are the targets the in-house linguist works from English,
// besides the demo projects' pairs: the other seed commands (make seed-all)
// add projects in them after this seed.
var linguistTargets = []string{"de", "fr", "es", "it", "ja", "pt", "nl", "pl", "zh", "ko", "ar", "he"}

// seedLinguistPairs gives the in-house linguist every pair of the org's jobs,
// and English into each of linguistTargets.
func seedLinguistPairs(ctx context.Context, q *db.Queries, pool *pgxpool.Pool, clientID int64) error {
	linguist, err := q.GetUserByEmail(ctx, seedid.LinguistEmail)
	if err != nil {
		return fmt.Errorf("find the linguist: %w", err)
	}
	rows, err := pool.Query(ctx, `SELECT DISTINCT p.source_language, j.target_language
		FROM jobs j JOIN files f ON f.id = j.file_id JOIN projects p ON p.id = f.project_id
		WHERE p.tenant_id = $1 AND p.deleted_at IS NULL`, clientID)
	if err != nil {
		return err
	}
	defer rows.Close()
	var pairs [][2]string
	for _, tgt := range linguistTargets {
		pairs = append(pairs, [2]string{"en", tgt})
	}
	for rows.Next() {
		var src, tgt string
		if err := rows.Scan(&src, &tgt); err != nil {
			return err
		}
		pairs = append(pairs, [2]string{src, tgt})
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, p := range pairs {
		if err := q.InsertUserLanguagePair(ctx, db.InsertUserLanguagePairParams{
			UserID: linguist.ID, SourceLang: p[0], TargetLang: p[1], TenantID: clientID,
		}); err != nil {
			return err
		}
	}
	return nil
}

// seedReviewer adds the reviewer, with en→de and the Review step only.
func seedReviewer(ctx context.Context, q *db.Queries, clientID int64) error {
	reviewer, err := ensureSeedUser(ctx, q, seedid.ReviewerEmail, seedid.ReviewerName)
	if err != nil {
		return err
	}
	if err := ensureSeedMember(ctx, q, reviewer.ID, clientID, auth.RoleLinguist); err != nil {
		return err
	}
	if err := q.InsertUserLanguagePair(ctx, db.InsertUserLanguagePairParams{
		UserID: reviewer.ID, SourceLang: "en", TargetLang: "de", TenantID: clientID,
	}); err != nil {
		return err
	}
	review, err := q.GetStepDefinitionByName(ctx, db.GetStepDefinitionByNameParams{TenantID: clientID, Name: "Review"})
	if err != nil {
		return fmt.Errorf("find the Review step: %w", err)
	}
	_, err = assignlimit.ReplaceMember(ctx, q, clientID, reviewer.ID, assignlimit.Input{StepIDs: []int64{review.ID}})
	return err
}

// seedVendorDomains limits Globex Linguistics to Finance and Legal, and its
// active admin to Finance, so nobody there can work on Legal.
func seedVendorDomains(ctx context.Context, q *db.Queries, pool *pgxpool.Pool, clientID int64) error {
	finance, err := ensureDomainValue(ctx, q, clientID, "Finance")
	if err != nil {
		return err
	}
	legal, err := ensureDomainValue(ctx, q, clientID, "Legal")
	if err != nil {
		return err
	}
	vendor, err := q.GetTenantBySlug(ctx, seedid.VendorPartlyIdleOrgSlug)
	if err != nil {
		return fmt.Errorf("find %s: %w", seedid.VendorPartlyIdleOrgName, err)
	}
	if _, err := assignlimit.SetVendor(ctx, pool, clientID, vendor.ID, assignlimit.Input{DomainIDs: []int64{finance, legal}}); err != nil {
		return err
	}
	admin, err := q.GetUserByEmail(ctx, "globex-admin@"+seedid.VendorOrgEmailDomain)
	if err != nil {
		return fmt.Errorf("find the Globex admin: %w", err)
	}
	_, err = assignlimit.SetMember(ctx, pool, vendor.ID, admin.ID, assignlimit.Input{DomainIDs: []int64{finance}})
	return err
}
