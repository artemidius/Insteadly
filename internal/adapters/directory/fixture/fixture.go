// Package fixture is the clearly synthetic, test-only directory dataset. It is imported
// only by tests and test-only browser fixture servers. No production configuration can
// select it and internal/app never constructs it. Every record is labelled
// synthetic_fixture with IsSynthetic=true and uses reserved dummy phone numbers and a
// .invalid source URL. No real practice, address, phone, hours or credential data exists.
//
// The dataset-independent reader and label validation live in the shared synthetic
// package so the test fixture and the Stage 6E demo dataset cannot drift.
package fixture

import (
	_ "embed"

	"github.com/artemidius/insteadly/internal/adapters/directory/synthetic"
	"github.com/artemidius/insteadly/internal/core/domain"
)

//go:embed testdata/directory.json
var raw []byte

// Store is the shared immutable in-memory reader over the embedded test fixture.
type Store = synthetic.Store

// New decodes the embedded synthetic fixture and verifies that every record is labelled
// synthetic. A label violation is a fixture bug and fails loudly.
func New() (*Store, error) {
	return synthetic.New(raw)
}

// ValidateSynthetic checks the test-data isolation property of a fixture batch.
func ValidateSynthetic(batch domain.DirectoryBatch) error {
	return synthetic.Validate(batch)
}
