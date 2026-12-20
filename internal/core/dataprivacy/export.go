package dataprivacy

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

// ExportFormatVersion is the versioned owner export format. Version 3 records the
// approved export-scope choices used for the document. A future stored/async export
// needs its own reviewed storage/encryption gate.
const ExportFormatVersion = "3"

// MaxExportBytes bounds the synchronous export so an oversized response is refused
// before any content is written. It is a safety bound, not a legal period.
const MaxExportBytes = 10 << 20

// ErrExportTooLarge is a safe bounded error: no partial content is returned.
var ErrExportTooLarge = errors.New("dataprivacy: export too large")

// ExportDocument is the versioned owner-scoped export. It contains owner-visible
// projections only; secrets, provider payloads, internal actor/reason fields and
// other users' records are excluded.
type ExportDocument struct {
	FormatVersion   string                    `json:"format_version"`
	GeneratedAt     time.Time                 `json:"generated_at"`
	PolicyVersion   string                    `json:"policy_version"`
	ExportScope     ExportScope               `json:"export_scope"`
	Account         ExportAccount             `json:"account"`
	Legal           []domain.LegalAcceptance  `json:"legal_acceptances"`
	Notifications   ExportNotifications       `json:"notifications"`
	CallCards       []domain.CallCard         `json:"call_cards"`
	CallRequests    []ExportCallRequest       `json:"call_requests"`
	Transcripts     []ExportTranscriptSegment `json:"transcripts"`
	Purchases       []ExportPurchase          `json:"purchases"`
	Credits         ExportCredits             `json:"credits"`
	SupportRequests []ExportSupportRequest    `json:"support_requests"`
	SupportAudit    []ExportSupportAudit      `json:"support_audit"`
}

// ExportScope records the explicit reviewed choices that controlled which optional
// classes were included. The values mirror the loaded policy; no default is added.
type ExportScope struct {
	IncludeSupportAuditSummaries bool `json:"include_support_audit_summaries"`
	IncludeSupportRequests       bool `json:"include_support_requests"`
	IncludeThirdPartySpeech      bool `json:"include_third_party_speech"`
}

type ExportAccount struct {
	ID            domain.UserID `json:"id"`
	Email         string        `json:"email"`
	EmailVerified bool          `json:"email_verified"`
	PhoneNumber   string        `json:"phone_number,omitempty"`
	PhoneVerified bool          `json:"phone_verified"`
	CreatedAt     time.Time     `json:"created_at"`
}

type ExportNotificationEvent struct {
	ID              string                         `json:"id"`
	Kind            domain.NotificationKind        `json:"kind"`
	SubjectType     domain.NotificationSubjectType `json:"subject_type"`
	SubjectID       string                         `json:"subject_id"`
	Outcome         domain.NotificationOutcome     `json:"outcome,omitempty"`
	CreditExpiresAt *time.Time                     `json:"credit_expires_at,omitempty"`
	OccurredAt      time.Time                      `json:"occurred_at"`
	CreatedAt       time.Time                      `json:"created_at"`
}

type ExportInAppNotification struct {
	ID              string                         `json:"id"`
	Kind            domain.NotificationKind        `json:"kind"`
	Outcome         domain.NotificationOutcome     `json:"outcome,omitempty"`
	SubjectType     domain.NotificationSubjectType `json:"subject_type"`
	SubjectID       string                         `json:"subject_id"`
	CreditExpiresAt *time.Time                     `json:"credit_expires_at,omitempty"`
	CreatedAt       time.Time                      `json:"created_at"`
	ReadAt          *time.Time                     `json:"read_at,omitempty"`
}

type ExportNotifications struct {
	Preferences *domain.NotificationPreference `json:"preferences,omitempty"`
	Events      []ExportNotificationEvent      `json:"events"`
	InApp       []ExportInAppNotification      `json:"in_app"`
}

type ExportCallRequest struct {
	Request      ExportRequest                 `json:"request"`
	Candidates   []domain.CallRequestCandidate `json:"candidates"`
	Attempts     []ExportAttempt               `json:"attempts"`
	Appointments []domain.Appointment          `json:"appointments"`
}

