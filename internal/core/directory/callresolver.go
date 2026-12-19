package directory

import (
	"context"
	"sort"
	"strings"

	"github.com/artemidius/insteadly/internal/core/catalogue"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

// ResolveCallCandidates returns visible, verified practices for an any-suitable
// request under the visibility rule and market/call-language gates. It is deliberately
// deterministic and never claims real-time availability.
func (s *Service) ResolveCallCandidates(ctx context.Context, target domain.CallCardTarget, marketID, callLanguage string,
	excluded []domain.PracticeID, limit int) ([]domain.Practice, error) {
	if limit <= 0 || s == nil || s.Catalogue == nil || s.Reader == nil {
		return nil, ports.ErrDirectoryUnavailable
	}
	snapshot, err := s.Catalogue.Snapshot(ctx)
	if err != nil {
		return nil, ports.ErrDirectoryUnavailable
	}
	if err := snapshot.Validate(); err != nil {
		return nil, ports.ErrDirectoryUnavailable
	}
	var market *domain.Market
	for i := range snapshot.Markets {
		if snapshot.Markets[i].ID == marketID {
			market = &snapshot.Markets[i]
			break
		}
	}
	if market == nil || !market.Enabled || !market.Gates.All() || !containsFold(market.CallLanguages, callLanguage) {
		return nil, catalogue.ErrMarketUnavailable
	}
	specialties, err := s.Reader.Specialties(ctx, marketID)
	if err != nil {
		return nil, err
	}
	excludedSet := make(map[domain.PracticeID]bool, len(excluded))
	for _, id := range excluded {
		excludedSet[id] = true
	}
	query := domain.DirectoryQuery{MarketID: marketID, Limit: rawFetchLimit}
	if target.SpecialtyCode != nil {
		query.SpecialtyCode = *target.SpecialtyCode
	}
	raw := make([]domain.Practice, 0, 32)
	cursor := ""
	for page := 0; page < 10000; page++ {
		query.Cursor = cursor
		got, err := s.Reader.Search(ctx, query)
		if err != nil {
			return nil, err
		}
		raw = append(raw, got.Practices...)
		if got.NextCursor == "" || got.NextCursor == cursor {
			break
		}
		cursor = got.NextCursor
	}
	visible := make([]domain.Practice, 0, len(raw))
	for _, p := range raw {
		if !s.Visible(p, *market) || excludedSet[p.ID] {
			continue
		}
		if target.SpecialtyCode != nil && *target.SpecialtyCode != "" && !containsFold(p.SpecialtyCodes, *target.SpecialtyCode) {
			continue
		}
		if !containsFold(p.Languages, callLanguage) {
			continue
		}
		p.Doctors = s.visibleDoctors(p.Doctors)
		p = s.enrich(p, *market, specialties)
		if !containsFold(p.SupportedCallLanguages, callLanguage) {
			continue
		}
		visible = append(visible, p)
	}
	sort.Slice(visible, func(i, j int) bool {
		ni, nj := strings.ToLower(visible[i].Name), strings.ToLower(visible[j].Name)
		if ni != nj {
			return ni < nj
		}
		return visible[i].ID < visible[j].ID
	})
	if len(visible) > limit {
		visible = visible[:limit]
	}
	return visible, nil
}

// ResolveCallPractice re-resolves one visible verified practice for a specific request.
func (s *Service) ResolveCallPractice(ctx context.Context, marketID string, id domain.PracticeID,
	callLanguage string) (domain.Practice, error) {
	if s == nil || s.Catalogue == nil || s.Reader == nil {
		return domain.Practice{}, ports.ErrDirectoryUnavailable
	}
	snapshot, err := s.Catalogue.Snapshot(ctx)
	if err != nil {
		return domain.Practice{}, ports.ErrDirectoryUnavailable
	}
	if err := snapshot.Validate(); err != nil {
		return domain.Practice{}, ports.ErrDirectoryUnavailable
	}
	var market *domain.Market
	for i := range snapshot.Markets {
		if snapshot.Markets[i].ID == marketID {
			market = &snapshot.Markets[i]
			break
		}
	}
	if market == nil || !market.Enabled || !market.Gates.All() || !containsFold(market.CallLanguages, callLanguage) {
		return domain.Practice{}, catalogue.ErrMarketUnavailable
	}
	p, err := s.Reader.GetPractice(ctx, id)
	if err != nil {
		return domain.Practice{}, err
	}
	if !s.Visible(p, *market) || !containsFold(p.Languages, callLanguage) {
		return domain.Practice{}, ports.ErrNotFound
	}
	specialties, err := s.Reader.Specialties(ctx, marketID)
	if err != nil {
		return domain.Practice{}, err
	}
	p.Doctors = s.visibleDoctors(p.Doctors)
	p = s.enrich(p, *market, specialties)
	if !containsFold(p.SupportedCallLanguages, callLanguage) {
		return domain.Practice{}, ports.ErrNotFound
	}
	return p, nil
}

func containsFold(values []string, want string) bool {
	want = strings.ToLower(strings.TrimSpace(want))
	if want == "" {
		return false
	}
	for _, value := range values {
		if strings.ToLower(strings.TrimSpace(value)) == want {
			return true
		}
	}
	return false
}
