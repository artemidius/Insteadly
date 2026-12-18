package ports

import (
	"context"

	"github.com/artemidius/insteadly/internal/core/domain"
)

// DirectoryReader is the read side of the directory. The core directory service owns
// market/visibility gates; stores return the raw matching records for the given market.
type DirectoryReader interface {
	Search(ctx context.Context, q domain.DirectoryQuery) (domain.DirectoryPage, error)
	GetPractice(ctx context.Context, id domain.PracticeID) (domain.Practice, error)
	Specialties(ctx context.Context, marketID string) ([]domain.Specialty, error)
}

// DirectoryStore is the reviewed operator import path plus the reader. ImportDirectory
// validates and upserts a batch in one transaction; it never flips a market gate.
type DirectoryStore interface {
	DirectoryReader
	ImportDirectory(ctx context.Context, run domain.DirectoryImportRun, batch domain.DirectoryBatch) error
}
