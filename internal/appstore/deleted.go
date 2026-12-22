package appstore

import (
	"context"
	"fmt"
	"slices"
	"strconv"

	"openloc/pkg/storeapi"
)

// deletedPerCall is how many deleted organizations one call tells the Store:
// each call is saved on its own, so a first long list is not lost whole.
const deletedPerCall = 100

// reportDeleted tells the Store which of records, the organizations it has a
// record of on this server, are deleted here. Every sync does it, so the
// Store also learns of a delete whose own sync failed, or from before it
// asked.
func (s *Service) reportDeleted(ctx context.Context, c creds, records []string) error {
	ids := make([]int64, 0, len(records))
	for _, r := range records {
		// A number that is none of ours names no organization here to check.
		if id, err := strconv.ParseInt(r, 10, 64); err == nil {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	gone, err := s.q.ListDeletedOrganizations(ctx, ids)
	if err != nil {
		return fmt.Errorf("list deleted organizations: %w", err)
	}
	for part := range slices.Chunk(gone, deletedPerCall) {
		req := storeapi.OrganizationsDeletedRequest{InstanceID: c.id, Secret: c.secret, Organizations: make([]string, len(part))}
		for i, id := range part {
			req.Organizations[i] = strconv.FormatInt(id, 10)
		}
		if err := s.client.OrganizationsDeleted(ctx, req); err != nil {
			return err
		}
	}
	return nil
}
