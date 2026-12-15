package main

import (
	"context"
	"log"

	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/ptr"
	"openloc/internal/seedid"
)

// seedPerson is one more person of the seed organization for the People
// page. extraLinguist gives a manager the linguist role besides the main one;
// disabled is a disabled reason ("" is enabled), and previousEmail is the
// address the org knew before an email change; joinedVia, human and
// invited are a customer's: how they joined, their own portal right (nil
// follows the domain) and whether an accepted invitation is on file.
type seedPerson struct {
	email, name, role string
	extraLinguist     bool
	pairs             [][2]string
	disabled          string
	previousEmail     string
	joinedVia         string
	human             *bool
	invited           bool
}

// teamDemo fills People › Team past one page of 10: an admin, an admin and a
// project manager who also translate, linguists after the seed's own (who
// stay on the first page, sorted by role then name), and one whose access
// is off after an email change.
var teamDemo = []seedPerson{
	{email: "admin@" + seedid.EmailDomain, name: "Alma Admin", role: auth.RoleAdmin},
	{email: "admin-linguist@" + seedid.EmailDomain, name: "Aiden Polyglot", role: auth.RoleAdmin, extraLinguist: true, pairs: [][2]string{{"en", "fr"}}},
	{email: "pm-linguist@" + seedid.EmailDomain, name: "Petra Polyglot", role: auth.RoleProjectManager, extraLinguist: true, pairs: [][2]string{{"en", "de"}, {"en", "it"}}, invited: true},
	{email: "sofia@" + seedid.EmailDomain, name: "Sofia Spanish", role: auth.RoleLinguist, pairs: [][2]string{{"en", "es"}}, invited: true},
	{email: "tomas@" + seedid.EmailDomain, name: "Tomas Technical", role: auth.RoleLinguist, pairs: [][2]string{{"en", "pt"}}},
	{email: "uma@newmail.example.com", name: "Uma Updated", role: auth.RoleLinguist, pairs: [][2]string{{"en", "nl"}},
		disabled: auth.DisabledEmailChanged, previousEmail: "uma@" + seedid.EmailDomain},
}

// customersDemo fills People › Customers past one page of 10, sorted after
// the seed's Dana and Rita: invited customers outside the domain and domain
// customers, with their own portal right allowed, not allowed or following
// the domain, and one whose access is off.
var customersDemo = []seedPerson{
	{email: "sam@shop.example.com", name: "Sam Shopper", joinedVia: auth.JoinedViaInvite, human: ptr.To(false), invited: true},
	{email: "tara@" + seedid.EmailDomain, name: "Tara Tender", joinedVia: auth.JoinedViaDomain},
	{email: "theo@travel.example.com", name: "Theo Traveller", joinedVia: auth.JoinedViaInvite, human: ptr.To(true), invited: true},
	{email: "uli@" + seedid.EmailDomain, name: "Uli Urgent", joinedVia: auth.JoinedViaDomain, human: ptr.To(true)},
	{email: "vik@visitor.example.com", name: "Vik Visitor", joinedVia: auth.JoinedViaInvite, invited: true, disabled: auth.DisabledOffboarded},
	{email: "wendy@" + seedid.EmailDomain, name: "Wendy Web", joinedVia: auth.JoinedViaDomain},
	{email: "xavier@export.example.com", name: "Xavier Export", joinedVia: auth.JoinedViaInvite, invited: true},
	{email: "yara@" + seedid.EmailDomain, name: "Yara Yearly", joinedVia: auth.JoinedViaDomain, human: ptr.To(false)},
	{email: "zane@zip.example.com", name: "Zane Zipper", joinedVia: auth.JoinedViaInvite, human: ptr.To(true), invited: true},
}

// Sam Shopper keeps a portal draft (portal_requests_demo.go).
const draftCustomerEmail = "sam@shop.example.com"

// pendingInvitesDemo are invitations nobody took yet: two to the team, two
// to customers. Each shows under its list's Show: Pending invites.
var pendingInvitesDemo = []seedInvite{
	{email: "new-linguist@" + seedid.EmailDomain, role: auth.RoleLinguist},
	{email: "new-pm@" + seedid.EmailDomain, role: auth.RoleProjectManager},
	{email: "quinn@quote.example.com", role: auth.RoleCustomer},
	{email: "new-customer@" + seedid.EmailDomain, role: auth.RoleCustomer},
}

