// Package support owns the Stage 5A audited, least-privilege staff read path and the
// Stage 7E PR2 owner support intake. Staff use the existing Firebase account session
// plus a DB allowlist; message content requires a just-in-time grant for a different
// actor, a scope and a bounded TTL. Owner intake has a bounded optional message and a
// durable receipt; queue metadata and every allowed/denied content read are audited in
// the same service step and fail closed when audit cannot be written. No free-text
// search, bulk export, attachments or money route exists.
package support

import (
	"context"
	"errors"
	"log/slog"
	"regexp"
	"strings"
	"time"

	"github.com/artemidius/insteadly/internal/core/credits"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/metrics"
	"github.com/artemidius/insteadly/internal/core/ports"
)

// HardMaxGrantTTL is the absolute grant TTL ceiling. It is enforced even when the
// configured ceiling is invalid or support is disabled; it is not a legal period.
const HardMaxGrantTTL = 24 * time.Hour

var (
	// ErrDenied is a safe denial; HTTP maps it to not found.
	ErrDenied = errors.New("support: access denied")
	// ErrUnavailable means support is not configured/enabled.
	ErrUnavailable = errors.New("support: unavailable")
)

// Service implements the staff authorization, grant and audited read workflow.
type Service struct {
	Store        ports.SupportStore
	Users        ports.AuthStore
	Calls        ports.CallStore
	Credits      *credits.Service
	Transcript   ports.TranscriptStore
	Now          func() time.Time
	MaxGrantTTL  time.Duration
	Restrictions ports.AccountRestrictionStore
	Metrics      *metrics.Registry
	Log          *slog.Logger
	// Notice is the explicitly versioned customer intake notice artifact. Nil means no
	// customer copy is shown; the code has no default notice text.
	Notice *Notice
}

