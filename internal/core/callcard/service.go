// Package callcard owns call-card validation, drafts, revisions, legal/phone
// revalidation and the explicit confirmation transaction. Confirmation creates only an
// unscheduled CallRequest; it never touches an Order, credit, schedule, call or
// appointment.
package callcard

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/artemidius/insteadly/internal/core/catalogue"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

// Directory is the server-resolved directory lookup the card validator needs. The
// directory service owns visibility and market gates; this package never reads a store.
type Directory interface {
	GetPractice(ctx context.Context, id domain.PracticeID) (domain.Practice, error)
	Specialties(ctx context.Context, marketID string) ([]domain.Specialty, error)
}

// Service is the call-card use-case layer.
type Service struct {
	Store           ports.CallCardStore
	Directory       Directory
	Catalogue       ports.CatalogueSource
	Legal           ports.CallConsentSource
	MaxCreditSpend  int
	ReviewedLocales []string
	Now             func() time.Time
}

// LegalRequirements is the call-consent readiness projection. It contains no legal text.
type LegalRequirements struct {
	Ready    bool                          `json:"ready"`
	Required []domain.LegalDocumentVersion `json:"required"`
}

// Requirements is the call-card requirements response.
type Requirements struct {
	Legal             LegalRequirements `json:"legal"`
	MaxCreditSpendCap int               `json:"max_credit_spend_cap"`
	Locales           []string          `json:"locales"`
}

// Requirements reports the reviewed locale set, the spend cap and whether the separate
// call-consent scope is ready. An unavailable shipping scope is ready:false with an
// empty required list, never invented documents.
func (s *Service) Requirements(ctx context.Context, locale string) (Requirements, error) {
	if locale == "" {
		locale = s.locales()[0]
	}
	if !s.localeReviewed(locale) {
		return Requirements{}, fieldError("locale")
	}
	req := Requirements{
		Legal:             LegalRequirements{Ready: false, Required: []domain.LegalDocumentVersion{}},
		MaxCreditSpendCap: s.creditCap(),
		Locales:           s.locales(),
	}
	docs, err := s.callConsentDocuments(ctx, locale)
	if err == nil && len(docs) > 0 {
		req.Legal = LegalRequirements{Ready: true, Required: docs}
	}
	return req, nil
}

// Create validates and stores a new draft owned by userID. Server-owned fields are
// always assigned here, never accepted from the input.
func (s *Service) Create(ctx context.Context, userID domain.UserID, input domain.CallCard) (domain.CallCard, error) {
	now := s.now()
	card := input
	card.ID = domain.NewCallCardID()
	card.UserID = userID
	card.Status = domain.CallCardDraft
	card.Revision = 1
	card.AuthorizationAttested = false
	card.ConsentSnapshot = nil
	card.ConfirmedAt = nil
	card.CreatedAt = now
	card.UpdatedAt = now
	if err := s.validateComplete(ctx, card); err != nil {
		return domain.CallCard{}, err
	}
	return s.Store.CreateCallCard(ctx, card)
}

// Get returns one owner card. Cross-user cards are ports.ErrNotFound.
func (s *Service) Get(ctx context.Context, userID domain.UserID, id domain.CallCardID) (domain.CallCard, error) {
	return s.Store.GetCallCard(ctx, userID, id)
}

// List returns the owner's cards newest first.
func (s *Service) List(ctx context.Context, userID domain.UserID) ([]domain.CallCard, error) {
	return s.Store.ListCallCards(ctx, userID)
}

// Update replaces the editable fields of a draft at expectedRevision. Confirmed cards
// are immutable; a revision mismatch is ErrCardChanged.
func (s *Service) Update(ctx context.Context, userID domain.UserID, id domain.CallCardID, expectedRevision int, input domain.CallCard) (domain.CallCard, error) {
	current, err := s.Store.GetCallCard(ctx, userID, id)
	if err != nil {
		return domain.CallCard{}, err
	}
	if current.Status == domain.CallCardConfirmed {
		return domain.CallCard{}, ports.ErrCardConfirmed
	}
	if current.Revision != expectedRevision {
		return domain.CallCard{}, ports.ErrCardChanged
	}
	candidate := current
	candidate.MarketID = input.MarketID
	candidate.Locale = input.Locale
	candidate.Target = input.Target
	candidate.Requester = input.Requester
	candidate.Patient = input.Patient
	candidate.Reason = input.Reason
	candidate.Preferences = input.Preferences
	if err := s.validateComplete(ctx, candidate); err != nil {
		return domain.CallCard{}, err
	}
	now := s.now()
	updated, err := s.Store.UpdateCallCard(ctx, userID, id, expectedRevision, func(stored *domain.CallCard) error {
		if stored.Status == domain.CallCardConfirmed {
			return ports.ErrCardConfirmed
		}
		if stored.Revision != expectedRevision {
			return ports.ErrCardChanged
		}
		copyEditable(stored, candidate)
		stored.Status = domain.CallCardDraft
		stored.Revision = expectedRevision + 1
		stored.AuthorizationAttested = false
		stored.ConsentSnapshot = nil
		stored.ConfirmedAt = nil
		stored.UpdatedAt = now
		return nil
	})
	if err != nil {
		return domain.CallCard{}, err
	}
	return updated, nil
}

