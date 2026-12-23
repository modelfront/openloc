package appstore

import (
	"context"

	"openloc/pkg/storeapi"
)

// FindOrganization names the hosts of the other servers we share that have an
// organization of the email domain, by the Store's records. Only a server the
// Store shares asks; any other finds nothing.
func (s *Service) FindOrganization(ctx context.Context, emailDomain string) ([]string, error) {
	if !validEmailDomain(emailDomain) {
		return nil, nil
	}
	if shared, err := s.SharedNow(ctx); err != nil || !shared {
		return nil, err
	}
	c, err := s.credentials(ctx)
	if err != nil {
		return nil, err
	}
	found, err := s.client.FindOrganization(ctx, storeapi.FindOrganizationRequest{InstanceID: c.id, Secret: c.secret, EmailDomain: emailDomain})
	return found.ServerHosts, err
}