// seedPeopleDemo adds the team members, customers and invitations above to
// the seed organization, and gives the second seed org an email domain whose
// sign-up switch is off. Runs after the seed's own people exist. A second
// run puts every state back as it was.
func seedPeopleDemo(ctx context.Context, q *db.Queries, pool *pgxpool.Pool, tenantID, ownerID int64) {
	for _, p := range teamDemo {
		if err := seedOnePerson(ctx, q, pool, tenantID, ownerID, p); err != nil {
			log.Printf("⚠ Failed to seed the team member %s: %v", p.email, err)
		}
	}
	for _, p := range customersDemo {
		p.role = auth.RoleCustomer
		if err := seedOnePerson(ctx, q, pool, tenantID, ownerID, p); err != nil {
			log.Printf("⚠ Failed to seed the customer %s: %v", p.email, err)
		}
	}
	for _, in := range pendingInvitesDemo {
		if err := ensureSeedInvite(ctx, pool, tenantID, ownerID, in); err != nil {
			log.Printf("⚠ Failed to seed the invitation to %s: %v", in.email, err)
		}
	}
	// Paula's own invitation, accepted: a team invite in Accepted invites.
	if err := ensureSeedInvite(ctx, pool, tenantID, ownerID, seedInvite{email: seedid.ProjectManagerEmail, role: auth.RoleProjectManager, accepted: true}); err != nil {
		log.Printf("⚠ Failed to seed the accepted team invitation: %v", err)
	}
	seedSecondOrgDomainOff(ctx, pool)
	log.Printf("✓ People demo: %d more team members, %d more customers, %d pending invitations", len(teamDemo), len(customersDemo), len(pendingInvitesDemo))
}

// seedOnePerson makes one person a member of the tenant in the state p
// describes.
func seedOnePerson(ctx context.Context, q *db.Queries, pool *pgxpool.Pool, tenantID, ownerID int64, p seedPerson) error {
	user, err := ensureSeedUser(ctx, q, p.email, p.name)
	if err != nil {
		return err
	}
	if err := ensureSeedMember(ctx, q, user.ID, tenantID, p.role); err != nil {
		return err
	}
	extras := []string{}
	if p.extraLinguist {
		extras = []string{auth.RoleLinguist}
	}
	if err := q.SetMembershipExtraRoles(ctx, db.SetMembershipExtraRolesParams{UserID: user.ID, TenantID: tenantID, ExtraRoles: extras}); err != nil {
		return err
	}
	if err := seedPairs(ctx, q, tenantID, user.ID, p.pairs); err != nil {
		return err
	}
	if p.role == auth.RoleCustomer {
		if _, err := pool.Exec(ctx, `UPDATE memberships SET joined_via = $3 WHERE user_id = $1 AND tenant_id = $2`,
			user.ID, tenantID, p.joinedVia); err != nil {
			return err
		}
		if _, err := q.SetMembershipPortalHuman(ctx, db.SetMembershipPortalHumanParams{UserID: user.ID, TenantID: tenantID, PortalHuman: p.human}); err != nil {
			return err
		}
	}
	if p.invited {
		if err := ensureSeedInvite(ctx, pool, tenantID, ownerID, seedInvite{email: p.email, role: p.role, accepted: true}); err != nil {
			return err
		}
	}
	return seedDisabled(ctx, q, tenantID, user.ID, p.disabled, p.previousEmail)
}

// seedDisabled turns a membership off for reason, as the app does: by hand
// ("offboarded", "archived") or after an email change from previousEmail.
// No reason leaves it as it is.
func seedDisabled(ctx context.Context, q *db.Queries, tenantID, userID int64, reason, previousEmail string) error {
	switch reason {
	case "":
		return nil
	case auth.DisabledEmailChanged:
		_, err := q.DisableMembershipsForEmailChange(ctx, db.DisableMembershipsForEmailChangeParams{
			UserID: userID, TenantIds: []int64{tenantID}, PreviousEmail: &previousEmail,
		})
		return err
	default:
		_, err := q.DisableMembership(ctx, db.DisableMembershipParams{TenantID: tenantID, UserID: userID, Reason: &reason})
		return err
	}
}

// secondOrgDomain is the second seed org's email domain. Its sign-up switch
// stays off, so People › Customers there shows the domain turned off.
const secondOrgDomain = "acme-localization.example.com"

func seedSecondOrgDomainOff(ctx context.Context, pool *pgxpool.Pool) {
	if _, err := pool.Exec(ctx, `UPDATE tenants SET domain = $2, open_registration = false WHERE slug = $1 AND kind = 'customer'`,
		secondOrgSlug, secondOrgDomain); err != nil {
		log.Printf("⚠ Failed to give the second seed org its email domain: %v", err)
	}
}
