// Package embedded provides the read-only Stage 1 pack/market catalogue from the
// committed JSON seed. The seed is the only place the pack numbers live.
package embedded

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"

	"github.com/artemidius/insteadly/internal/core/domain"
)

//go:embed catalogue.json
var seed []byte

// Source implements ports.CatalogueSource.
type Source struct {
	snapshot domain.CatalogueSnapshot
}

// New loads and validates the embedded seed. It fails fast on any contract violation.
func New() (*Source, error) {
	snapshot, err := decode(seed)
	if err != nil {
		return nil, err
	}
	return &Source{snapshot: snapshot}, nil
}

func decode(data []byte) (domain.CatalogueSnapshot, error) {
	var snapshot domain.CatalogueSnapshot
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&snapshot); err != nil {
		return domain.CatalogueSnapshot{}, fmt.Errorf("catalogue seed: decode: %w", err)
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return domain.CatalogueSnapshot{}, fmt.Errorf("catalogue seed: unexpected trailing JSON")
	}
	if err := snapshot.Validate(); err != nil {
		return domain.CatalogueSnapshot{}, err
	}
	return snapshot, nil
}

// Snapshot returns the immutable read-only snapshot.
func (s *Source) Snapshot(_ context.Context) (domain.CatalogueSnapshot, error) {
	return s.snapshot, nil
}
