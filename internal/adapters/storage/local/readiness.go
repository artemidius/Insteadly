package local

import (
	"context"
	"errors"
	"os"
)

// Ping is the read-only readiness probe used by the loopback /readyz endpoint. It
// checks that the store directory is still reachable and mutates nothing.
func (s *Store) Ping(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, err := os.Stat(s.dir); err != nil {
		return errors.New("local: store directory is unreadable")
	}
	return nil
}