// Confirm is the separate explicit action on the stored card revision. It revalidates
// the stored card, requires explicit review/authorization and current consent document
// ids/versions, and then atomically creates the request/candidate/consent snapshot. It
// is idempotent: a confirmed card returns its existing request.
func (s *Service) Confirm(ctx context.Context, userID domain.UserID, id domain.CallCardID, expectedRevision int, reviewed, authorized bool, accepted []domain.LegalAcceptance, now time.Time) (domain.CallRequest, domain.CallCard, error) {
	if now.IsZero() {
		now = s.now()
	}
	// Load the owner-scoped card first: an unknown or cross-user card is always 404,
	// even when the review/authorization flags are false. Only a card the caller owns can
	// reach the consent gate.
	card, err := s.Store.GetCallCard(ctx, userID, id)
	if err != nil {
		return domain.CallRequest{}, domain.CallCard{}, err
	}
	if !reviewed || !authorized {
		return domain.CallRequest{}, domain.CallCard{}, ports.ErrConsentRequired
	}
	if card.Revision != expectedRevision {
		return domain.CallRequest{}, domain.CallCard{}, ports.ErrCardChanged
	}
	// Resolve the reviewed practice snapshot outside the store transaction. The store
	// persists this immutable snapshot atomically with the request; it never needs its
	// own directory lookup (the service already owns directory visibility).
	var practiceSnapshot *domain.Practice
	if card.Status != domain.CallCardConfirmed && card.Target.Mode == domain.TargetSpecificPractice && card.Target.PracticeID != nil {
		p, err := s.Directory.GetPractice(ctx, *card.Target.PracticeID)
		if err != nil || p.MarketID != card.MarketID {
			return domain.CallRequest{}, domain.CallCard{}, ports.ErrCardChanged
		}
		practiceSnapshot = &p
	}
	makeRequest := func(c domain.CallCard) (domain.CallRequest, error) {
		req := domain.CallRequest{
			ID:                  domain.NewCallRequestID(),
			UserID:              userID,
			CardID:              c.ID,
			MarketID:            c.MarketID,
			Target:              c.Target,
			CallLanguage:        c.Preferences.CallLanguage,
			ExcludedPracticeIDs: append([]domain.PracticeID(nil), c.Preferences.ExcludedPracticeIDs...),
			Status:              "confirmed",
			ConfirmedAt:         now,
			CreatedAt:           now,
			UpdatedAt:           now,
		}
		if practiceSnapshot != nil && c.Target.Mode == domain.TargetSpecificPractice &&
			c.Target.PracticeID != nil && *c.Target.PracticeID == practiceSnapshot.ID {
			req.Candidates = []domain.CallRequestCandidate{{
				ID:               domain.NewCallRequestCandidateID(),
				RequestID:        req.ID,
				PracticeID:       practiceSnapshot.ID,
				PracticeSnapshot: *practiceSnapshot,
				Status:           "selected",
				CreatedAt:        now,
			}}
		}
		return req, nil
	}
	if card.Status == domain.CallCardConfirmed {
		// The service cannot safely re-resolve a confirmed target; the store returns the
		// existing request without invoking makeRequest.
		practiceSnapshot = nil
		var noRequest = func(domain.CallCard) (domain.CallRequest, error) {
			return domain.CallRequest{}, ports.ErrCardChanged
		}
		return s.Store.ConfirmCallCard(ctx, userID, id, expectedRevision, nil, now, now, noRequest)
	}
	if !s.localeReviewed(card.Locale) {
		return domain.CallRequest{}, domain.CallCard{}, &FieldError{Field: "locale"}
	}
	docs, err := s.callConsentDocuments(ctx, card.Locale)
	if err != nil || len(docs) == 0 {
		return domain.CallRequest{}, domain.CallCard{}, ports.ErrLegalUnavailable
	}
	if err := s.validateComplete(ctx, card); err != nil {
		// The stored target/market/language is no longer valid. Nothing is consumed.
		return domain.CallRequest{}, domain.CallCard{}, ports.ErrCardChanged
	}
	acceptances, ok := acceptCurrentConsents(docs, accepted, card.Locale, now)
	if !ok {
		return domain.CallRequest{}, domain.CallCard{}, ports.ErrConsentRequired
	}
	return s.Store.ConfirmCallCard(ctx, userID, id, expectedRevision, acceptances, now, now, makeRequest)
}

