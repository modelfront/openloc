package auth

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/dashboarddefaults"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/mtdefaults"
)

// provisionError names the provisioning step that failed, so HTTP callers can
// report it without leaking the database error.
type provisionError struct {
	what string
	err  error
}

func (e *provisionError) Error() string { return e.what + ": " + e.err.Error() }
func (e *provisionError) Unwrap() error { return e.err }

// provisionApprovedTenant creates an approved tenant with everything a new org
// starts with: the deployment's built-in MT engine, the default dashboards and
// the default workflow. It runs on q, so it shares the caller's transaction;
// a half-provisioned org cannot exist.
func provisionApprovedTenant(ctx context.Context, q db.Querier, name string, domain *string) (db.Tenant, error) {
	tenant, err := createTenantWithSlugRetry(ctx, name, func(slug string) (db.Tenant, error) {
		return q.CreateApprovedTenant(ctx, db.CreateApprovedTenantParams{
			Name:   name,
			Slug:   slug,
			Domain: domain,
		})
	})
	if err != nil {
		return db.Tenant{}, &provisionError{"organization", err}
	}
	return tenant, provisionDefaults(ctx, q, tenant.ID)
}

// provisionDefaults gives a new org what every org starts with, on q.
func provisionDefaults(ctx context.Context, q db.Querier, tenantID int64) error {
	// The built-in MT engine is created now, not at the next server restart: the
	// Integrations page shows it as built in and ready, so without the row it
	// advertises a vendor that cannot be assigned to anything.
	if err := mtdefaults.EnsureForTenant(ctx, q, tenantID); err != nil {
		return &provisionError{"organization", err}
	}
	if err := dashboarddefaults.InstallDefaults(ctx, q, tenantID, nil); err != nil {
		return &provisionError{"organization", err}
	}
	if err := EnsureDefaultWorkflow(ctx, q, tenantID); err != nil {
		return &provisionError{"default workflow", err}
	}
	return nil
}

// ErrAccountExists is returned by CreateOrgWithOwner and SetUpFirstOrg when
// the owner email already has an account.
var ErrAccountExists = errors.New("an account for this email already exists")

// ErrSetupDone is returned by SetUpFirstOrg once the server has an
// organization.
var ErrSetupDone = errors.New("this server already has an organization")

// InputError is a refused field value; its message is safe to show.
type InputError struct{ msg string }

func (e *InputError) Error() string { return e.msg }

// NewOrg is an organization and the owner who creates it. OwnerName is
// optional and defaults to the email.
type NewOrg struct {
	OrgName   string
	OwnerName string
	Email     string
	Password  string
	// ProviderVerified: Google or Microsoft verified the email. The owner has
	// no password, and an existing account with the email becomes the owner.
	ProviderVerified bool
	// AcceptStoreTerms: the owner ticked the Store Terms for the
	// organization. The setup page needs it; `server create-org` makes an
	// organization without it, which is held until its owner accepts.
	AcceptStoreTerms bool
	// StoreTermsVersion is the version of the Store Terms the server knows
	// when the owner ticks; "" when none.
	StoreTermsVersion string
}

// CreateOrgWithOwner creates an approved organization and its owner, who signs
// in with the given password. Tenant, owner and membership are written in one
// transaction. This is the first-run path for a self-hosted install, which has
// no OAuth and no email set up yet: password sign-in is always available.
func CreateOrgWithOwner(ctx context.Context, pool *pgxpool.Pool, name, ownerEmail, password string) (db.Tenant, db.User, error) {
	return createOrgWithOwner(ctx, pool, NewOrg{OrgName: name, Email: ownerEmail, Password: password}, false)
}

// SetUpFirstOrg is CreateOrgWithOwner for the setup page: it refuses with
// ErrSetupDone once the server has an organization, and with
// ErrStoreTermsRequired without the tick. The check and the creation run
// under one lock, so only the first of two visitors wins.
func SetUpFirstOrg(ctx context.Context, pool *pgxpool.Pool, in NewOrg) (db.Tenant, db.User, error) {
	if !in.AcceptStoreTerms {
		return db.Tenant{}, db.User{}, ErrStoreTermsRequired
	}
	return createOrgWithOwner(ctx, pool, in, true)
}

