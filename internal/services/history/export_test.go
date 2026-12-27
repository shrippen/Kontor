package history

import "context"

// Count is the job that looks into the trashes.
func (s *Service) Count(ctx context.Context) error { return s.count(ctx) }
