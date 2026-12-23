package auth

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"openloc/internal/config"
	"openloc/internal/httputil"
	"openloc/internal/logging"
	"openloc/internal/ptr"
)

// OrgFinder knows which other hosted servers have an organization of an email
// domain, by host: the Store on a server we share.
type OrgFinder interface {
	FindOrganization(ctx context.Context, emailDomain string) (hosts []string, err error)
}

// SetOrgFinder lets a person who came to the wrong region find their
// organization.
func (h *Handler) SetOrgFinder(f OrgFinder) { h.orgFinder = f }

// findOrgTimeout bounds the question to the Store: a person waits for it on a
// page, and creating an organization works without the answer.
const findOrgTimeout = 3 * time.Second

// otherRegion is the hosted instance that has the organization of the email's
// domain while this one has no active one; nil when there is none. Only an
// instance this server links to (HOSTING_OTHER_INSTANCES) counts.
func (h *Handler) otherRegion(ctx context.Context, email string) (*config.HostingInstance, error) {
	domain := EmailDomain(email)
	if h.orgFinder == nil || len(h.hostingOthers) == 0 || domain == "" || IsFreeEmailDomain(domain) {
		return nil, nil
	}
	block, err := h.signupBlock(ctx, domain)
	if err != nil {
		return nil, fmt.Errorf("check the domain's organization here: %w", err)
	}
	if block == signupDomainTaken {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, findOrgTimeout)
	defer cancel()
	hosts, err := h.orgFinder.FindOrganization(ctx, domain)
	if err != nil {
		return nil, fmt.Errorf("ask where the domain's organization is: %w", err)
	}
	for _, other := range h.hostingOthers {
		u, err := url.Parse(other.URL)
		if err != nil {
			continue
		}
		for _, host := range hosts {
			if strings.EqualFold(u.Host, host) {
				return &other, nil
			}
		}
	}
	return nil, nil
}

// HandleOtherRegion is GET /api/auth/other-region: the hosted instance where
// the signed-in person's email domain has its organization, null when it is
// here or nowhere. An identity route for anyone signed in; it says nothing
// about any other domain. Signed in to an organization that does not own the
// email's domain, or as an operator, the answer is null: the organization
// elsewhere is not this one's.
func (h *Handler) HandleOtherRegion(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if claims, _ := ClaimsFromContext(ctx); claims != nil && claims.Impersonated {
		httputil.Data(w, map[string]any{"instance": nil})
		return
	}
	user, err := h.queries.GetUser(ctx, UserIDFromContext(ctx))
	if err != nil {
		httputil.DBError(w, err, "user")
		return
	}
	if tenantID := TenantIDFromContext(ctx); tenantID != 0 {
		tenant, err := h.queries.GetTenant(ctx, tenantID)
		if err != nil {
			httputil.DBError(w, err, "organization")
			return
		}
		if ptr.Deref(tenant.Domain) != EmailDomain(user.Email) {
			httputil.Data(w, map[string]any{"instance": nil})
			return
		}
	}
	other, err := h.otherRegion(ctx, user.Email)
	if err != nil {
		logging.Warn(ctx, err, "other region check failed", "auth-other-region-check-failed")
		httputil.ErrorCode(w, http.StatusServiceUnavailable, "other_region_unknown", "We could not check the other regions. Try again in a minute.")
		return
	}
	httputil.Data(w, map[string]any{"instance": other})
}