func (in *NewOrg) normalize() error {
	in.OrgName = strings.TrimSpace(in.OrgName)
	in.OwnerName = strings.TrimSpace(in.OwnerName)
	in.Email = normalizeEmail(in.Email)
	if in.OrgName == "" {
		return &InputError{"organization name is required"}
	}
	if in.Email == "" || !strings.Contains(in.Email, "@") {
		return &InputError{"a valid owner email is required"}
	}
	if in.ProviderVerified {
		in.Password = ""
	} else if err := ValidatePassword(in.Password); err != nil {
		return &InputError{err.Error()}
	}
	if in.OwnerName == "" {
		in.OwnerName = in.Email
	}
	return nil
}

func createOrgWithOwner(ctx context.Context, pool *pgxpool.Pool, in NewOrg, firstOnly bool) (db.Tenant, db.User, error) {
	if err := in.normalize(); err != nil {
		return db.Tenant{}, db.User{}, err
	}
	var hash *string
	if !in.ProviderVerified {
		h, err := HashPassword(in.Password)
		if err != nil {
			return db.Tenant{}, db.User{}, fmt.Errorf("hash password: %w", err)
		}
		hash = &h
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		return db.Tenant{}, db.User{}, fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback(ctx)
	q := db.New(tx)

	if firstOnly {
		if err := lockOpenSetup(ctx, q); err != nil {
			return db.Tenant{}, db.User{}, err
		}
	}

	existing, err := q.GetUserByEmail(ctx, in.Email)
	switch {
	case err == nil && !in.ProviderVerified:
		return db.Tenant{}, db.User{}, ErrAccountExists
	case err != nil && !errors.Is(err, pgx.ErrNoRows):
		return db.Tenant{}, db.User{}, fmt.Errorf("load user: %w", err)
	}

	tenant, err := provisionApprovedTenant(ctx, q, in.OrgName, nil)
	if err != nil {
		return db.Tenant{}, db.User{}, err
	}
	user := existing
	if user.ID == 0 {
		user, err = q.CreateUser(ctx, db.CreateUserParams{Email: in.Email, PasswordHash: hash, Name: in.OwnerName})
		if err != nil {
			return db.Tenant{}, db.User{}, fmt.Errorf("create user: %w", err)
		}
	}
	if err := q.CreateMembership(ctx, db.CreateMembershipParams{UserID: user.ID, TenantID: tenant.ID, Role: RoleOwner}); err != nil {
		return db.Tenant{}, db.User{}, fmt.Errorf("create membership: %w", err)
	}
	if in.AcceptStoreTerms {
		if err := RecordStoreTerms(ctx, q, tenant.ID, user.ID, in.StoreTermsVersion); err != nil {
			return db.Tenant{}, db.User{}, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return db.Tenant{}, db.User{}, fmt.Errorf("commit: %w", err)
	}
	return tenant, user, nil
}

// lockOpenSetup takes the first-run setup lock for the rest of q's
// transaction and returns ErrSetupDone once the server has an organization.
func lockOpenSetup(ctx context.Context, q db.Querier) error {
	if err := q.LockFirstRunSetup(ctx); err != nil {
		return fmt.Errorf("lock setup: %w", err)
	}
	done, err := q.SetupDone(ctx)
	if err != nil {
		return fmt.Errorf("check setup: %w", err)
	}
	if done {
		return ErrSetupDone
	}
	return nil
}

// withOpenSetup runs fn under the first-run setup lock, only until the server
// is set up (else ErrSetupDone).
func withOpenSetup(ctx context.Context, pool *pgxpool.Pool, fn func() error) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback(ctx)
	if err := lockOpenSetup(ctx, db.New(tx)); err != nil {
		return err
	}
	if err := fn(); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
