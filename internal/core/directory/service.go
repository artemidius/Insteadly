// Package directory owns directory visibility, market gating and deterministic search.
// The store returns raw records; this package is the only place that decides whether a
// record may appear in a response.
package directory

import (
	"context"
	"errors"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/artemidius/insteadly/internal/core/catalogue"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

// ErrInvalidQuery is returned for invalid search parameters (for example an unknown
// cursor or an out-of-range limit). The HTTP layer maps it to 400.
var ErrInvalidQuery = errors.New("directory: invalid query")

const (
	// DefaultLimit and MaxLimit bound one search page.
	DefaultLimit = 20
	MaxLimit     = 50
	// rawFetchLimit is the largest page the store is asked for. The service pages the
	// final, visibility-filtered result set itself.
	rawFetchLimit = 50
)

var e164Pattern = regexp.MustCompile(`^\+[1-9][0-9]{6,14}$`)

// Service is the directory facade. AllowSynthetic is set only by the dev-only demo
// test fixtures only; production composition never enables it and no other environment
// setting can enable it and the shipping app.New composition leaves it false.
type Service struct {
	Reader         ports.DirectoryReader
	Catalogue      ports.CatalogueSource
	AllowSynthetic bool
	Now            func() time.Time
}

// Search validates the market gate, pages the store, hides invisible records and returns
// a deterministic lexical page. Query text never reaches logs or URLs.
func (s *Service) Search(ctx context.Context, q domain.DirectoryQuery) (domain.DirectoryPage, error) {
	q.MarketID = strings.TrimSpace(q.MarketID)
	q.Query = strings.TrimSpace(q.Query)
	q.SpecialtyCode = strings.TrimSpace(q.SpecialtyCode)
	q.City = strings.TrimSpace(q.City)
	q.District = strings.TrimSpace(q.District)
	if q.MarketID == "" || len(q.Query) > 200 || len(q.SpecialtyCode) > 64 ||
		len(q.City) > 100 || len(q.District) > 100 {
		return domain.DirectoryPage{}, ErrInvalidQuery
	}
	if q.Limit == 0 {
		q.Limit = DefaultLimit
	}
	if q.Limit < 1 || q.Limit > MaxLimit {
		return domain.DirectoryPage{}, ErrInvalidQuery
	}
	cursorName, cursorID, hasCursor := "", domain.PracticeID(""), false
	if q.Cursor != "" {
		name, id, ok := domain.DecodeDirectoryCursor(q.Cursor)
		if !ok {
			return domain.DirectoryPage{}, ErrInvalidQuery
		}
		cursorName, cursorID, hasCursor = name, id, true
	}

	market, specialties, err := s.marketContext(ctx, q.MarketID)
	if err != nil {
		return domain.DirectoryPage{}, err
	}
	if err := s.requireReader(); err != nil {
		return domain.DirectoryPage{}, err
	}

	raw := make([]domain.Practice, 0, 32)
	storeCursor := ""
	for page := 0; page < 10000; page++ {
		got, err := s.Reader.Search(ctx, domain.DirectoryQuery{
			MarketID:      q.MarketID,
			Query:         q.Query,
			SpecialtyCode: q.SpecialtyCode,
			City:          q.City,
			District:      q.District,
			Limit:         rawFetchLimit,
			Cursor:        storeCursor,
		})
		if err != nil {
			return domain.DirectoryPage{}, err
		}
		raw = append(raw, got.Practices...)
		if got.NextCursor == "" || got.NextCursor == storeCursor {
			break
		}
		storeCursor = got.NextCursor
	}

	visible := make([]domain.Practice, 0, len(raw))
	for _, p := range raw {
		if !s.Visible(p, market) {
			continue
		}
		// Doctor records are independently verified rows. Hide invisible doctors from the
		// response and from query matching, so a practice is never surfaced solely because
		// an unverified/stale/synthetic doctor matched the search text.
		p.Doctors = s.visibleDoctors(p.Doctors)
		p = s.enrich(p, market, specialties)
		if !matchesDirectoryQuery(p, q.Query) {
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

	page := domain.DirectoryPage{
		Practices:   []domain.Practice{},
		Specialties: activeSpecialties(specialties),
	}
	remaining := 0
	for _, p := range visible {
		if hasCursor && !afterCursor(p, cursorName, cursorID) {
			continue
		}
		if remaining < q.Limit {
			page.Practices = append(page.Practices, p)
			remaining++
		} else {
			// There is at least one more visible record after this page.
			last := page.Practices[len(page.Practices)-1]
			page.NextCursor = domain.EncodeDirectoryCursor(last.Name, last.ID)
			break
		}
	}
	return page, nil
}

// GetPractice returns one visible practice or ports.ErrNotFound. A disabled market or an
// invisible/unverified record is reported as not found, matching the API contract.
func (s *Service) GetPractice(ctx context.Context, id domain.PracticeID) (domain.Practice, error) {
	if err := s.requireReader(); err != nil {
		return domain.Practice{}, err
	}
	p, err := s.Reader.GetPractice(ctx, id)
	if err != nil {
		return domain.Practice{}, err
	}
	market, specialties, err := s.marketContext(ctx, p.MarketID)
	if err != nil {
		if errors.Is(err, catalogue.ErrMarketUnavailable) {
			return domain.Practice{}, ports.ErrNotFound
		}
		return domain.Practice{}, err
	}
	if !s.Visible(p, market) {
		return domain.Practice{}, ports.ErrNotFound
	}
	p.Doctors = s.visibleDoctors(p.Doctors)
	return s.enrich(p, market, specialties), nil
}

// Specialties returns the raw market taxonomy after the market gate. Callers filter
// Active when they need offered specialties.
func (s *Service) Specialties(ctx context.Context, marketID string) ([]domain.Specialty, error) {
	market, specialties, err := s.marketContext(ctx, strings.TrimSpace(marketID))
	if err != nil {
		return nil, err
	}
	_ = market
	if err := s.requireReader(); err != nil {
		return nil, err
	}
	return specialties, nil
}

func (s *Service) requireReader() error {
	if s == nil || s.Reader == nil || s.Catalogue == nil {
		return ports.ErrDirectoryUnavailable
	}
	return nil
}

// marketContext resolves a known, enabled market whose directory_verified gate is true.
func (s *Service) marketContext(ctx context.Context, marketID string) (domain.Market, []domain.Specialty, error) {
	if s == nil || s.Catalogue == nil || strings.TrimSpace(marketID) == "" {
		return domain.Market{}, nil, catalogue.ErrMarketUnavailable
	}
	snapshot, err := s.Catalogue.Snapshot(ctx)
	if err != nil {
		return domain.Market{}, nil, ports.ErrDirectoryUnavailable
	}
	// The market-specific gate below (Enabled && DirectoryVerified) is the search
	// contract; a full snapshot Validate would reject the arrange overlay's intentionally
	// partial gates (enabled for directory/checkout, not yet call-ready). The source
	// already validates its own underlying snapshot.
	var market *domain.Market
	for i := range snapshot.Markets {
		if snapshot.Markets[i].ID == marketID {
			market = &snapshot.Markets[i]
			break
		}
	}
	if market == nil || !market.Enabled || !market.Gates.DirectoryVerified {
		return domain.Market{}, nil, catalogue.ErrMarketUnavailable
	}
	if err := s.requireReader(); err != nil {
		return domain.Market{}, nil, err
	}
	specialties, err := s.Reader.Specialties(ctx, marketID)
	if err != nil {
		return domain.Market{}, nil, err
	}
	return *market, specialties, nil
}

// visibleDoctors applies the doctor visibility rule to a practice's returned doctor
// list. Doctors are independently verified rows: an unverified, stale, rejected or
// synthetic doctor is hidden unless this is the explicitly synthetic fixture composition.
func (s *Service) visibleDoctors(doctors []domain.Doctor) []domain.Doctor {
	out := make([]domain.Doctor, 0, len(doctors))
	for _, d := range doctors {
		if !s.visibleDoctor(d) {
			continue
		}
		out = append(out, d)
	}
	return out
}

func (s *Service) visibleDoctor(d domain.Doctor) bool {
	switch d.VerificationStatus {
	case domain.VerificationVerified:
		if d.IsSynthetic {
			return false
		}
	case domain.VerificationSyntheticFixture:
		if !s.AllowSynthetic || !d.IsSynthetic {
			return false
		}
	default:
		return false
	}
	if strings.TrimSpace(string(d.ID)) == "" || strings.TrimSpace(d.DisplayName) == "" ||
		len(d.Languages) == 0 || len(d.SpecialtyCodes) == 0 {
		return false
	}
	if strings.TrimSpace(d.Provenance.SourceName) == "" ||
		strings.TrimSpace(d.Provenance.SourceURL) == "" ||
		strings.TrimSpace(d.Provenance.SourceLicense) == "" ||
		d.Provenance.LastVerifiedAt.IsZero() {
		return false
	}
	return true
}

// matchesDirectoryQuery mirrors the store match after visibility filtering: practice
// name/city/district, active specialty labels and only visible doctor display names.
func matchesDirectoryQuery(p domain.Practice, query string) bool {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return true
	}
	if strings.Contains(strings.ToLower(p.Name), q) ||
		strings.Contains(strings.ToLower(p.Address.City), q) ||
		strings.Contains(strings.ToLower(p.Address.District), q) {
		return true
	}
	for _, label := range p.SpecialtyLabels {
		if strings.Contains(strings.ToLower(label), q) {
			return true
		}
	}
	for _, d := range p.Doctors {
		if strings.Contains(strings.ToLower(d.DisplayName), q) {
			return true
		}
	}
	return false
}

// Visible is the single production visibility rule: verified, non-synthetic, complete
// provenance and hours, in the requested market. AllowSynthetic admits only the clearly
// labelled synthetic_fixture records and only in test composition.
func (s *Service) Visible(p domain.Practice, market domain.Market) bool {
	if p.MarketID != market.ID {
		return false
	}
	switch p.VerificationStatus {
	case domain.VerificationVerified:
		if p.IsSynthetic {
			return false
		}
	case domain.VerificationSyntheticFixture:
		if !s.AllowSynthetic || !p.IsSynthetic {
			return false
		}
	default:
		return false
	}
	if strings.TrimSpace(p.Name) == "" || strings.TrimSpace(p.PhoneE164) == "" ||
		!e164Pattern.MatchString(p.PhoneE164) {
		return false
	}
	if strings.TrimSpace(p.Address.Line1) == "" || strings.TrimSpace(p.Address.PostalCode) == "" ||
		strings.TrimSpace(p.Address.City) == "" || strings.TrimSpace(p.Address.CountryCode) == "" {
		return false
	}
	if strings.TrimSpace(p.Provenance.SourceName) == "" ||
		strings.TrimSpace(p.Provenance.SourceURL) == "" ||
		strings.TrimSpace(p.Provenance.SourceLicense) == "" ||
		p.Provenance.LastVerifiedAt.IsZero() {
		return false
	}
	if err := domain.ValidateOpeningHours(p.OpeningHours); err != nil {
		return false
	}
	if len(p.Languages) == 0 || len(p.SpecialtyCodes) == 0 {
		return false
	}
	return true
}

func (s *Service) enrich(p domain.Practice, market domain.Market, specialties []domain.Specialty) domain.Practice {
	p.SupportedCallLanguages = intersectCallLanguages(p.Languages, market.CallLanguages)
	labels := make(map[string]string, len(specialties))
	for _, sp := range specialties {
		if sp.Active && sp.MarketID == market.ID {
			labels[sp.Code] = sp.Label
		}
	}
	p.SpecialtyLabels = make([]string, 0, len(p.SpecialtyCodes))
	for _, code := range p.SpecialtyCodes {
		if label, ok := labels[code]; ok && label != "" {
			p.SpecialtyLabels = append(p.SpecialtyLabels, label)
		}
	}
	return p
}

func intersectCallLanguages(practice, market []string) []string {
	allowed := make(map[string]bool, len(market))
	for _, lang := range market {
		allowed[strings.ToLower(strings.TrimSpace(lang))] = true
	}
	out := make([]string, 0, len(practice))
	seen := map[string]bool{}
	for _, lang := range practice {
		key := strings.ToLower(strings.TrimSpace(lang))
		if key == "" || !allowed[key] || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, key)
	}
	return out
}

func activeSpecialties(specialties []domain.Specialty) []domain.Specialty {
	out := make([]domain.Specialty, 0, len(specialties))
	for _, sp := range specialties {
		if sp.Active {
			out = append(out, sp)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Code < out[j].Code })
	return out
}

func afterCursor(p domain.Practice, name string, id domain.PracticeID) bool {
	n := strings.ToLower(p.Name)
	if n != name {
		return n > name
	}
	return p.ID > id
}
