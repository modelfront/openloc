package aisetup

import (
	"context"
	"errors"
	"fmt"
)

// SourceAdded runs after an engine key is saved or the credit is turned on
// for translation. Engines that wait for a key move to it (KeyAdded), and an
// organization with no AI engine at all gets the setup, so its projects can
// pick AI translation at once. One that has engines keeps what it made. A
// setup that fails stays owed: Sweep makes it.
func (s *Service) SourceAdded(ctx context.Context, tenantID int64) error {
	if err := s.KeyAdded(ctx, tenantID); err != nil {
		return err
	}
	engines, err := s.q.ListAIEngines(ctx, tenantID)
	if err != nil {
		return fmt.Errorf("list AI engines: %w", err)
	}
	if len(engines) == 0 {
		// Marked first: the time may run out while the vendor is asked.
		if err := s.q.MarkAISetupOwed(ctx, tenantID); err != nil {
			return fmt.Errorf("mark the AI setup as owed: %w", err)
		}
		if _, err := s.Ensure(ctx, tenantID); err != nil && !errors.Is(err, ErrNoAI) {
			return err
		}
	}
	if err := s.q.ClearAISetupOwed(ctx, tenantID); err != nil {
		return fmt.Errorf("mark the AI setup as made: %w", err)
	}
	return nil
}