func (s *Service) now() time.Time {
	if s != nil && s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

// Me is the staff bootstrap summary: role and the caller's own active grants only.
type Me struct {
	Role   string                `json:"role"`
	Grants []domain.SupportGrant `json:"grants"`
}

// Grants returns the caller's own grants (active and expired).
func (s *Service) Grants(ctx context.Context, actorID domain.UserID) ([]domain.SupportGrant, error) {
	if s == nil || s.Store == nil {
		return nil, ErrUnavailable
	}
	op, err := s.requireOperator(ctx, actorID)
	if err != nil {
		return nil, s.operatorReadDenied(ctx, actorID, "support.grants.read", "support", "", err)
	}
	grants, err := s.Store.ListSupportGrantsForOperator(ctx, op.UserID)
	if err != nil {
		return nil, err
	}
	if err := s.appendAudit(ctx, auditEvent{
		ActorID: actorID, Action: "support.grants.read", SubjectType: "support", Outcome: "allowed", ReasonCode: "operator_active",
	}); err != nil {
		return nil, err
	}
	return grants, nil
}

// operatorReadDenied audits an authenticated operator-gate denial for the allowlist
// endpoints. It fails closed if the denial row cannot be written.
func (s *Service) operatorReadDenied(ctx context.Context, actorID domain.UserID, action, subjectType, subjectID string, cause error) error {
	if !errors.Is(cause, ErrDenied) {
		return cause
	}
	reason := "not_staff"
	if op, err := s.Store.GetSupportOperator(ctx, actorID); err == nil && op.Status != domain.SupportStatusActive {
		reason = "operator_revoked"
	}
	if err := s.appendAudit(ctx, auditEvent{
		ActorID: actorID, Action: action, SubjectType: subjectType, SubjectID: subjectID,
		Outcome: "denied", ReasonCode: reason,
	}); err != nil {
		return err
	}
	return cause
}

func (s *Service) requireOperator(ctx context.Context, actorID domain.UserID) (domain.SupportOperator, error) {
	op, err := s.Store.GetSupportOperator(ctx, actorID)
	if err != nil {
		if errors.Is(err, ports.ErrNotFound) {
			return domain.SupportOperator{}, ErrDenied
		}
		return domain.SupportOperator{}, err
	}
	if op.Status != domain.SupportStatusActive {
		return domain.SupportOperator{}, ErrDenied
	}
	return op, nil
}

// Me requires an active allowlisted operator.
func (s *Service) Me(ctx context.Context, actorID domain.UserID) (Me, error) {
	if s == nil || s.Store == nil {
		return Me{}, ErrUnavailable
	}
	op, err := s.requireOperator(ctx, actorID)
	if err != nil {
		return Me{}, s.operatorReadDenied(ctx, actorID, "support.me.read", "support", "", err)
	}
	grants, err := s.Store.ListSupportGrantsForOperator(ctx, op.UserID)
	if err != nil {
		return Me{}, err
	}
	now := s.now()
	active := make([]domain.SupportGrant, 0, len(grants))
	for _, g := range grants {
		if g.RevokedAt == nil && g.ExpiresAt.After(now) {
			active = append(active, g)
		}
	}
	if err := s.appendAudit(ctx, auditEvent{
		ActorID: actorID, Action: "support.me.read", SubjectType: "support", Outcome: "allowed", ReasonCode: "operator_active",
	}); err != nil {
		return Me{}, err
	}
	return Me{Role: op.Role, Grants: active}, nil
}

// CallRequestView is the minimal diagnostic call-request projection. It never includes
// card fields, patient/reason/preferences, practice/doctor names, transcript text or
// notification bodies.
type CallRequestView struct {
	ID                    string         `json:"id"`
	Status                string         `json:"status"`
	Outcome               string         `json:"outcome,omitempty"`
	AbortSource           string         `json:"abort_source,omitempty"`
	ConfirmedAt           *time.Time     `json:"confirmed_at,omitempty"`
	CompletedAt           *time.Time     `json:"completed_at,omitempty"`
	CancelRequestedAt     *time.Time     `json:"cancel_requested_at,omitempty"`
	CancelledAt           *time.Time     `json:"cancelled_at,omitempty"`
	Attempts              []AttemptView  `json:"attempts"`
	CreditsReserved       int            `json:"credits_reserved"`
	CreditsConsumed       int            `json:"credits_consumed"`
	TranscriptSegments    int            `json:"transcript_segments"`
	TranscriptTranslation map[string]int `json:"transcript_translation_states,omitempty"`
}

type AttemptView struct {
	ID          string     `json:"id"`
	Status      string     `json:"status"`
	Outcome     string     `json:"outcome,omitempty"`
	AbortSource string     `json:"abort_source,omitempty"`
	StartedAt   *time.Time `json:"started_at,omitempty"`
	FinishedAt  *time.Time `json:"finished_at,omitempty"`
}

// CallRequestView authorizes metadata (or transcript) scope and audits the allowed read.
func (s *Service) CallRequestView(ctx context.Context, actorID domain.UserID, subjectID string) (CallRequestView, error) {
	action := "support.call_request.read"
	subjectType := domain.SupportSubjectCallRequest
	grant, err := s.authorize(ctx, actorID, subjectType, subjectID, action, []string{domain.SupportScopeMetadata, domain.SupportScopeTranscript})
	if err != nil {
		return CallRequestView{}, err
	}
	owner, err := s.resolveOwner(ctx, actorID, subjectType, subjectID, action, grant)
	if err != nil {
		return CallRequestView{}, err
	}
	req, err := s.Calls.GetCallRequest(ctx, owner, domain.CallRequestID(subjectID))
	if err != nil {
		if errors.Is(err, ports.ErrNotFound) {
			return CallRequestView{}, s.deny(ctx, actorID, grant, action, subjectType, subjectID, "subject_not_found")
		}
		return CallRequestView{}, err
	}
	attempts, err := s.Calls.ListAttemptsByRequest(ctx, owner, domain.CallRequestID(subjectID))
	if err != nil {
		return CallRequestView{}, err
	}
	view := CallRequestView{
		ID: string(req.ID), Status: req.Status,
		ConfirmedAt: timePtr(req.ConfirmedAt), CompletedAt: req.CompletedAt,
		CancelRequestedAt: req.CancelRequestedAt, CancelledAt: req.CancelledAt,
	}
	if req.Outcome != nil {
		view.Outcome, view.AbortSource = safeOutcome(req.Outcome)
	}
	for _, a := range attempts {
		av := AttemptView{ID: string(a.ID), Status: string(a.Status), StartedAt: a.StartedAt, FinishedAt: a.FinishedAt}
		if a.Outcome != nil {
			av.Outcome, av.AbortSource = safeOutcome(a.Outcome)
		}
		view.Attempts = append(view.Attempts, av)
	}
	if s.Credits != nil {
		reserved, consumed, err := s.Credits.RequestCreditUsage(ctx, owner, req.ID)
		if err != nil {
			return CallRequestView{}, err
		}
		view.CreditsReserved, view.CreditsConsumed = reserved, consumed
	}
	states := map[string]int{}
	if s.Transcript != nil {
		segments, err := s.Transcript.ListTranscriptSegments(ctx, owner, req.ID, s.now())
		if err != nil {
			return CallRequestView{}, err
		}
		view.TranscriptSegments = len(segments)
		for _, seg := range segments {
			states[string(seg.TranslationState)]++
		}
	}
	if len(states) > 0 {
		view.TranscriptTranslation = states
	}
	if err := s.appendAudit(ctx, auditEvent{
		ActorID: actorUserID(actorID), Action: action, SubjectType: subjectType, SubjectID: subjectID,
		GrantID: grant.ID, Outcome: "allowed", ReasonCode: "granted",
		Metadata: map[string]any{"attempt_count": len(attempts), "segment_count": view.TranscriptSegments},
	}); err != nil {
		return CallRequestView{}, err
	}
	return view, nil
}

// CallRequestTranscript returns owner-equivalent segment text for an explicit
// transcript-scoped grant; the operator must request it explicitly.
func (s *Service) CallRequestTranscript(ctx context.Context, actorID domain.UserID, subjectID string) ([]domain.TranscriptSegment, error) {
	action := "support.transcript.read"
	subjectType := domain.SupportSubjectCallRequest
	grant, err := s.authorize(ctx, actorID, subjectType, subjectID, action, []string{domain.SupportScopeTranscript})
	if err != nil {
		return nil, err
	}
	owner, err := s.resolveOwner(ctx, actorID, subjectType, subjectID, action, grant)
	if err != nil {
		return nil, err
	}
	if s.Transcript == nil {
		return nil, ErrUnavailable
	}
	segments, err := s.Transcript.ListTranscriptSegments(ctx, owner, domain.CallRequestID(subjectID), s.now())
	if err != nil {
		if errors.Is(err, ports.ErrNotFound) {
			return nil, s.deny(ctx, actorID, grant, action, subjectType, subjectID, "subject_not_found")
		}
		return nil, err
	}
	if err := s.appendAudit(ctx, auditEvent{
		ActorID: actorID, Action: action, SubjectType: subjectType, SubjectID: subjectID,
		GrantID: grant.ID, Outcome: "allowed", ReasonCode: "granted",
		Metadata: map[string]any{"segment_count": len(segments)},
	}); err != nil {
		return nil, err
	}
	return segments, nil
}

// PurchaseView is the credit-scoped purchase/credit metadata projection. No card data,
// Stripe secret or raw provider payload is returned.
type PurchaseView struct {
	ID                  string        `json:"id"`
	Status              string        `json:"status"`
	OfferID             string        `json:"offer_id"`
	OfferVersion        string        `json:"offer_version"`
	MarketID            string        `json:"market_id"`
	Credits             int           `json:"credits"`
	ValidityMonths      int           `json:"validity_months"`
	PriceMinor          int64         `json:"price_minor"`
	Currency            string        `json:"currency"`
	TaxTreatment        string        `json:"tax_treatment"`
	AmountSubtotalMinor *int64        `json:"amount_subtotal_minor,omitempty"`
	AmountTaxMinor      *int64        `json:"amount_tax_minor,omitempty"`
	AmountTotalMinor    *int64        `json:"amount_total_minor,omitempty"`
	RefundedAmountMinor int64         `json:"refunded_amount_minor"`
	ReceiptReference    string        `json:"receipt_reference,omitempty"`
	DisputeStatus       string        `json:"dispute_status,omitempty"`
	PaidAt              *time.Time    `json:"paid_at,omitempty"`
	CreatedAt           time.Time     `json:"created_at"`
	UpdatedAt           time.Time     `json:"updated_at"`
	Lots                []LotSummary  `json:"lots"`
	ReservationCount    int           `json:"reservation_count"`
	Ledger              LedgerSummary `json:"ledger"`
}

type LotSummary struct {
	ID             string    `json:"id"`
	Source         string    `json:"source"`
	OfferID        string    `json:"offer_id"`
	MarketID       string    `json:"market_id"`
	CreditsGranted int       `json:"credits_granted"`
	Available      int       `json:"available"`
	Reserved       int       `json:"reserved"`
	State          string    `json:"state"`
	ExpiresAt      time.Time `json:"expires_at"`
	CreatedAt      time.Time `json:"created_at"`
}

type LedgerSummary struct {
	Count    int `json:"count"`
	Granted  int `json:"granted"`
	Reserved int `json:"reserved"`
	Consumed int `json:"consumed"`
	Released int `json:"released"`
	Expired  int `json:"expired"`
	Refunded int `json:"refunded"`
	Adjusted int `json:"adjusted"`
}

// PurchaseView requires an active credits-scoped grant for the purchase subject.
func (s *Service) PurchaseView(ctx context.Context, actorID domain.UserID, subjectID string) (PurchaseView, error) {
	action := "support.purchase.read"
	subjectType := domain.SupportSubjectPurchase
	grant, err := s.authorize(ctx, actorID, subjectType, subjectID, action, []string{domain.SupportScopeCredits})
	if err != nil {
		return PurchaseView{}, err
	}
	owner, err := s.resolveOwner(ctx, actorID, subjectType, subjectID, action, grant)
	if err != nil {
		return PurchaseView{}, err
	}
	if s.Credits == nil || s.Credits.Store == nil {
		return PurchaseView{}, ErrUnavailable
	}
	purchase, err := s.Credits.Store.GetPurchaseByID(ctx, domain.PurchaseID(subjectID))
	if err != nil {
		if errors.Is(err, ports.ErrNotFound) {
			return PurchaseView{}, s.deny(ctx, actorID, grant, action, subjectType, subjectID, "subject_not_found")
		}
		return PurchaseView{}, err
	}
	if purchase.UserID != owner {
		return PurchaseView{}, s.deny(ctx, actorID, grant, action, subjectType, subjectID, "subject_not_found")
	}
	view := PurchaseView{
		ID: string(purchase.ID), Status: string(purchase.Status), OfferID: purchase.OfferID,
		OfferVersion: purchase.OfferVersion, MarketID: purchase.MarketID, Credits: purchase.Credits,
		ValidityMonths: purchase.ValidityMonths, PriceMinor: purchase.PriceMinor, Currency: purchase.Currency,
		TaxTreatment: string(purchase.TaxTreatment), AmountSubtotalMinor: purchase.AmountSubtotalMinor,
		AmountTaxMinor: purchase.AmountTaxMinor, AmountTotalMinor: purchase.AmountTotalMinor,
		RefundedAmountMinor: purchase.RefundedAmountMinor, ReceiptReference: purchase.StripeReceiptURL,
		DisputeStatus: purchase.StripeDisputeStatus, PaidAt: purchase.PaidAt,
		CreatedAt: purchase.CreatedAt, UpdatedAt: purchase.UpdatedAt,
		Lots: []LotSummary{}, Ledger: LedgerSummary{},
	}
	now := s.now()
	err = s.Credits.Store.WithUserLock(ctx, owner, func(tx ports.CreditTx) error {
		lots, err := tx.ListLots(owner)
		if err != nil {
			return err
		}
		entries, err := tx.ListLedger(owner)
		if err != nil {
			return err
		}
		reservations, err := tx.ListReservations(owner)
		if err != nil {
			return err
		}
		purchases, err := tx.ListPurchases(owner)
		if err != nil {
			return err
		}
		byPurchase := make(map[domain.PurchaseID]domain.Purchase, len(purchases))
		for _, p := range purchases {
			byPurchase[p.ID] = p
		}
		lotIDs := map[string]bool{}
		for _, lot := range lots {
			if lot.PurchaseID == nil || *lot.PurchaseID != purchase.ID {
				continue
			}
			lotIDs[string(lot.ID)] = true
		}
		byLot := map[domain.CreditLotID][]domain.CreditLedgerEntry{}
		for _, e := range entries {
			byLot[e.LotID] = append(byLot[e.LotID], e)
		}
		for _, lot := range lots {
			if lot.PurchaseID == nil || *lot.PurchaseID != purchase.ID {
				continue
			}
			var p *domain.Purchase
			if lot.PurchaseID != nil {
				if found, ok := byPurchase[*lot.PurchaseID]; ok {
					p = &found
				}
			}
			available, reserved, state := lotBalance(lot, p, byLot[lot.ID], now)
			view.Lots = append(view.Lots, LotSummary{
				ID: string(lot.ID), Source: string(lot.Source), OfferID: lot.OfferID, MarketID: lot.MarketID,
				CreditsGranted: lot.CreditsGranted, Available: available, Reserved: reserved,
				State: state, ExpiresAt: lot.ExpiresAt, CreatedAt: lot.CreatedAt,
			})
		}
		for _, e := range entries {
			if !lotIDs[string(e.LotID)] {
				continue
			}
			view.Ledger.Count++
			switch e.Kind {
			case domain.CreditGrant:
				view.Ledger.Granted += e.Credits
			case domain.CreditReserve:
				view.Ledger.Reserved += e.Credits
			case domain.CreditConsume:
				view.Ledger.Consumed += e.Credits
			case domain.CreditRelease:
				view.Ledger.Released += e.Credits
			case domain.CreditExpire:
				view.Ledger.Expired += e.Credits
			case domain.CreditRefund:
				view.Ledger.Refunded += e.Credits
			case domain.CreditAdjustment:
				view.Ledger.Adjusted += e.Credits
			}
		}
		for _, r := range reservations {
			if lotIDs[string(r.LotID)] {
				view.ReservationCount++
			}
		}
		return nil
	})
	if err != nil {
		return PurchaseView{}, err
	}
	if err := s.appendAudit(ctx, auditEvent{
		ActorID: actorID, Action: action, SubjectType: subjectType, SubjectID: subjectID,
		GrantID: grant.ID, Outcome: "allowed", ReasonCode: "granted",
		Metadata: map[string]any{"lot_count": len(view.Lots), "ledger_count": view.Ledger.Count},
	}); err != nil {
		return PurchaseView{}, err
	}
	return view, nil
}

// CreditLotView requires an active credits-scoped grant for the lot subject.
func (s *Service) CreditLotView(ctx context.Context, actorID domain.UserID, subjectID string) (LotSummary, LedgerSummary, error) {
	action := "support.credit_lot.read"
	subjectType := domain.SupportSubjectCreditLot
	grant, err := s.authorize(ctx, actorID, subjectType, subjectID, action, []string{domain.SupportScopeCredits})
	if err != nil {
		return LotSummary{}, LedgerSummary{}, err
	}
	owner, err := s.resolveOwner(ctx, actorID, subjectType, subjectID, action, grant)
	if err != nil {
		return LotSummary{}, LedgerSummary{}, err
	}
	if s.Credits == nil || s.Credits.Store == nil {
		return LotSummary{}, LedgerSummary{}, ErrUnavailable
	}
	var lotView LotSummary
	var ledger LedgerSummary
	now := s.now()
	err = s.Credits.Store.WithUserLock(ctx, owner, func(tx ports.CreditTx) error {
		lots, err := tx.ListLots(owner)
		if err != nil {
			return err
		}
		entries, err := tx.ListLedger(owner)
		if err != nil {
			return err
		}
		purchases, err := tx.ListPurchases(owner)
		if err != nil {
			return err
		}
		byPurchase := map[domain.PurchaseID]domain.Purchase{}
		for _, p := range purchases {
			byPurchase[p.ID] = p
		}
		for _, lot := range lots {
			if string(lot.ID) != subjectID {
				continue
			}
			var byLot []domain.CreditLedgerEntry
			for _, e := range entries {
				if e.LotID != lot.ID {
					continue
				}
				byLot = append(byLot, e)
				ledger.Count++
				switch e.Kind {
				case domain.CreditGrant:
					ledger.Granted += e.Credits
				case domain.CreditReserve:
					ledger.Reserved += e.Credits
				case domain.CreditConsume:
					ledger.Consumed += e.Credits
				case domain.CreditRelease:
					ledger.Released += e.Credits
				case domain.CreditExpire:
					ledger.Expired += e.Credits
				case domain.CreditRefund:
					ledger.Refunded += e.Credits
				case domain.CreditAdjustment:
					ledger.Adjusted += e.Credits
				}
			}
			var p *domain.Purchase
			if lot.PurchaseID != nil {
				if found, ok := byPurchase[*lot.PurchaseID]; ok {
					p = &found
				}
			}
			available, reserved, state := lotBalance(lot, p, byLot, now)
			lotView = LotSummary{
				ID: string(lot.ID), Source: string(lot.Source), OfferID: lot.OfferID, MarketID: lot.MarketID,
				CreditsGranted: lot.CreditsGranted, Available: available, Reserved: reserved,
				State: state, ExpiresAt: lot.ExpiresAt, CreatedAt: lot.CreatedAt,
			}
			return nil
		}
		return ports.ErrNotFound
	})
	if err != nil {
		if errors.Is(err, ports.ErrNotFound) {
			return LotSummary{}, LedgerSummary{}, s.deny(ctx, actorID, grant, action, subjectType, subjectID, "subject_not_found")
		}
		return LotSummary{}, LedgerSummary{}, err
	}
	if err := s.appendAudit(ctx, auditEvent{
		ActorID: actorID, Action: action, SubjectType: subjectType, SubjectID: subjectID,
		GrantID: grant.ID, Outcome: "allowed", ReasonCode: "granted",
		Metadata: map[string]any{"ledger_count": ledger.Count},
	}); err != nil {
		return LotSummary{}, LedgerSummary{}, err
	}
	return lotView, ledger, nil
}

// Audit returns the append-only audit list to an active privacy admin. Reading it is
// itself audited before the data is returned.
func (s *Service) Audit(ctx context.Context, actorID domain.UserID, limit int, cursor string) ([]domain.OperatorAuditEvent, string, error) {
	if s == nil || s.Store == nil {
		return nil, "", ErrUnavailable
	}
	op, err := s.requireOperator(ctx, actorID)
	if err != nil {
		return nil, "", s.operatorReadDenied(ctx, actorID, "support.audit.read", "audit", "", err)
	}
	if op.Role != domain.SupportRolePrivacyAdmin {
		if err := s.deny(ctx, actorID, domain.SupportGrant{}, "support.audit.read", "audit", "", "role_not_allowed"); err != nil {
			return nil, "", err
		}
		return nil, "", ErrDenied
	}
	if err := s.appendAudit(ctx, auditEvent{
		ActorID: actorID, Action: "support.audit.read", SubjectType: "audit", Outcome: "allowed", ReasonCode: "role_privacy_admin",
	}); err != nil {
		return nil, "", err
	}
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	return s.Store.ListOperatorAudit(ctx, limit, cursor)
}

func (s *Service) authorize(ctx context.Context, actorID domain.UserID, subjectType, subjectID, action string, scopes []string) (domain.SupportGrant, error) {
	if s == nil || s.Store == nil {
		return domain.SupportGrant{}, ErrUnavailable
	}
	op, err := s.Store.GetSupportOperator(ctx, actorID)
	if err != nil {
		if errors.Is(err, ports.ErrNotFound) {
			return domain.SupportGrant{}, s.deny(ctx, actorID, domain.SupportGrant{}, action, subjectType, subjectID, "not_staff")
		}
		return domain.SupportGrant{}, err
	}
	if op.Status != domain.SupportStatusActive {
		return domain.SupportGrant{}, s.deny(ctx, actorID, domain.SupportGrant{}, action, subjectType, subjectID, "operator_revoked")
	}
	grant, found, err := s.Store.FindActiveSupportGrant(ctx, actorID, subjectType, subjectID, scopes, s.now())
	if err != nil {
		return domain.SupportGrant{}, err
	}
	if !found {
		return domain.SupportGrant{}, s.deny(ctx, actorID, domain.SupportGrant{}, action, subjectType, subjectID, "no_active_grant")
	}
	return grant, nil
}

func (s *Service) resolveOwner(ctx context.Context, actorID domain.UserID, subjectType, subjectID, action string, grant domain.SupportGrant) (domain.UserID, error) {
	owner, err := s.Store.ResolveSupportSubjectOwner(ctx, subjectType, subjectID)
	if err != nil {
		if errors.Is(err, ports.ErrNotFound) {
			return "", s.deny(ctx, actorID, grant, action, subjectType, subjectID, "subject_not_found")
		}
		return "", err
	}
	return owner, nil
}

func (s *Service) deny(ctx context.Context, actorID domain.UserID, grant domain.SupportGrant, action, subjectType, subjectID, reason string) error {
	if err := s.appendAudit(ctx, auditEvent{
		ActorID: actorID, Action: action, SubjectType: subjectType, SubjectID: subjectID,
		GrantID: grant.ID, Outcome: "denied", ReasonCode: reason,
	}); err != nil {
		return err
	}
	return ErrDenied
}

type auditEvent struct {
	ActorID     domain.UserID
	ActorKind   string
	ActorRole   string
	Action      string
	SubjectType string
	SubjectID   string
	GrantID     string
	RequestID   string
	Outcome     string
	ReasonCode  string
	Metadata    map[string]any
}

func (s *Service) appendAudit(ctx context.Context, in auditEvent) error {
	kind := in.ActorKind
	if kind == "" {
		kind = "staff"
	}
	role := in.ActorRole
	if role == "" {
		if op, err := s.Store.GetSupportOperator(ctx, in.ActorID); err == nil {
			role = op.Role
		}
	}
	event := domain.OperatorAuditEvent{
		ID: domain.NewOperatorAuditID(), OccurredAt: s.now(), ActorKind: kind,
		ActorUserID: in.ActorID, ActorRole: role, Action: in.Action,
		SubjectType: in.SubjectType, SubjectID: in.SubjectID, GrantID: in.GrantID,
		RequestID: in.RequestID, Outcome: in.Outcome, ReasonCode: in.ReasonCode,
		Metadata: safeMetadata(in.Metadata),
	}
	if err := s.Store.AppendOperatorAudit(ctx, event); err != nil {
		return err
	}
	s.observeSupportAudit(event.Action, event.Outcome)
	return nil
}

// observeSupportAudit emits the content-free support metric for an audited action. Atomic
// write paths call it after a successful store transaction so allowed operator writes are
// counted just like read/denied audit rows.
func (s *Service) observeSupportAudit(action, outcome string) {
	if s == nil || s.Metrics == nil || !strings.HasPrefix(action, "support.") {
		return
	}
	if outcome != "allowed" && outcome != "denied" {
		return
	}
	s.Metrics.Inc("insteadly_support_access_total", map[string]string{"result": outcome})
}

// Allowed metadata keys are fixed, scalar/count-only and content-free. Anything else
// is dropped before the append-only write.
func safeMetadata(in map[string]any) map[string]any {
	if len(in) == 0 {
		return nil
	}
	allowed := map[string]bool{
		"attempt_count": true, "segment_count": true, "lot_count": true,
		"ledger_count": true, "reservation_count": true, "translation_states": true,
		"request_count": true, "message_present": true,
	}
	out := make(map[string]any, len(in))
	for k, v := range in {
		if !allowed[k] {
			continue
		}
		switch t := v.(type) {
		case int, int64, bool:
			out[k] = t
		case string:
			// Only fixed translation-state labels are accepted as strings.
			switch t {
			case "not_needed", "pending", "ready", "failed", "unavailable":
				out[k] = t
			}
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func actorUserID(id domain.UserID) domain.UserID { return id }

func safeOutcome(out *domain.Outcome) (string, string) {
	if out == nil {
		return "", ""
	}
	if out.Kind == domain.OutcomeAborted {
		switch out.AbortSource {
		case domain.AbortConsumer:
			return "aborted", "consumer"
		case domain.AbortFarEnd:
			return "aborted", "practice"
		case domain.AbortAgent:
			return "aborted", "agent"
		case domain.AbortSystem:
			return "aborted", "system"
		case domain.AbortOperator:
			return "aborted", "operator"
		case domain.AbortRunnerShutdown:
			return "aborted", "runner_shutdown"
		case domain.AbortKillSwitch:
			return "aborted", "kill_switch"
		default:
			return "aborted", "unknown"
		}
	}
	switch out.Kind {
	case domain.OutcomeBooked:
		return "booked", ""
	case domain.OutcomeCallbackNeeded:
		return "callback_needed", ""
	case domain.OutcomeFailed:
		return "failed", ""
	default:
		return "unknown", ""
	}
}

func timePtr(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

func lotBalance(lot domain.CreditLot, purchase *domain.Purchase, entries []domain.CreditLedgerEntry, now time.Time) (int, int, string) {
	available, reserved := 0, 0
	for _, e := range entries {
		switch e.Kind {
		case domain.CreditGrant, domain.CreditRelease, domain.CreditAdjustment:
			available += e.Credits
		case domain.CreditReserve:
			available -= e.Credits
			reserved += e.Credits
		case domain.CreditConsume:
			reserved -= e.Credits
		case domain.CreditExpire, domain.CreditRefund:
			available -= e.Credits
		}
	}
	if available < 0 {
		available = 0
	}
	if reserved < 0 {
		reserved = 0
	}
	state := "active"
	if purchase != nil && (purchase.Status == domain.PurchaseRefunded || purchase.Status == domain.PurchaseChargebackLost) {
		state = "refunded"
	} else if !now.Before(lot.ExpiresAt) {
		state = "expired"
	}
	if state != "active" {
		available = 0
	}
	return available, reserved, state
}

// --- operator CLI / allowlist management ----------------------------------------

// OperatorInput is the owner/privacy-admin allowlist write.
type OperatorInput struct {
	ActorID   domain.UserID
	TargetID  domain.UserID
	Role      string
	Actor     string
	Reason    string
	Bootstrap bool
}

// AddOperator creates or reactivates a staff allowlist entry. Bootstrap is allowed only
// for the first privacy admin when no support_operators rows exist at all; otherwise the
// actor must be an active privacy admin. Production provisioning remains an owner gate.
func (s *Service) AddOperator(ctx context.Context, in OperatorInput) error {
	if s == nil || s.Store == nil || s.Users == nil {
		return ErrUnavailable
	}
	if in.TargetID == "" || strings.TrimSpace(in.Actor) == "" || strings.TrimSpace(in.Reason) == "" {
		return ports.ErrInvalidInput
	}
	if in.Role != domain.SupportRoleSupportAgent && in.Role != domain.SupportRolePrivacyAdmin {
		return ports.ErrInvalidInput
	}
	if in.Bootstrap {
		operators, err := s.Store.ListSupportOperators(ctx)
		if err != nil {
			return err
		}
		if len(operators) != 0 || in.Role != domain.SupportRolePrivacyAdmin {
			return ErrDenied
		}
	} else if err := s.requirePrivacyAdmin(ctx, in.ActorID); err != nil {
		return err
	}
	if _, err := s.Users.GetUser(ctx, in.TargetID); err != nil {
		return err
	}
	now := s.now()
	op := domain.SupportOperator{
		UserID: in.TargetID, Role: in.Role, Status: domain.SupportStatusActive,
		CreatedAt: now, CreatedBy: strings.TrimSpace(in.Actor),
	}
	if err := s.Store.UpsertSupportOperator(ctx, op); err != nil {
		return err
	}
	return s.appendAudit(ctx, auditEvent{
		ActorID: in.ActorID, ActorKind: "operator", Action: "support.operator.add",
		SubjectType: "support_operator", SubjectID: string(in.TargetID),
		Outcome: "allowed", ReasonCode: "operator_provisioned",
		Metadata: nil,
	})
}

// RevokeOperator marks an allowlist entry revoked. The actor must always be an active
// privacy admin; there is no bootstrap bypass for revocation.
func (s *Service) RevokeOperator(ctx context.Context, actorID, targetID domain.UserID, actor, reason string) error {
	if s == nil || s.Store == nil {
		return ErrUnavailable
	}
	if targetID == "" || strings.TrimSpace(actor) == "" || strings.TrimSpace(reason) == "" {
		return ports.ErrInvalidInput
	}
	if err := s.requirePrivacyAdmin(ctx, actorID); err != nil {
		return err
	}
	op, err := s.Store.GetSupportOperator(ctx, targetID)
	if err != nil {
		return err
	}
	if op.Status == domain.SupportStatusRevoked {
		return nil
	}
	now := s.now()
	op.Status = domain.SupportStatusRevoked
	op.RevokedAt = &now
	op.RevokedBy = strings.TrimSpace(actor)
	if err := s.Store.UpsertSupportOperator(ctx, op); err != nil {
		return err
	}
	return s.appendAudit(ctx, auditEvent{
		ActorID: actorID, ActorKind: "operator", Action: "support.operator.revoke",
		SubjectType: "support_operator", SubjectID: string(targetID),
		Outcome: "allowed", ReasonCode: "operator_revoked",
	})
}

// GrantInput is the privacy-admin just-in-time grant creation input.
type GrantInput struct {
	ActorID     domain.UserID
	OperatorID  domain.UserID
	SubjectType string
	SubjectID   string
	Scope       string
	TicketRef   string
	Reason      string
	ExpiresAt   time.Time
}

// CreateGrant creates a scoped, expiring grant for a different active staff actor.
// It enforces no self-grant, role, subject/scope and the hard TTL ceiling.
func (s *Service) CreateGrant(ctx context.Context, in GrantInput) (domain.SupportGrant, error) {
	if s == nil || s.Store == nil {
		return domain.SupportGrant{}, ErrUnavailable
	}
	if err := s.requirePrivacyAdmin(ctx, in.ActorID); err != nil {
		return domain.SupportGrant{}, err
	}
	if in.OperatorID == "" || in.OperatorID == in.ActorID {
		return domain.SupportGrant{}, ErrDenied
	}
	if strings.TrimSpace(in.SubjectID) == "" || strings.TrimSpace(in.TicketRef) == "" ||
		strings.TrimSpace(in.Reason) == "" {
		return domain.SupportGrant{}, ports.ErrInvalidInput
	}
	switch in.SubjectType {
	case domain.SupportSubjectCallRequest, domain.SupportSubjectPurchase,
		domain.SupportSubjectCreditLot, domain.SupportSubjectSupportRequest:
	default:
		return domain.SupportGrant{}, ports.ErrInvalidInput
	}
	switch in.Scope {
	case domain.SupportScopeMetadata, domain.SupportScopeTranscript, domain.SupportScopeCredits, domain.SupportScopeMessage:
	default:
		return domain.SupportGrant{}, ports.ErrInvalidInput
	}
	if in.Scope == domain.SupportScopeTranscript && in.SubjectType != domain.SupportSubjectCallRequest {
		return domain.SupportGrant{}, ports.ErrInvalidInput
	}
	if in.Scope == domain.SupportScopeCredits && in.SubjectType == domain.SupportSubjectCallRequest {
		return domain.SupportGrant{}, ports.ErrInvalidInput
	}
	// Support-request content is reached only with the dedicated message scope, and that
	// scope is valid only for a support_request subject.
	if in.SubjectType == domain.SupportSubjectSupportRequest && in.Scope != domain.SupportScopeMessage {
		return domain.SupportGrant{}, ports.ErrInvalidInput
	}
	if in.Scope == domain.SupportScopeMessage && in.SubjectType != domain.SupportSubjectSupportRequest {
		return domain.SupportGrant{}, ports.ErrInvalidInput
	}
	now := s.now()
	if !in.ExpiresAt.After(now) {
		return domain.SupportGrant{}, ports.ErrInvalidInput
	}
	if s.MaxGrantTTL <= 0 {
		return domain.SupportGrant{}, ErrUnavailable
	}
	ceiling := s.MaxGrantTTL
	if ceiling > HardMaxGrantTTL {
		ceiling = HardMaxGrantTTL
	}
	if in.ExpiresAt.After(now.Add(ceiling)) {
		return domain.SupportGrant{}, ports.ErrInvalidInput
	}
	op, err := s.Store.GetSupportOperator(ctx, in.OperatorID)
	if err != nil {
		return domain.SupportGrant{}, err
	}
	if op.Status != domain.SupportStatusActive {
		return domain.SupportGrant{}, ErrDenied
	}
	if _, err := s.Users.GetUser(ctx, in.OperatorID); err != nil {
		return domain.SupportGrant{}, err
	}
	grant := domain.SupportGrant{
		ID: domain.NewSupportGrantID(), OperatorUserID: in.OperatorID,
		SubjectType: in.SubjectType, SubjectID: in.SubjectID, Scope: in.Scope,
		TicketRef: strings.TrimSpace(in.TicketRef), Reason: strings.TrimSpace(in.Reason),
		CreatedByUserID: in.ActorID, CreatedAt: now, ExpiresAt: in.ExpiresAt.UTC(),
	}
	if err := s.Store.CreateSupportGrant(ctx, grant); err != nil {
		return domain.SupportGrant{}, err
	}
	if err := s.appendAudit(ctx, auditEvent{
		ActorID: in.ActorID, ActorKind: "operator", Action: "support.grant.create",
		SubjectType: in.SubjectType, SubjectID: in.SubjectID, GrantID: grant.ID,
		Outcome: "allowed", ReasonCode: "grant_created",
	}); err != nil {
		return domain.SupportGrant{}, err
	}
	return grant, nil
}

// RevokeGrant revokes a grant. It requires an active privacy admin.
func (s *Service) RevokeGrant(ctx context.Context, actorID domain.UserID, grantID, actor, reason string) error {
	if s == nil || s.Store == nil {
		return ErrUnavailable
	}
	if err := s.requirePrivacyAdmin(ctx, actorID); err != nil {
		return err
	}
	if strings.TrimSpace(grantID) == "" || strings.TrimSpace(actor) == "" || strings.TrimSpace(reason) == "" {
		return ports.ErrInvalidInput
	}
	grant, err := s.Store.GetSupportGrant(ctx, grantID)
	if err != nil {
		return err
	}
	if grant.RevokedAt != nil {
		return nil
	}
	if err := s.Store.RevokeSupportGrant(ctx, grantID, strings.TrimSpace(actor), s.now()); err != nil {
		return err
	}
	return s.appendAudit(ctx, auditEvent{
		ActorID: actorID, ActorKind: "operator", Action: "support.grant.revoke",
		SubjectType: grant.SubjectType, SubjectID: grant.SubjectID, GrantID: grant.ID,
		Outcome: "allowed", ReasonCode: "grant_revoked",
	})
}

// ListGrants returns all grants for a privacy-admin operator CLI.
func (s *Service) ListGrants(ctx context.Context, actorID domain.UserID) ([]domain.SupportGrant, error) {
	if s == nil || s.Store == nil {
		return nil, ErrUnavailable
	}
	if err := s.requirePrivacyAdmin(ctx, actorID); err != nil {
		return nil, err
	}
	return s.Store.ListSupportGrants(ctx)
}

// AuthorizePrivacyAdmin is the shared allowlist gate used by other operator CLIs
// (for example retention hold management). It requires an active privacy_admin row.
func (s *Service) AuthorizePrivacyAdmin(ctx context.Context, actorID domain.UserID) error {
	if s == nil || s.Store == nil {
		return ErrUnavailable
	}
	return s.requirePrivacyAdmin(ctx, actorID)
}

func (s *Service) requirePrivacyAdmin(ctx context.Context, actorID domain.UserID) error {
	if actorID == "" {
		return ErrDenied
	}
	op, err := s.Store.GetSupportOperator(ctx, actorID)
	if err != nil {
		if errors.Is(err, ports.ErrNotFound) {
			return ErrDenied
		}
		return err
	}
	if op.Status != domain.SupportStatusActive || op.Role != domain.SupportRolePrivacyAdmin {
		return ErrDenied
	}
	return nil
}

var restrictionReasonPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]{0,63}$`)

// RestrictionInput is the operator abuse-containment request.
type RestrictionInput struct {
	ActorID    domain.UserID
	TargetID   domain.UserID
	Scope      string
	ReasonCode string
	TicketRef  string
	Actor      string
	Reason     string
	ExpiresAt  *time.Time
}

func validRestrictionScope(scope string) bool {
	return scope == "calls" || scope == "checkout"
}

// Restrict creates or replaces an audited, reversible per-user restriction. Only an
// active privacy admin may call it; no HTTP write path exists.
func (s *Service) Restrict(ctx context.Context, in RestrictionInput) (domain.AccountRestriction, error) {
	if s == nil || s.Restrictions == nil {
		return domain.AccountRestriction{}, ErrUnavailable
	}
	if err := s.requirePrivacyAdmin(ctx, in.ActorID); err != nil {
		return domain.AccountRestriction{}, err
	}
	if in.TargetID == "" || in.TargetID == in.ActorID || !validRestrictionScope(in.Scope) ||
		!restrictionReasonPattern.MatchString(in.ReasonCode) || strings.TrimSpace(in.TicketRef) == "" ||
		strings.TrimSpace(in.Actor) == "" || strings.TrimSpace(in.Reason) == "" {
		return domain.AccountRestriction{}, ports.ErrInvalidInput
	}
	if _, err := s.Users.GetUser(ctx, in.TargetID); err != nil {
		return domain.AccountRestriction{}, err
	}
	now := s.now()
	if in.ExpiresAt != nil && !in.ExpiresAt.After(now) {
		return domain.AccountRestriction{}, ports.ErrInvalidInput
	}
	restriction := domain.AccountRestriction{
		UserID: in.TargetID, Scope: in.Scope, ReasonCode: in.ReasonCode,
		TicketRef: strings.TrimSpace(in.TicketRef), Actor: strings.TrimSpace(in.Actor),
		CreatedAt: now, ExpiresAt: in.ExpiresAt,
	}
	if err := s.Restrictions.UpsertAccountRestriction(ctx, restriction); err != nil {
		return domain.AccountRestriction{}, err
	}
	if err := s.appendAudit(ctx, auditEvent{
		ActorID: in.ActorID, Action: "account.restrict", SubjectType: "user", SubjectID: string(in.TargetID),
		Outcome: "allowed", ReasonCode: in.ReasonCode,
	}); err != nil {
		return domain.AccountRestriction{}, err
	}
	return restriction, nil
}

// ReleaseRestriction releases a restriction and audits the action.
func (s *Service) ReleaseRestriction(ctx context.Context, actorID, targetID domain.UserID, scope, actor, reason string) error {
	if s == nil || s.Restrictions == nil {
		return ErrUnavailable
	}
	if err := s.requirePrivacyAdmin(ctx, actorID); err != nil {
		return err
	}
	if targetID == "" || !validRestrictionScope(scope) ||
		strings.TrimSpace(actor) == "" || strings.TrimSpace(reason) == "" {
		return ports.ErrInvalidInput
	}
	if err := s.Restrictions.ReleaseAccountRestriction(ctx, targetID, scope, strings.TrimSpace(actor), s.now()); err != nil {
		return err
	}
	return s.appendAudit(ctx, auditEvent{
		ActorID: actorID, Action: "account.restriction_release", SubjectType: "user",
		SubjectID: string(targetID), Outcome: "allowed", ReasonCode: "operator_release",
	})
}