type ExportRequest struct {
	ID                  domain.CallRequestID  `json:"id"`
	CardID              domain.CallCardID     `json:"card_id"`
	MarketID            string                `json:"market_id"`
	Locale              string                `json:"locale"`
	Target              domain.CallCardTarget `json:"target"`
	CallLanguage        string                `json:"call_language"`
	ExcludedPracticeIDs []domain.PracticeID   `json:"excluded_practice_ids,omitempty"`
	Status              string                `json:"status"`
	Outcome             *domain.Outcome       `json:"outcome,omitempty"`
	Attempts            int                   `json:"attempt_count"`
	BlockedReason       string                `json:"blocked_reason,omitempty"`
	ConfirmedAt         time.Time             `json:"confirmed_at"`
	CompletedAt         *time.Time            `json:"completed_at,omitempty"`
	CancelledAt         *time.Time            `json:"cancelled_at,omitempty"`
	CreatedAt           time.Time             `json:"created_at"`
	UpdatedAt           time.Time             `json:"updated_at"`
}

type ExportAttempt struct {
	ID                   domain.CallID            `json:"id"`
	CandidateID          string                   `json:"candidate_id"`
	PracticeID           domain.PracticeID        `json:"practice_id"`
	AttemptNumber        int                      `json:"attempt_number"`
	Status               domain.CallAttemptStatus `json:"status"`
	Outcome              *domain.Outcome          `json:"outcome,omitempty"`
	ConnectedAt          *time.Time               `json:"connected_at,omitempty"`
	RunnerError          bool                     `json:"runner_error"`
	TranscriptIncomplete bool                     `json:"transcript_incomplete"`
	ScheduledFor         time.Time                `json:"scheduled_for"`
	StartedAt            *time.Time               `json:"started_at,omitempty"`
	FinishedAt           *time.Time               `json:"finished_at,omitempty"`
	CreatedAt            time.Time                `json:"created_at"`
	UpdatedAt            time.Time                `json:"updated_at"`
}

type ExportTranscriptSegment struct {
	ID                 string                   `json:"id"`
	RequestID          domain.CallRequestID     `json:"request_id"`
	CallID             domain.CallID            `json:"call_id"`
	Seq                int64                    `json:"seq"`
	Speaker            domain.TranscriptSpeaker `json:"speaker"`
	OriginalText       string                   `json:"original_text"`
	OriginalLanguage   string                   `json:"original_language"`
	TranslatedText     *string                  `json:"translated_text,omitempty"`
	TranslatedLanguage *string                  `json:"translated_language,omitempty"`
	TranslationState   domain.TranslationState  `json:"translation_state"`
	OccurredAt         time.Time                `json:"occurred_at"`
	TranslatedAt       *time.Time               `json:"translated_at,omitempty"`
}

type ExportPurchase struct {
	ID                  string     `json:"id"`
	Status              string     `json:"status"`
	OfferID             string     `json:"offer_id"`
	OfferVersion        string     `json:"offer_version"`
	MarketID            string     `json:"market_id"`
	MarketTimezone      string     `json:"market_timezone"`
	Credits             int        `json:"credits"`
	ValidityMonths      int        `json:"validity_months"`
	PriceMinor          int64      `json:"price_minor"`
	Currency            string     `json:"currency"`
	TaxTreatment        string     `json:"tax_treatment"`
	AmountSubtotalMinor *int64     `json:"amount_subtotal_minor,omitempty"`
	AmountTaxMinor      *int64     `json:"amount_tax_minor,omitempty"`
	AmountTotalMinor    *int64     `json:"amount_total_minor,omitempty"`
	RefundedAmountMinor int64      `json:"refunded_amount_minor"`
	ReceiptURL          string     `json:"receipt_url,omitempty"`
	DisputeStatus       string     `json:"dispute_status,omitempty"`
	PaidAt              *time.Time `json:"paid_at,omitempty"`
	CreatedAt           time.Time  `json:"created_at"`
	UpdatedAt           time.Time  `json:"updated_at"`
}

type ExportCreditLot struct {
	ID             string    `json:"id"`
	PurchaseID     *string   `json:"purchase_id,omitempty"`
	Source         string    `json:"source"`
	OfferID        string    `json:"offer_id,omitempty"`
	OfferVersion   string    `json:"offer_version,omitempty"`
	MarketID       string    `json:"market_id"`
	MarketTimezone string    `json:"market_timezone"`
	CreditsGranted int       `json:"credits_granted"`
	Available      int       `json:"available"`
	Reserved       int       `json:"reserved"`
	ExpiresAt      time.Time `json:"expires_at"`
	State          string    `json:"state"`
	CreatedAt      time.Time `json:"created_at"`
}

