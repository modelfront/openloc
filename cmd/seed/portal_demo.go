package main

import (
	"context"
	"crypto/rand"
	"log"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/demodata"
	"openloc/internal/ptr"
	"openloc/internal/seedid"
	"openloc/internal/settings"
	"openloc/internal/systemworkflow"
	"openloc/internal/template"
)

// portalTemplateName is the seed's Raw MT template, the portal's default
// setup.
const portalTemplateName = "Portal · Raw MT"

// healPortal gives the seed organization two customers and a portal setup
// for English into German, French and Spanish with the demo MT router: one
// invited, who may also use human workflows, and one who joined through the
// org's email domain and follows its rights. The invited one has the
// accepted invitation the People page lists. An org that already publishes
// setups keeps them.
func healPortal(ctx context.Context, q *db.Queries, pool *pgxpool.Pool, tenantID, ownerID int64) {
	human := true
	for _, c := range []struct {
		email, name, via string
		human            *bool
	}{
		{seedid.CustomerEmail, seedid.CustomerName, auth.JoinedViaInvite, &human},
		{seedid.DomainCustomerEmail, seedid.DomainCustomerName, auth.JoinedViaDomain, nil},
	} {
		customer, err := ensureSeedUser(ctx, q, c.email, c.name)
		if err == nil && customer.Name != c.name {
			// The seed customers are fixtures: keep their names as seedid says.
			customer, err = q.UpdateUserProfile(ctx, db.UpdateUserProfileParams{ID: customer.ID, Name: c.name})
		}
		if err == nil {
			err = ensureSeedMember(ctx, q, customer.ID, tenantID, auth.RoleCustomer)
		}
		if err == nil {
			_, err = pool.Exec(ctx, `UPDATE memberships SET joined_via = $3, portal_human = $4 WHERE user_id = $1 AND tenant_id = $2`,
				customer.ID, tenantID, c.via, c.human)
		}
		if err == nil && c.via == auth.JoinedViaInvite {
			err = ensureSeedInvite(ctx, pool, tenantID, ownerID, seedInvite{email: c.email, role: auth.RoleCustomer, accepted: true})
		}
		if err != nil {
			log.Printf("⚠ Failed to seed the portal customer %s: %v", c.email, err)
			return
		}
		log.Printf("✓ Portal customer: %s", c.email)
	}

	if setups, err := q.ListPortalOrgSetups(ctx, tenantID); err != nil {
		log.Printf("⚠ Could not read the portal setups: %v", err)
		return
	} else if len(setups) > 0 {
		return
	}
	router, err := mtRouterByName(ctx, q, tenantID, demodata.MTRouterName)
	if err != nil {
		log.Printf("  ⚠ %v; the portal is not set up", err)
		return
	}
	if err := systemworkflow.EnsurePretranslate(ctx, q, tenantID); err != nil {
		log.Printf("⚠ Could not ensure the Pre-translation workflow: %v", err)
		return
	}
	wf, err := systemworkflow.Pretranslate(ctx, q, tenantID)
	if err != nil {
		log.Printf("⚠ Could not read the Pre-translation workflow: %v", err)
		return
	}
	tmpl, _, err := template.Create(ctx, q, pool, tenantID, template.CreateInput{
		Name:           portalTemplateName,
		SourceLanguage: ptr.To("en"), TargetLanguages: []string{"de", "fr", "es"},
		Setup: settings.Setup{MTRouterID: &router, WorkflowID: &wf.ID},
	})
	if err != nil {
		log.Printf("⚠ Could not create the portal template: %v", err)
		return
	}
	if err := q.InsertPortalOrgSetup(ctx, db.InsertPortalOrgSetupParams{
		TenantID: tenantID, TemplateID: tmpl.ID, Label: "General", IsDefault: true,
	}); err != nil {
		log.Printf("⚠ Could not publish the portal setup: %v", err)
		return
	}
	log.Printf("  ✓ Portal set up, default setup %q", portalTemplateName)
}

// seedInvite is an invitation the seed organization sent: to a team member,
// a customer, or (vendorOrg set) the admin of a vendor org. accepted says
// whether the person took it.
type seedInvite struct {
	email, role, vendorOrg string
	accepted               bool
}

// ensureSeedInvite gives the org the invitation once: the People page lists
// it under Pending or Accepted invites. A pending one expires in 7 days from
// when it was made.
func ensureSeedInvite(ctx context.Context, pool *pgxpool.Pool, tenantID, inviterID int64, in seedInvite) error {
	kind, vendorOrg := auth.InviteKindMember, (*string)(nil)
	if in.vendorOrg != "" {
		kind, vendorOrg = auth.InviteKindVendorOrg, &in.vendorOrg
	}
	var acceptedAt *time.Time
	if in.accepted {
		now := time.Now()
		acceptedAt = &now
	}
	_, err := pool.Exec(ctx, `
		INSERT INTO invites (tenant_id, email, role, invited_by, token, expires_at, kind, vendor_org_name, accepted_at)
		SELECT $1, $2, $3, $4, $5, now() + interval '7 days', $6, $7, $8
		WHERE NOT EXISTS (
			SELECT 1 FROM invites WHERE tenant_id = $1 AND email = $2 AND role = $3 AND kind = $6
			  AND (accepted_at IS NOT NULL) = $9
		)`,
		tenantID, in.email, auth.StoredRole(in.role), inviterID, rand.Text(), kind, vendorOrg, acceptedAt, in.accepted)
	return err
}
