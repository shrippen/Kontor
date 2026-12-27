package history

import (
	"context"

	"kontor/internal/services/change"
)

// Count is the job that looks into the trashes.
func (s *Service) Count(ctx context.Context) error { return s.count(ctx) }

// FakeDisk has every trash seem to lie on this device.
func (s *Service) FakeDisk(device uint64) {
	s.seen.disk = func(*change.Service) uint64 { return device }
}