type ExportLedgerEntry struct {
	ID            string    `json:"id"`
	LotID         string    `json:"lot_id"`
	PurchaseID    *string   `json:"purchase_id,omitempty"`
	ReservationID *string   `json:"reservation_id,omitempty"`
	RequestID     *string   `json:"request_id,omitempty"`
	CallID        *string   `json:"call_id,omitempty"`
	Kind          string    `json:"kind"`
	Credits       int       `json:"credits"`
	CreatedAt     time.Time `json:"created_at"`
}

type ExportReservation struct {
	ID         string     `json:"id"`
	LotID      string     `json:"lot_id"`
	RequestID  string     `json:"request_id,omitempty"`
	CallID     *string    `json:"call_id,omitempty"`
	Credits    int        `json:"credits"`
	State      string     `json:"state"`
	ReservedAt time.Time  `json:"reserved_at"`
	ConsumedAt *time.Time `json:"consumed_at,omitempty"`
	ReleasedAt *time.Time `json:"released_at,omitempty"`
}

type ExportCredits struct {
	Available    int                 `json:"available"`
	Reserved     int                 `json:"reserved"`
	Lots         []ExportCreditLot   `json:"lots"`
	Ledger       []ExportLedgerEntry `json:"ledger"`
	Reservations []ExportReservation `json:"reservations"`
}

