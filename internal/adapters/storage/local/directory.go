package local

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/artemidius/insteadly/internal/core/directory"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

// Store implements ports.DirectoryStore for development and browser fixtures. The local
// file is never a production system of record; production uses Postgres.
var _ ports.DirectoryStore = (*Store)(nil)

type directoryState struct {
	Practices   []domain.Practice           `json:"practices"`
	Doctors     []domain.Doctor             `json:"doctors"`
	Specialties []domain.Specialty          `json:"specialties"`
	Runs        []domain.DirectoryImportRun `json:"runs"`
}

func (s *Store) directoryPath() string { return filepath.Join(s.dir, "directory", "state.json") }

func (s *Store) readDirectoryLocked() (directoryState, error) {
	var state directoryState
	data, err := os.ReadFile(s.directoryPath())
	if errors.Is(err, os.ErrNotExist) {
		return state, nil
	}
	if err != nil {
		return directoryState{}, fmt.Errorf("local directory: read: %w", err)
	}
	if err := json.Unmarshal(data, &state); err != nil {
		return directoryState{}, fmt.Errorf("local directory: decode: %w", err)
	}
	return state, nil
}

func (s *Store) writeDirectoryLocked(state directoryState) error {
	data, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("local directory: encode: %w", err)
	}
	return writeAtomic(s.directoryPath(), 0o600, func(w io.Writer) error {
		_, err := w.Write(data)
		return err
	})
}

// ImportDirectory validates and upserts one reviewed batch atomically. It appends an
// import run and never touches catalogue gates. Synthetic records are rejected by the
// core validator, so this path cannot seed fixture data.
func (s *Store) ImportDirectory(ctx context.Context, run domain.DirectoryImportRun, batch domain.DirectoryBatch) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := directory.ValidateImportRun(run); err != nil {
		return err
	}
	if err := directory.ValidateImportBatch(batch); err != nil {
		return err
	}
	s.directoryMu.Lock()
	defer s.directoryMu.Unlock()
	state, err := s.readDirectoryLocked()
	if err != nil {
		return err
	}
	for _, existing := range state.Runs {
		if existing.ID == run.ID {
			return fmt.Errorf("local directory: import run %s: %w", run.ID, ports.ErrConflict)
		}
	}
	now := time.Now().UTC()
	if run.CompletedAt.IsZero() {
		run.CompletedAt = now
	}
	state.Runs = append(state.Runs, run)

	for _, sp := range batch.Specialties {
		replaced := false
		for i := range state.Specialties {
			if state.Specialties[i].MarketID == sp.MarketID && state.Specialties[i].Code == sp.Code {
				state.Specialties[i] = sp
				replaced = true
				break
			}
		}
		if !replaced {
			state.Specialties = append(state.Specialties, sp)
		}
	}
	for _, p := range batch.Practices {
		p.Doctors = nil
		p.SpecialtyLabels = nil
		p.SupportedCallLanguages = nil
		replaced := false
		for i := range state.Practices {
			if state.Practices[i].ID == p.ID {
				if p.CreatedAt.IsZero() {
					p.CreatedAt = state.Practices[i].CreatedAt
				}
				p.Version = state.Practices[i].Version + 1
				p.UpdatedAt = now
				state.Practices[i] = p
				replaced = true
				break
			}
		}
		if !replaced {
			if p.CreatedAt.IsZero() {
				p.CreatedAt = now
			}
			if p.Version == 0 {
				p.Version = 1
			}
			if p.UpdatedAt.IsZero() {
				p.UpdatedAt = now
			}
			state.Practices = append(state.Practices, p)
		}
	}
	for _, d := range batch.Doctors {
		knownPractice := false
		for _, p := range state.Practices {
			if p.ID == d.PracticeID {
				knownPractice = true
				break
			}
		}
		if !knownPractice {
			return fmt.Errorf("local directory: doctor practice: %w", ports.ErrNotFound)
		}
		replaced := false
		for i := range state.Doctors {
			if state.Doctors[i].ID == d.ID {
				state.Doctors[i] = d
				replaced = true
				break
			}
		}
		if !replaced {
			state.Doctors = append(state.Doctors, d)
		}
	}
	return s.writeDirectoryLocked(state)
}

