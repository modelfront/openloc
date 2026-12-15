package mcp

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"openloc/internal/auth"
)

// WireOperators names the platform operators (PLATFORM_ADMIN_EMAILS), who get
// the support tools.
func WireOperators(b Backend, emails []string) {
	if d, ok := b.(*directBackend); ok {
		d.operators = auth.NewEmailSet(emails)
	}
}

func (b *directBackend) IsOperator(ctx context.Context) (bool, error) {
	if len(b.operators) == 0 {
		return false, nil
	}
	claims, ok := auth.ClaimsFromContext(ctx)
	if !ok {
		return false, nil
	}
	user, err := b.q.GetUser(ctx, claims.UserID)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("load user: %w", err)
	}
	return b.operators.Has(user.Email), nil
}