// GetRequest returns one owner request (with candidates) or ports.ErrNotFound.
func (s *Service) GetRequest(ctx context.Context, userID domain.UserID, id domain.CallRequestID) (domain.CallRequest, error) {
	return s.Store.GetCallRequest(ctx, userID, id)
}

// ListRequests returns the owner's confirmed requests newest first.
func (s *Service) ListRequests(ctx context.Context, userID domain.UserID) ([]domain.CallRequest, error) {
	return s.Store.ListCallRequests(ctx, userID)
}

// ValidateAssistantDraft is the shared server validator for the assistant input draft.
// It accepts a partial form but rejects unknown formats and server-owned values.
func (s *Service) ValidateAssistantDraft(ctx context.Context, draft domain.CallCard, marketID, locale string) error {
	if !s.localeReviewed(locale) || (draft.Locale != "" && draft.Locale != locale) {
		return fieldError("locale")
	}
	if draft.MarketID != "" && draft.MarketID != marketID {
		return fieldError("market_id")
	}
	if hasServerFields(draft) {
		return fieldError("draft")
	}
	draft.MarketID = marketID
	draft.Locale = locale
	c, err := s.resolve(ctx, draft)
	if err != nil {
		return err
	}
	return ValidatePartialCard(draft, c)
}

// ValidateAssistantProposal validates untrusted assistant output: no server fields, no
// practice ids, no specific-practice selection, and only allowlisted specialty codes.
func (s *Service) ValidateAssistantProposal(ctx context.Context, proposal domain.CallCard, marketID, locale string, allowedSpecialties []string) error {
	if err := ValidateProposalFields(proposal); err != nil {
		return err
	}
	if !s.localeReviewed(locale) || (proposal.Locale != "" && proposal.Locale != locale) {
		return fieldError("locale")
	}
	if proposal.MarketID != "" && proposal.MarketID != marketID {
		return fieldError("market_id")
	}
	proposal.MarketID = marketID
	proposal.Locale = locale
	if proposal.Target.Mode == "" {
		proposal.Target.Mode = domain.TargetAnySuitable
	}
	if proposal.Target.SpecialtyCode != nil && *proposal.Target.SpecialtyCode != "" {
		if !contains(allowedSpecialties, *proposal.Target.SpecialtyCode) {
			return fieldError("target.specialty_code")
		}
	}
	if proposal.Target.MaxCreditSpend == 0 {
		proposal.Target.MaxCreditSpend = 1
	}
	c, err := s.resolve(ctx, proposal)
	if err != nil {
		return err
	}
	return ValidatePartialCard(proposal, c)
}

// AllowedSpecialties returns the active market specialty codes.
func (s *Service) AllowedSpecialties(ctx context.Context, marketID string) ([]string, error) {
	market, err := s.market(ctx, marketID)
	if err != nil {
		return nil, err
	}
	specialties, err := s.Directory.Specialties(ctx, market.ID)
	if err != nil {
		return nil, err
	}
	codes := make([]string, 0, len(specialties))
	for _, sp := range specialties {
		if sp.Active && sp.MarketID == market.ID {
			codes = append(codes, sp.Code)
		}
	}
	return codes, nil
}

func (s *Service) validateComplete(ctx context.Context, card domain.CallCard) error {
	if !s.localeReviewed(card.Locale) {
		return fieldError("locale")
	}
	c, err := s.resolve(ctx, card)
	if err != nil {
		return err
	}
	return ValidateCard(card, c)
}

func (s *Service) resolve(ctx context.Context, card domain.CallCard) (Constraints, error) {
	market, err := s.market(ctx, card.MarketID)
	if err != nil {
		if errors.Is(err, catalogue.ErrMarketUnavailable) {
			return Constraints{}, fieldError("market_id")
		}
		return Constraints{}, err
	}
	if s.Directory == nil {
		return Constraints{}, fieldError("market_id")
	}
	specialties, err := s.Directory.Specialties(ctx, market.ID)
	if err != nil {
		if errors.Is(err, catalogue.ErrMarketUnavailable) || errors.Is(err, ports.ErrNotFound) {
			return Constraints{}, fieldError("market_id")
		}
		return Constraints{}, err
	}
	c := Constraints{Market: market, Specialties: specialties, MaxCreditSpend: s.creditCap(), Now: s.now()}
	if card.Target.Mode == domain.TargetSpecificPractice && card.Target.PracticeID != nil && *card.Target.PracticeID != "" {
		p, err := s.Directory.GetPractice(ctx, *card.Target.PracticeID)
		if err != nil {
			if errors.Is(err, ports.ErrNotFound) {
				return Constraints{}, fieldError("target.practice_id")
			}
			return Constraints{}, err
		}
		if p.MarketID != market.ID {
			return Constraints{}, fieldError("target.practice_id")
		}
		c.Practice = &p
	}
	return c, nil
}

