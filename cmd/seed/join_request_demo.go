package main

import (
	"context"
	"errors"
	"log"

	"github.com/jackc/pgx/v5"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/seedid"
)

// joinRequestDemo is who asked to join the seed organization: people of its
// domain with no organization, listed under People › Team › Show › Join
// requests. Signing in as one on the portal's sign-in page makes them a
// customer (the domain is open), which takes their request off the list.
var joinRequestDemo = []struct{ email, name, kind string }{
	{"jo@" + seedid.EmailDomain, "Jo Joiner", auth.JoinKindTeam},
	{"kim@" + seedid.EmailDomain, "", auth.JoinKindPortal},
}

// seedJoinRequestDemo files the requests above once. An existing person or
// request is kept as it is.
func seedJoinRequestDemo(ctx context.Context, q *db.Queries, tenantID int64) {
	for _, p := range joinRequestDemo {
		user, err := q.GetUserByEmail(ctx, p.email)
		if errors.Is(err, pgx.ErrNoRows) {
			name := p.name
			if name == "" {
				name = p.email
			}
			user, err = q.CreateUser(ctx, db.CreateUserParams{Email: p.email, Name: name})
		}
		if err != nil {
			log.Printf("⚠ Failed to seed join request person %s: %v", p.email, err)
			continue
		}
		if _, err := q.UpsertJoinRequest(ctx, db.UpsertJoinRequestParams{TenantID: tenantID, UserID: user.ID, Kind: p.kind}); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			log.Printf("⚠ Failed to seed the join request of %s: %v", p.email, err)
		}
	}
}