type ExportSupportRequest struct {
	ID               string     `json:"id"`
	ReceiptReference string     `json:"receipt_reference"`
	Category         string     `json:"category"`
	Status           string     `json:"status"`
	Source           string     `json:"source"`
	Message          string     `json:"message,omitempty"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
	ClosedAt         *time.Time `json:"closed_at,omitempty"`
	LastReasonCode   string     `json:"last_reason_code,omitempty"`
}

type ExportSupportAudit struct {
	OccurredAt  time.Time `json:"occurred_at"`
	Action      string    `json:"action"`
	SubjectType string    `json:"subject_type"`
	Outcome     string    `json:"outcome"`
	ActorRole   string    `json:"actor_role"`
}

// Export builds the synchronous owner export, audits only format/size/counts/state and
// returns the JSON bytes. No server-side copy of the content is stored.
func (s *Service) Export(ctx context.Context, userID domain.UserID) ([]byte, string, error) {
	if s == nil || s.Store == nil || s.Policy.Version == "" || s.Auth == nil || !s.gateOpen() {
		return nil, "", ErrUnavailable
	}
	now := s.now()
	exportID := domain.NewAccountDataExportID()
	audit := domain.AccountDataExport{
		ID: exportID, UserID: userID, FormatVersion: ExportFormatVersion,
		RequestedAt: now, State: "pending",
	}
	if err := s.Store.CreateAccountDataExport(ctx, audit); err != nil {
		return nil, "", err
	}
	fail := func(class string, err error) ([]byte, string, error) {
		_ = s.Store.CompleteAccountDataExport(ctx, exportID, "failed", class, 0, nil, s.now())
		return nil, "", err
	}
	doc, counts, err := s.buildExport(ctx, userID, now)
	if err != nil {
		if errors.Is(err, ErrExportTooLarge) {
			return fail("export_too_large", err)
		}
		if errors.Is(err, ports.ErrNotFound) {
			return fail("account_unavailable", err)
		}
		return fail("build_failed", err)
	}
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return fail("encode_failed", err)
	}
	if len(data) > MaxExportBytes {
		return fail("export_too_large", ErrExportTooLarge)
	}
	if err := s.Store.CompleteAccountDataExport(ctx, exportID, "completed", "", int64(len(data)), counts, s.now()); err != nil {
		return nil, "", err
	}
	return data, exportID, nil
}

func (s *Service) buildExport(ctx context.Context, userID domain.UserID, now time.Time) (ExportDocument, map[string]int, error) {
	counts := map[string]int{}
	user, err := s.Auth.GetUser(ctx, userID)
	if err != nil {
		return ExportDocument{}, nil, err
	}
	if user.Status == domain.UserDeletionRequested {
		return ExportDocument{}, nil, ports.ErrAccountDeletionPending
	}
	doc := ExportDocument{
		FormatVersion: ExportFormatVersion, GeneratedAt: now, PolicyVersion: s.Policy.Version,
		ExportScope: ExportScope{
			IncludeSupportAuditSummaries: s.Policy.Export.IncludeSupportAuditSummaries,
			IncludeSupportRequests:       s.Policy.Export.IncludeSupportRequests,
			IncludeThirdPartySpeech:      s.Policy.Export.IncludeThirdPartySpeech,
		},
		Account: ExportAccount{
			ID: user.ID, Email: user.Email, EmailVerified: user.EmailVerified,
			PhoneNumber: user.PhoneNumber, PhoneVerified: user.PhoneVerified, CreatedAt: user.CreatedAt,
		},
	}
	if s.Identity != nil {
		legal, err := s.Identity.ListLegalAcceptances(ctx, userID)
		if err != nil {
			return ExportDocument{}, nil, err
		}
		doc.Legal = legal
	}
	doc.Legal = nonNil(doc.Legal)
	doc.Notifications = ExportNotifications{Events: []ExportNotificationEvent{}, InApp: []ExportInAppNotification{}}
	if s.Notifications != nil {
		if pref, ok, err := s.Notifications.GetNotificationPreference(ctx, userID); err != nil {
			return ExportDocument{}, nil, err
		} else if ok {
			doc.Notifications.Preferences = &pref
		} else {
			doc.Notifications.Preferences = &domain.NotificationPreference{UserID: userID}
		}
		if events, err := s.Notifications.ListNotificationEventsForUser(ctx, userID, 100000); err != nil {
			return ExportDocument{}, nil, err
		} else {
			for _, event := range events {
				doc.Notifications.Events = append(doc.Notifications.Events, ExportNotificationEvent{
					ID: event.ID, Kind: event.Kind, SubjectType: event.SubjectType, SubjectID: event.SubjectID,
					Outcome: event.Outcome, CreditExpiresAt: event.CreditExpiresAt,
					OccurredAt: event.OccurredAt, CreatedAt: event.CreatedAt,
				})
			}
		}
		inApp, _, err := s.Notifications.ListInAppNotifications(ctx, userID, 100000, "")
		if err != nil {
			return ExportDocument{}, nil, err
		}
		for _, item := range inApp {
			doc.Notifications.InApp = append(doc.Notifications.InApp, ExportInAppNotification{
				ID: item.ID, Kind: item.Kind, Outcome: item.Outcome, SubjectType: item.SubjectType,
				SubjectID: item.SubjectID, CreditExpiresAt: item.CreditExpiresAt,
				CreatedAt: item.CreatedAt, ReadAt: item.ReadAt,
			})
		}
	}
	if s.CardStore != nil {
		cards, err := s.CardStore.ListCallCards(ctx, userID)
		if err != nil {
			return ExportDocument{}, nil, err
		}
		doc.CallCards = nonNil(cards)
	}
	doc.Transcripts = []ExportTranscriptSegment{}
	if s.CallStore != nil {
		requests, err := s.CallStore.ListCallRequests(ctx, userID)
		if err != nil {
			return ExportDocument{}, nil, err
		}
		for _, req := range requests {
			full, err := s.CallStore.GetCallRequest(ctx, userID, req.ID)
			if err != nil {
				return ExportDocument{}, nil, err
			}
			candidates, err := s.CallStore.ListCandidates(ctx, userID, req.ID)
			if err != nil {
				return ExportDocument{}, nil, err
			}
			attempts, err := s.CallStore.ListAttemptsByRequest(ctx, userID, req.ID)
			if err != nil {
				return ExportDocument{}, nil, err
			}
			appointments, err := s.CallStore.ListAppointments(ctx, userID)
			if err != nil {
				return ExportDocument{}, nil, err
			}
			exportReq := ExportCallRequest{
				Request: ExportRequest{
					ID: full.ID, CardID: full.CardID, MarketID: full.MarketID, Locale: full.Locale,
					Target: full.Target, CallLanguage: full.CallLanguage,
					ExcludedPracticeIDs: full.ExcludedPracticeIDs, Status: full.Status,
					Outcome: full.Outcome, Attempts: full.Attempts, BlockedReason: full.BlockedReason,
					ConfirmedAt: full.ConfirmedAt, CompletedAt: full.CompletedAt, CancelledAt: full.CancelledAt,
					CreatedAt: full.CreatedAt, UpdatedAt: full.UpdatedAt,
				},
				Candidates:   nonNil(candidates),
				Attempts:     make([]ExportAttempt, 0, len(attempts)),
				Appointments: make([]domain.Appointment, 0),
			}
			for _, attempt := range attempts {
				exportReq.Attempts = append(exportReq.Attempts, ExportAttempt{
					ID: attempt.ID, CandidateID: attempt.CandidateID, PracticeID: attempt.PracticeID,
					AttemptNumber: attempt.AttemptNumber, Status: attempt.Status, Outcome: attempt.Outcome,
					ConnectedAt: attempt.ConnectedAt, RunnerError: attempt.RunnerError,
					TranscriptIncomplete: attempt.TranscriptIncomplete, ScheduledFor: attempt.ScheduledFor,
					StartedAt: attempt.StartedAt, FinishedAt: attempt.FinishedAt,
					CreatedAt: attempt.CreatedAt, UpdatedAt: attempt.UpdatedAt,
				})
			}
			for _, appt := range appointments {
				if appt.RequestID == req.ID {
					exportReq.Appointments = append(exportReq.Appointments, appt)
				}
			}
			doc.CallRequests = append(doc.CallRequests, exportReq)
			if s.Transcript != nil {
				segments, err := s.Transcript.ListTranscriptSegments(ctx, userID, req.ID, now)
				if err != nil {
					return ExportDocument{}, nil, err
				}
				for _, seg := range segments {
					// Third-party (practice) speech is an explicit legal-review item. The
					// reviewed export policy can exclude it without inventing a decision.
					if !s.Policy.Export.IncludeThirdPartySpeech && seg.Speaker == domain.SpeakerPractice {
						continue
					}
					doc.Transcripts = append(doc.Transcripts, ExportTranscriptSegment{
						ID: seg.ID, RequestID: seg.RequestID, CallID: seg.CallID, Seq: seg.Seq,
						Speaker: seg.Speaker, OriginalText: seg.OriginalText,
						OriginalLanguage: seg.OriginalLanguage, TranslatedText: seg.TranslatedText,
						TranslatedLanguage: seg.TranslatedLanguage, TranslationState: seg.TranslationState,
						OccurredAt: seg.OccurredAt, TranslatedAt: seg.TranslatedAt,
					})
				}
			}
		}
	}
	if doc.CallRequests == nil {
		doc.CallRequests = []ExportCallRequest{}
	}
	if doc.CallCards == nil {
		doc.CallCards = []domain.CallCard{}
	}
	if s.Credits != nil {
		purchases, err := s.Credits.Purchases(ctx, userID)
		if err != nil {
			return ExportDocument{}, nil, err
		}
		doc.Purchases = make([]ExportPurchase, 0, len(purchases))
		for _, p := range purchases {
			doc.Purchases = append(doc.Purchases, ExportPurchase{
				ID: string(p.ID), Status: string(p.Status), OfferID: p.OfferID, OfferVersion: p.OfferVersion,
				MarketID: p.MarketID, MarketTimezone: p.MarketTimezone, Credits: p.Credits,
				ValidityMonths: p.ValidityMonths, PriceMinor: p.PriceMinor, Currency: p.Currency,
				TaxTreatment: string(p.TaxTreatment), AmountSubtotalMinor: p.AmountSubtotalMinor,
				AmountTaxMinor: p.AmountTaxMinor, AmountTotalMinor: p.AmountTotalMinor,
				RefundedAmountMinor: p.RefundedAmountMinor, ReceiptURL: p.StripeReceiptURL,
				DisputeStatus: p.StripeDisputeStatus, PaidAt: p.PaidAt,
				CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
			})
		}
		balance, err := s.Credits.Balance(ctx, userID)
		if err != nil {
			return ExportDocument{}, nil, err
		}
		doc.Credits.Available = balance.Available
		doc.Credits.Reserved = balance.Reserved
		doc.Credits.Lots = make([]ExportCreditLot, 0, len(balance.Lots))
		for _, lot := range balance.Lots {
			doc.Credits.Lots = append(doc.Credits.Lots, creditLotExport(lot))
		}
		err = s.Credits.WithCreditTx(ctx, userID, func(tx ports.CreditTx) error {
			entries, err := tx.ListLedger(userID)
			if err != nil {
				return err
			}
			for _, entry := range entries {
				doc.Credits.Ledger = append(doc.Credits.Ledger, ExportLedgerEntry{
					ID: string(entry.ID), LotID: string(entry.LotID),
					PurchaseID: optID(entry.PurchaseID), ReservationID: optID(entry.ReservationID),
					RequestID: optRequestID(entry.RequestID), CallID: optCallID(entry.CallID),
					Kind: string(entry.Kind), Credits: entry.Credits, CreatedAt: entry.CreatedAt,
				})
			}
			reservations, err := tx.ListReservations(userID)
			if err != nil {
				return err
			}
			for _, r := range reservations {
				doc.Credits.Reservations = append(doc.Credits.Reservations, ExportReservation{
					ID: string(r.ID), LotID: string(r.LotID), RequestID: string(r.RequestID),
					CallID: optCallID(r.CallID), Credits: r.Credits, State: r.State,
					ReservedAt: r.ReservedAt, ConsumedAt: r.ConsumedAt, ReleasedAt: r.ReleasedAt,
				})
			}
			return nil
		})
		if err != nil {
			return ExportDocument{}, nil, err
		}
	}
	if doc.Purchases == nil {
		doc.Purchases = []ExportPurchase{}
	}
	if doc.Credits.Lots == nil {
		doc.Credits.Lots = []ExportCreditLot{}
	}
	if doc.Credits.Ledger == nil {
		doc.Credits.Ledger = []ExportLedgerEntry{}
	}
	if doc.Credits.Reservations == nil {
		doc.Credits.Reservations = []ExportReservation{}
	}
	doc.SupportRequests = []ExportSupportRequest{}
	if s.Policy.Export.IncludeSupportRequests && s.Support != nil {
		requests, err := s.Support.ListSupportRequestsForUser(ctx, userID, 100000)
		if err != nil {
			return ExportDocument{}, nil, err
		}
		for _, req := range requests {
			doc.SupportRequests = append(doc.SupportRequests, ExportSupportRequest{
				ID: req.ID, ReceiptReference: req.ReceiptReference, Category: req.Category,
				Status: req.Status, Source: req.Source, Message: req.Message,
				CreatedAt: req.CreatedAt, UpdatedAt: req.UpdatedAt, ClosedAt: req.ClosedAt,
				LastReasonCode: req.LastReasonCode,
			})
		}
	}
	doc.SupportAudit = []ExportSupportAudit{}
	if s.Policy.Export.IncludeSupportAuditSummaries && s.Support != nil {
		events, err := s.Support.ListOperatorAuditForUser(ctx, userID, 100000)
		if err != nil {
			return ExportDocument{}, nil, err
		}
		for _, event := range events {
			doc.SupportAudit = append(doc.SupportAudit, ExportSupportAudit{
				OccurredAt: event.OccurredAt, Action: event.Action, SubjectType: event.SubjectType,
				Outcome: event.Outcome, ActorRole: event.ActorRole,
			})
		}
		requestEvents, err := s.Support.ListSupportRequestEventsForUser(ctx, userID, 100000)
		if err != nil {
			return ExportDocument{}, nil, err
		}
		for _, event := range requestEvents {
			doc.SupportAudit = append(doc.SupportAudit, ExportSupportAudit{
				OccurredAt: event.CreatedAt, Action: event.Action,
				SubjectType: domain.SupportSubjectSupportRequest, Outcome: "allowed",
				ActorRole: event.ActorKind,
			})
		}
	}
	counts["account"] = 1
	counts["legal_acceptances"] = len(doc.Legal)
	counts["notification_events"] = len(doc.Notifications.Events)
	counts["in_app_notifications"] = len(doc.Notifications.InApp)
	counts["call_cards"] = len(doc.CallCards)
	counts["call_requests"] = len(doc.CallRequests)
	counts["transcripts"] = len(doc.Transcripts)
	counts["purchases"] = len(doc.Purchases)
	counts["credit_lots"] = len(doc.Credits.Lots)
	counts["credit_ledger_entries"] = len(doc.Credits.Ledger)
	counts["credit_reservations"] = len(doc.Credits.Reservations)
	counts["support_requests"] = len(doc.SupportRequests)
	counts["support_audit"] = len(doc.SupportAudit)
	return doc, counts, nil
}

func creditLotExport(b domain.CreditLotBalance) ExportCreditLot {
	return ExportCreditLot{
		ID: string(b.Lot.ID), PurchaseID: optID(b.Lot.PurchaseID), Source: string(b.Lot.Source),
		OfferID: b.Lot.OfferID, OfferVersion: b.Lot.OfferVersion, MarketID: b.Lot.MarketID,
		MarketTimezone: b.Lot.MarketTimezone, CreditsGranted: b.CreditsGranted,
		Available: b.Available, Reserved: b.Reserved, ExpiresAt: b.Lot.ExpiresAt,
		State: b.State, CreatedAt: b.Lot.CreatedAt,
	}
}

func nonNil[T any](in []T) []T {
	if in == nil {
		return []T{}
	}
	return in
}

func optID[T ~string](in *T) *string {
	if in == nil {
		return nil
	}
	v := string(*in)
	return &v
}

func optRequestID(in *domain.CallRequestID) *string { return optID(in) }
func optCallID(in *domain.CallID) *string           { return optID(in) }
