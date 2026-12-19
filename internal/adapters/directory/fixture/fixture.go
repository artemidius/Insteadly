// Package fixture is the clearly synthetic, test-only directory dataset. It is imported
// only by tests and test-only browser fixture servers. No production configuration can
// select it and internal/app never constructs it. Every record is labelled
// synthetic_fixture with IsSynthetic=true and uses reserved dummy phone numbers and a
// .invalid source URL. No real practice, address, phone, hours or credential data exists.
package fixture

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"sort"
	"strings"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

//go:embed testdata/directory.json
var raw []byte

// Store is an immutable in-memory DirectoryReader over the synthetic fixture.
type Store struct {
	batch domain.DirectoryBatch
}

var _ ports.DirectoryReader = (*Store)(nil)

// New decodes the embedded synthetic fixture and verifies that every record is labelled
// synthetic. A label violation is a fixture bug and fails loudly.
func New() (*Store, error) {
	var batch domain.DirectoryBatch
	if err := json.Unmarshal(raw, &batch); err != nil {
		return nil, err
	}
	if err := ValidateSynthetic(batch); err != nil {
		return nil, err
	}
	return &Store{batch: batch}, nil
}

// ValidateSynthetic checks the test-data isolation property: every practice, doctor and
// specialty is explicitly synthetic and no record accidentally claims verified status.
func ValidateSynthetic(batch domain.DirectoryBatch) error {
	for _, p := range batch.Practices {
		if !p.IsSynthetic || p.VerificationStatus != domain.VerificationSyntheticFixture {
			return errors.New("fixture practice must be labelled synthetic_fixture")
		}
	}
	for _, d := range batch.Doctors {
		if !d.IsSynthetic || d.VerificationStatus != domain.VerificationSyntheticFixture {
			return errors.New("fixture doctor must be labelled synthetic_fixture")
		}
	}
	for _, s := range batch.Specialties {
		if strings.TrimSpace(s.MarketID) == "" || strings.TrimSpace(s.Code) == "" {
			return errors.New("fixture specialty must have market and code")
		}
	}
	return nil
}

// Batch returns a deep copy of the fixture for inspection in tests.
func (s *Store) Batch() domain.DirectoryBatch {
	var out domain.DirectoryBatch
	data, _ := json.Marshal(s.batch)
	_ = json.Unmarshal(data, &out)
	return out
}

// Search applies the same filter semantics as the reviewed stores. The core directory
// service owns the market gate and applies the final visibility/pagination pass.
func (s *Store) Search(_ context.Context, q domain.DirectoryQuery) (domain.DirectoryPage, error) {
	labels := make(map[string]string)
	for _, sp := range s.batch.Specialties {
		if sp.MarketID == q.MarketID && sp.Active {
			labels[sp.Code] = sp.Label
		}
	}
	query := strings.ToLower(strings.TrimSpace(q.Query))
	matched := make([]domain.Practice, 0, len(s.batch.Practices))
	for _, p := range s.batch.Practices {
		if p.MarketID != q.MarketID {
			continue
		}
		if q.SpecialtyCode != "" && !contains(p.SpecialtyCodes, q.SpecialtyCode) {
			continue
		}
		if q.City != "" && !strings.EqualFold(p.Address.City, q.City) {
			continue
		}
		if q.District != "" && !strings.EqualFold(p.Address.District, q.District) {
			continue
		}
		if query != "" && !s.matches(p, query, labels) {
			continue
		}
		cp := p
		cp.Doctors = s.doctorsFor(p.ID)
		cp.SpecialtyLabels = labelsFor(p.SpecialtyCodes, labels)
		matched = append(matched, cp)
	}
	sort.Slice(matched, func(i, j int) bool {
		ni, nj := strings.ToLower(matched[i].Name), strings.ToLower(matched[j].Name)
		if ni != nj {
			return ni < nj
		}
		return matched[i].ID < matched[j].ID
	})
	page := domain.DirectoryPage{Practices: matched, Specialties: s.SpecialtiesFor(q.MarketID)}
	if q.Limit > 0 && len(matched) > q.Limit {
		page.Practices = matched[:q.Limit]
		last := page.Practices[len(page.Practices)-1]
		page.NextCursor = domain.EncodeDirectoryCursor(last.Name, last.ID)
	}
	return page, nil
}

// GetPractice returns a fixture practice with its doctors.
func (s *Store) GetPractice(_ context.Context, id domain.PracticeID) (domain.Practice, error) {
	for _, p := range s.batch.Practices {
		if p.ID == id {
			cp := p
			cp.Doctors = s.doctorsFor(p.ID)
			return cp, nil
		}
	}
	return domain.Practice{}, ports.ErrNotFound
}

// Specialties returns the market taxonomy.
func (s *Store) Specialties(_ context.Context, marketID string) ([]domain.Specialty, error) {
	return s.SpecialtiesFor(marketID), nil
}

// SpecialtiesFor is the context-free helper used by tests.
func (s *Store) SpecialtiesFor(marketID string) []domain.Specialty {
	out := make([]domain.Specialty, 0)
	for _, sp := range s.batch.Specialties {
		if sp.MarketID == marketID {
			out = append(out, sp)
		}
	}
	return out
}

func (s *Store) doctorsFor(id domain.PracticeID) []domain.Doctor {
	out := make([]domain.Doctor, 0)
	for _, d := range s.batch.Doctors {
		if d.PracticeID == id {
			out = append(out, d)
		}
	}
	return out
}

func (s *Store) matches(p domain.Practice, query string, labels map[string]string) bool {
	if strings.Contains(strings.ToLower(p.Name), query) ||
		strings.Contains(strings.ToLower(p.Address.City), query) ||
		strings.Contains(strings.ToLower(p.Address.District), query) {
		return true
	}
	for _, label := range labelsFor(p.SpecialtyCodes, labels) {
		if strings.Contains(strings.ToLower(label), query) {
			return true
		}
	}
	for _, d := range s.doctorsFor(p.ID) {
		if strings.Contains(strings.ToLower(d.DisplayName), query) {
			return true
		}
	}
	return false
}

func labelsFor(codes []string, labels map[string]string) []string {
	out := make([]string, 0, len(codes))
	for _, code := range codes {
		if label, ok := labels[code]; ok && label != "" {
			out = append(out, label)
		}
	}
	return out
}

func contains(values []string, want string) bool {
	for _, v := range values {
		if v == want {
			return true
		}
	}
	return false
}