func (s *Service) market(ctx context.Context, marketID string) (domain.Market, error) {
	if s == nil || s.Catalogue == nil || strings.TrimSpace(marketID) == "" {
		return domain.Market{}, catalogue.ErrMarketUnavailable
	}
	snapshot, err := s.Catalogue.Snapshot(ctx)
	if err != nil {
		return domain.Market{}, catalogue.ErrMarketUnavailable
	}
	// Enabled && DirectoryVerified below is the arrangement contract; the arrange overlay
	// intentionally leaves call-engine gates false, which a full snapshot Validate rejects.
	for _, m := range snapshot.Markets {
		if m.ID == marketID {
			if !m.Enabled || !m.Gates.DirectoryVerified {
				return domain.Market{}, catalogue.ErrMarketUnavailable
			}
			return m, nil
		}
	}
	return domain.Market{}, catalogue.ErrMarketUnavailable
}

// callConsentDocuments loads the separate call-consent scope fail-closed. Any missing,
// malformed, empty or unreviewed document fails the whole set.
func (s *Service) callConsentDocuments(ctx context.Context, locale string) ([]domain.LegalDocumentVersion, error) {
	if s.Legal == nil {
		return nil, ports.ErrLegalUnavailable
	}
	docs, err := s.Legal.RequiredCallConsentDocuments(ctx, locale)
	if err != nil {
		return nil, ports.ErrLegalUnavailable
	}
	if len(docs) == 0 {
		return nil, ports.ErrLegalUnavailable
	}
	out := make([]domain.LegalDocumentVersion, 0, len(docs))
	seen := map[string]bool{}
	for _, doc := range docs {
		if strings.TrimSpace(doc.ID) == "" || strings.TrimSpace(doc.Version) == "" ||
			strings.TrimSpace(doc.EffectiveDate) == "" || strings.TrimSpace(doc.Title) == "" ||
			strings.TrimSpace(doc.Path) == "" {
			return nil, ports.ErrLegalUnavailable
		}
		key := doc.ID + "\x00" + doc.Version
		if seen[key] {
			return nil, ports.ErrLegalUnavailable
		}
		seen[key] = true
		out = append(out, doc)
	}
	return out, nil
}

func acceptCurrentConsents(docs []domain.LegalDocumentVersion, accepted []domain.LegalAcceptance, locale string, now time.Time) ([]domain.LegalAcceptance, bool) {
	if len(accepted) != len(docs) {
		return nil, false
	}
	current := make(map[string]string, len(docs))
	for _, doc := range docs {
		current[doc.ID] = doc.Version
	}
	seen := make(map[string]bool, len(docs))
	out := make([]domain.LegalAcceptance, 0, len(docs))
	for _, doc := range docs {
		found := false
		for _, a := range accepted {
			if a.DocumentID == doc.ID && a.Version == doc.Version {
				found = true
				break
			}
		}
		if !found || seen[doc.ID] {
			return nil, false
		}
		seen[doc.ID] = true
		out = append(out, domain.LegalAcceptance{
			DocumentID:    doc.ID,
			Version:       doc.Version,
			EffectiveDate: doc.EffectiveDate,
			Locale:        locale,
			AcceptedAt:    now.UTC(),
		})
	}
	for _, a := range accepted {
		if current[a.DocumentID] != a.Version {
			return nil, false
		}
	}
	return out, true
}

func copyEditable(dst *domain.CallCard, src domain.CallCard) {
	dst.MarketID = src.MarketID
	dst.Locale = src.Locale
	dst.Target = src.Target
	dst.Requester = src.Requester
	dst.Patient = src.Patient
	dst.Reason = src.Reason
	dst.Preferences = src.Preferences
}

func hasServerFields(card domain.CallCard) bool {
	return card.ID != "" || card.UserID != "" || card.Status != "" || card.Revision != 0 ||
		card.AuthorizationAttested || len(card.ConsentSnapshot) > 0 || card.ConfirmedAt != nil ||
		!card.CreatedAt.IsZero() || !card.UpdatedAt.IsZero()
}

func (s *Service) now() time.Time {
	if s != nil && s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func (s *Service) creditCap() int {
	if s != nil && s.MaxCreditSpend > 0 {
		return s.MaxCreditSpend
	}
	return 1
}

func (s *Service) localeReviewed(locale string) bool {
	if strings.TrimSpace(locale) == "" {
		return false
	}
	for _, l := range s.locales() {
		if l == locale {
			return true
		}
	}
	return false
}

func (s *Service) locales() []string {
	if s != nil && len(s.ReviewedLocales) > 0 {
		return append([]string(nil), s.ReviewedLocales...)
	}
	return []string{"en"}
}
