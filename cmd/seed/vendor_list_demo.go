package main

import (
	"context"
	"log"
	"strings"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/ptr"
	"openloc/internal/seedid"
)

// vendorListDemo is one more vendor org of the seed organization, for
// People › Vendors past one page of 10 with archived ones hidden, as the list
// opens. Their names sort after the seed's other vendor orgs, which stay on
// the first page.
type vendorListDemo struct {
	name, slug, status, note string
	// linguistComments lets the vendor's linguists write comments the client
	// reads.
	linguistComments bool
	people           []seedVendor
}

var vendorsDemo = []vendorListDemo{
	{name: "Vandelay Translations", slug: "vandelay-translations", status: auth.VendorStatusOnHold, note: "Waiting for the new contract",
		people: []seedVendor{{"vandelay-admin@" + seedid.VendorOrgEmailDomain, "Val Vandelay", auth.RoleAdmin, [][2]string{{"en", "fr"}}, 0, false}}},
	{name: "Wonka Words", slug: "wonka-words", status: auth.VendorStatusActive, linguistComments: true,
		people: []seedVendor{
			{"wonka-admin@" + seedid.VendorOrgEmailDomain, "Will Wonka", auth.RoleAdmin, nil, 0, false},
			{"wonka-linguist@" + seedid.VendorOrgEmailDomain, "Winnie Words", auth.RoleLinguist, [][2]string{{"en", "de"}}, 0, false},
		}},
	{name: "Xanadu Language Services", slug: "xanadu-language-services", status: auth.VendorStatusActive,
		people: []seedVendor{
			{"xanadu-admin@" + seedid.VendorOrgEmailDomain, "Xena Active", auth.RoleAdmin, [][2]string{{"en", "pl"}}, 0, false},
			{"xanadu-admin-2@" + seedid.VendorOrgEmailDomain, "Xander Second", auth.RoleAdmin, nil, 0, false},
			{"xanadu-admin-idle@" + seedid.VendorOrgEmailDomain, "Xia Idle", auth.RoleAdmin, nil, 120, true},
		}},
	{name: "Yoyodyne Localization", slug: "yoyodyne-localization", status: auth.VendorStatusTesting, note: "Trial with two marketing files",
		people: []seedVendor{{"yoyodyne-admin@" + seedid.VendorOrgEmailDomain, "Yuri Trial", auth.RoleAdmin, [][2]string{{"en", "ja"}}, 0, false}}},
	{name: "Zenith Words", slug: "zenith-words", status: auth.VendorStatusActive,
		people: []seedVendor{{"zenith-admin@" + seedid.VendorOrgEmailDomain, "Zoe Zenith", auth.RoleAdmin, [][2]string{{"en", "zh"}}, 0, false}}},
	{name: "Zorg Translations", slug: "zorg-translations", status: auth.VendorStatusActive,
		people: []seedVendor{{"zorg-admin@" + seedid.VendorOrgEmailDomain, "Zed Zorg", auth.RoleAdmin, [][2]string{{"en", "ko"}}, 0, false}}},
	{name: "Zylo Language Partners", slug: "zylo-language-partners", status: auth.VendorStatusActive,
		people: []seedVendor{{"zylo-admin@" + seedid.VendorOrgEmailDomain, "Zara Zylo", auth.RoleAdmin, [][2]string{{"en", "sv"}}, 0, false}}},
}

// acmeVendorsLeavers are people of the seed vendor org whose access its
// admins turned off: one by hand, one when the work ended (Archived).
var acmeVendorsLeavers = []struct {
	email, name, reason string
}{
	{"vendor-linguist-left@" + seedid.VendorOrgEmailDomain, "Otto Offboarded", auth.DisabledOffboarded},
	{"vendor-linguist-done@" + seedid.VendorOrgEmailDomain, "Archie Archived", auth.DisabledArchived},
}

// seedVendorListDemo adds the vendor orgs above, two leavers to the seed
// vendor org's own team, and the client's vendor invitations: one pending,
// and the accepted one the seed vendor org came from. A second run puts
// every state back as it was.
func seedVendorListDemo(ctx context.Context, q *db.Queries, pool *pgxpool.Pool, clientID, ownerID, acmeVendorsID int64) {
	for _, v := range vendorsDemo {
		t := ensureVendorTenant(ctx, q, v.name, v.slug, clientID)
		if t == nil {
			continue
		}
		seedVendorPeople(ctx, q, t.ID, v.people)
		var note *string
		if v.note != "" {
			note = ptr.To(v.note)
		}
		// On hold with no end date: it stays on hold until someone changes it.
		seedVendorStatus(ctx, q, clientID, t, v.status, note, pgtype.Timestamptz{})
		if _, err := q.SetVendorLinguistComments(ctx, db.SetVendorLinguistCommentsParams{
			VendorTenantID: t.ID, ClientTenantID: &clientID, Allowed: v.linguistComments,
		}); err != nil {
			log.Printf("⚠ Failed to set the comments switch of %s: %v", v.name, err)
		}
	}
	if acmeVendorsID != 0 {
		for _, p := range acmeVendorsLeavers {
			seedVendorPeople(ctx, q, acmeVendorsID, []seedVendor{{p.email, p.name, auth.RoleLinguist, [][2]string{{"en", "de"}}, 0, false}})
			user, err := q.GetUserByEmail(ctx, p.email)
			if err == nil {
				err = seedDisabled(ctx, q, acmeVendorsID, user.ID, p.reason, "")
			}
			if err != nil {
				log.Printf("⚠ Failed to disable %s in %s: %v", p.email, seedid.VendorOrgName, err)
			}
		}
	}
	for _, in := range []seedInvite{
		{email: "admin@massive-dynamic.example.com", role: auth.RoleAdmin, vendorOrg: "Massive Dynamic Translations"},
		{email: seedid.VendorAdminEmail, role: auth.RoleAdmin, vendorOrg: seedid.VendorOrgName, accepted: true},
	} {
		if err := ensureSeedInvite(ctx, pool, clientID, ownerID, in); err != nil {
			log.Printf("⚠ Failed to seed the vendor invitation to %s: %v", in.email, err)
		}
	}
	names := make([]string, len(vendorsDemo))
	for i, v := range vendorsDemo {
		names[i] = v.name
	}
	log.Printf("✓ Vendors demo: %s", strings.Join(names, ", "))
}
