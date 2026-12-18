package ports

import (
	"context"

	"github.com/artemidius/insteadly/internal/core/domain"
)

// CatalogueSource is the read-only source of pack/market facts. Stage 1 embeds the seed;
// a later stage can swap in a database-backed source without changing pages or contracts.
type CatalogueSource interface {
	Snapshot(ctx context.Context) (domain.CatalogueSnapshot, error)
}
