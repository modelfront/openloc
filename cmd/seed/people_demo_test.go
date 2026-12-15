package main

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/seedid"
	"openloc/internal/testutil"
)

// People › Team, Customers and Vendors (archived ones hidden) each run past
// one page of 10, with
// every role, rights and status state, and the invitations both pending and
// accepted. A second run changes nothing.
func TestSeedPeopleAndVendorsDemo(t *testing.T) {
	pool, _, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	q := db.New(pool)

	healLanguages(ctx, pool)
	clientID, ownerID := seedCoreData(ctx, q)
	seedSecondOrg(ctx, q, ownerID)
	healTenantFields(ctx, pool, clientID)
	vendorID := seedVendorOrg(ctx, q, clientID)
	seedVendorExamples(ctx, q, clientID)
	seedProjectManager(ctx, q, clientID)
	seedDisabledLinguist(ctx, q, clientID)
	// The seed's other people: Rita and Dana (healPortal, which sets up no
	// portal here, with no MT router), and three in-house linguists.
	healPortal(ctx, q, pool, clientID, ownerID)
	for _, p := range [][2]string{
		{seedid.LinguistEmail, seedid.LinguistName}, {seedid.ReviewerEmail, seedid.ReviewerName}, {seedid.NewcomerEmail, seedid.NewcomerName},
	} {
		u, err := ensureSeedUser(ctx, q, p[0], p[1])
		if err == nil {
			err = ensureSeedMember(ctx, q, u.ID, clientID, "linguist")
		}
		if err != nil {
			t.Fatal(err)
		}
	}

	seedPeopleDemo(ctx, q, pool, clientID, ownerID)
	seedVendorListDemo(ctx, q, pool, clientID, ownerID, vendorID)
	first := peopleDemoCounts(t, ctx, pool, clientID)
	seedPeopleDemo(ctx, q, pool, clientID, ownerID)
	seedVendorListDemo(ctx, q, pool, clientID, ownerID, vendorID)
	if again := peopleDemoCounts(t, ctx, pool, clientID); again != first {
		t.Errorf("second run changed the counts: %+v, then %+v", first, again)
	}

	want := peopleCounts{
		team: 12, customers: 11, openVendors: 11,
		extraLinguists: 2, offboarded: 2, emailChanged: 1,
		ownRightsYes: 4, ownRightsNo: 2, followDomain: 5, joinedByDomain: 5, joinedByInvite: 6,
		pendingInvites: 5, acceptedInvites: 10,
	}
	if first != want {
		t.Errorf("counts = %+v\nwant     %+v", first, want)
	}

	var archived, offboarded int
	if err := pool.QueryRow(ctx, `
		SELECT count(*) FILTER (WHERE m.disabled_reason = 'archived'), count(*) FILTER (WHERE m.disabled_reason = 'offboarded')
		FROM memberships m WHERE m.tenant_id = $1`, vendorID).Scan(&archived, &offboarded); err != nil {
		t.Fatal(err)
	}
	if archived != 1 || offboarded != 1 {
		t.Errorf("%s: %d archived, %d offboarded; want 1 and 1", seedid.VendorOrgName, archived, offboarded)
	}

	var heldOpenEnded, commentsOn int
	if err := pool.QueryRow(ctx, `
		SELECT count(*) FILTER (WHERE vendor_work_status = 'on_hold' AND vendor_on_hold_until IS NULL),
		       count(*) FILTER (WHERE linguist_comments_allowed)
		FROM tenants WHERE client_tenant_id = $1`, clientID).Scan(&heldOpenEnded, &commentsOn); err != nil {
		t.Fatal(err)
	}
	if heldOpenEnded != 1 || commentsOn != 1 {
		t.Errorf("vendors: %d on hold with no end, %d letting linguists comment; want 1 and 1", heldOpenEnded, commentsOn)
	}

	var domain *string
	var open bool
	if err := pool.QueryRow(ctx, `SELECT domain, open_registration FROM tenants WHERE slug = $1`, secondOrgSlug).Scan(&domain, &open); err != nil {
		t.Fatal(err)
	}
	if domain == nil || *domain != secondOrgDomain || open {
		t.Errorf("second org: domain %v, sign-up %v; want %s, off", domain, open, secondOrgDomain)
	}
}

type peopleCounts struct {
	team, customers, openVendors                                    int
	extraLinguists, offboarded, emailChanged                        int
	ownRightsYes, ownRightsNo, followDomain                         int
	joinedByDomain, joinedByInvite, pendingInvites, acceptedInvites int
}

func peopleDemoCounts(t *testing.T, ctx context.Context, pool *pgxpool.Pool, tenantID int64) peopleCounts {
	t.Helper()
	var c peopleCounts
	if err := pool.QueryRow(ctx, `
		SELECT count(*) FILTER (WHERE role <> 'requester'),
		       count(*) FILTER (WHERE role = 'requester'),
		       count(*) FILTER (WHERE 'linguist' = ANY(extra_roles)),
		       count(*) FILTER (WHERE disabled_reason = 'offboarded'),
		       count(*) FILTER (WHERE disabled_reason = 'email_changed'),
		       count(*) FILTER (WHERE role = 'requester' AND portal_human),
		       count(*) FILTER (WHERE role = 'requester' AND NOT portal_human),
		       count(*) FILTER (WHERE role = 'requester' AND portal_human IS NULL),
		       count(*) FILTER (WHERE role = 'requester' AND joined_via = 'domain'),
		       count(*) FILTER (WHERE role = 'requester' AND joined_via = 'invite')
		FROM memberships WHERE tenant_id = $1`, tenantID).Scan(
		&c.team, &c.customers, &c.extraLinguists, &c.offboarded, &c.emailChanged,
		&c.ownRightsYes, &c.ownRightsNo, &c.followDomain, &c.joinedByDomain, &c.joinedByInvite); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `
		SELECT count(*) FILTER (WHERE accepted_at IS NULL), count(*) FILTER (WHERE accepted_at IS NOT NULL)
		FROM invites WHERE tenant_id = $1`, tenantID).Scan(&c.pendingInvites, &c.acceptedInvites); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM tenants WHERE client_tenant_id = $1 AND vendor_disabled_kind IS DISTINCT FROM 'archived'`,
		tenantID).Scan(&c.openVendors); err != nil {
		t.Fatal(err)
	}
	return c
}
