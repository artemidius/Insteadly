// Package demo is the production-importable Stage 6E demo directory dataset. It is the
// "Demo data only — not a real directory" dataset selected only by demo.mode=mock while
// the shipping catalogue is payment_test. The dataset is in-memory, read-only and never
// imported into the real directory store. The shared synthetic reader and label
// validation keep its search/visibility semantics identical to the test fixture.
//
// Every practice and doctor is labelled synthetic_fixture with IsSynthetic=true, uses a
// reserved dummy phone block (+9990000…, never dialled), a .invalid source URL and a
// fixed demo verification date. Names, addresses and districts are obviously fake.
package demo

import (
	_ "embed"

	"github.com/artemidius/insteadly/internal/adapters/directory/synthetic"
)

//go:embed testdata/directory.json
var raw []byte

// Store is the shared immutable in-memory reader over the embedded demo dataset.
type Store = synthetic.Store

// New decodes the embedded demo dataset and verifies every record is labelled synthetic.
func New() (*Store, error) {
	return synthetic.New(raw)
}