// Search returns raw matching records for a market. The core service applies visibility
// and the final pagination.
func (s *Store) Search(ctx context.Context, q domain.DirectoryQuery) (domain.DirectoryPage, error) {
	if err := ctx.Err(); err != nil {
		return domain.DirectoryPage{}, err
	}
	s.directoryMu.RLock()
	defer s.directoryMu.RUnlock()
	state, err := s.readDirectoryLocked()
	if err != nil {
		return domain.DirectoryPage{}, err
	}
	labels := make(map[string]string)
	for _, sp := range state.Specialties {
		if sp.MarketID == q.MarketID && sp.Active {
			labels[sp.Code] = sp.Label
		}
	}
	query := strings.ToLower(strings.TrimSpace(q.Query))
	matched := make([]domain.Practice, 0, len(state.Practices))
	for _, p := range state.Practices {
		if p.MarketID != q.MarketID {
			continue
		}
		if q.SpecialtyCode != "" && !containsString(p.SpecialtyCodes, q.SpecialtyCode) {
			continue
		}
		if q.City != "" && !strings.EqualFold(p.Address.City, q.City) {
			continue
		}
		if q.District != "" && !strings.EqualFold(p.Address.District, q.District) {
			continue
		}
		doctors := doctorsFor(state.Doctors, p.ID)
		if query != "" && !matchesDirectory(p, doctors, query, labels) {
			continue
		}
		cp := p
		cp.Doctors = doctors
		cp.SpecialtyLabels = labelsForCodes(p.SpecialtyCodes, labels)
		matched = append(matched, cp)
	}
	sort.Slice(matched, func(i, j int) bool {
		ni, nj := strings.ToLower(matched[i].Name), strings.ToLower(matched[j].Name)
		if ni != nj {
			return ni < nj
		}
		return matched[i].ID < matched[j].ID
	})
	limit := q.Limit
	if limit <= 0 {
		limit = 20
	}
	if limit > 50 {
		limit = 50
	}
	if q.Cursor != "" {
		name, id, ok := domain.DecodeDirectoryCursor(q.Cursor)
		if ok {
			filtered := matched[:0]
			for _, p := range matched {
				n := strings.ToLower(p.Name)
				if n > name || (n == name && p.ID > id) {
					filtered = append(filtered, p)
				}
			}
			matched = filtered
		}
	}
	page := domain.DirectoryPage{Practices: matched, Specialties: specialtiesFor(state.Specialties, q.MarketID)}
	if len(matched) > limit {
		page.Practices = matched[:limit]
		last := page.Practices[len(page.Practices)-1]
		page.NextCursor = domain.EncodeDirectoryCursor(last.Name, last.ID)
	}
	return page, nil
}

// GetPractice returns one stored practice with its doctors.
func (s *Store) GetPractice(ctx context.Context, id domain.PracticeID) (domain.Practice, error) {
	if err := ctx.Err(); err != nil {
		return domain.Practice{}, err
	}
	s.directoryMu.RLock()
	defer s.directoryMu.RUnlock()
	state, err := s.readDirectoryLocked()
	if err != nil {
		return domain.Practice{}, err
	}
	for _, p := range state.Practices {
		if p.ID == id {
			cp := p
			cp.Doctors = doctorsFor(state.Doctors, p.ID)
			return cp, nil
		}
	}
	return domain.Practice{}, fmt.Errorf("local directory: practice %s: %w", id, ports.ErrNotFound)
}

// Specialties returns the raw taxonomy for a market.
func (s *Store) Specialties(ctx context.Context, marketID string) ([]domain.Specialty, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.directoryMu.RLock()
	defer s.directoryMu.RUnlock()
	state, err := s.readDirectoryLocked()
	if err != nil {
		return nil, err
	}
	return specialtiesFor(state.Specialties, marketID), nil
}

func (s *Store) getPracticeLocked(id domain.PracticeID) (domain.Practice, error) {
	state, err := s.readDirectoryLocked()
	if err != nil {
		return domain.Practice{}, err
	}
	for _, p := range state.Practices {
		if p.ID == id {
			cp := p
			cp.Doctors = doctorsFor(state.Doctors, p.ID)
			return cp, nil
		}
	}
	return domain.Practice{}, fmt.Errorf("local directory: practice %s: %w", id, ports.ErrNotFound)
}

func doctorsFor(doctors []domain.Doctor, id domain.PracticeID) []domain.Doctor {
	out := make([]domain.Doctor, 0)
	for _, d := range doctors {
		if d.PracticeID == id {
			out = append(out, d)
		}
	}
	return out
}

func specialtiesFor(specialties []domain.Specialty, marketID string) []domain.Specialty {
	out := make([]domain.Specialty, 0)
	for _, sp := range specialties {
		if sp.MarketID == marketID {
			out = append(out, sp)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Code < out[j].Code })
	return out
}

func labelsForCodes(codes []string, labels map[string]string) []string {
	out := make([]string, 0, len(codes))
	for _, code := range codes {
		if label, ok := labels[code]; ok && label != "" {
			out = append(out, label)
		}
	}
	return out
}

func matchesDirectory(p domain.Practice, doctors []domain.Doctor, query string, labels map[string]string) bool {
	if strings.Contains(strings.ToLower(p.Name), query) ||
		strings.Contains(strings.ToLower(p.Address.City), query) ||
		strings.Contains(strings.ToLower(p.Address.District), query) {
		return true
	}
	for _, label := range labelsForCodes(p.SpecialtyCodes, labels) {
		if strings.Contains(strings.ToLower(label), query) {
			return true
		}
	}
	for _, d := range doctors {
		if strings.Contains(strings.ToLower(d.DisplayName), query) {
			return true
		}
	}
	return false
}

func containsString(values []string, want string) bool {
	for _, v := range values {
		if v == want {
			return true
		}
	}
	return false
}
