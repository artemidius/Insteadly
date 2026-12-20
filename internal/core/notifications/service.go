// Package notifications is the Stage 5A durable notification module. Events are
// derived by idempotent sweeps over committed call-request and credit-ledger state; it
// never transacts inside call/credit finalization and never stores or logs health,
// card, transcript, practice, doctor, appointment or reason content.
package notifications

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/metrics"
	"github.com/artemidius/insteadly/internal/core/ports"
)

const (
	MaxAttempts          = 5
	BaseBackoff          = time.Minute
	MaxBackoff           = 6 * time.Hour
	ClaimBatch           = 20
	DispatcherLease      = time.Minute
	sourceCallFacts      = "call_outcome"
	sourceCreditFacts    = "credit_expired"
	sourceWithdrawalIn   = "withdrawal_received"
	sourceWithdrawalDone = "withdrawal_status"
	// sourceCreditEnabled stores the enablement time used to exclude lots whose expiry
	// predates notifications. It is a cursor, not a notification source.
	sourceCreditEnabled = "credit_expiry_enabled"
)

var (
	// ErrInvalidUnsubscribeToken is returned for missing, tampered or unknown tokens.
	ErrInvalidUnsubscribeToken = errors.New("notifications: invalid unsubscribe token")
	// ErrNotUnsubscribable is returned for a required confirmation category.
	ErrNotUnsubscribable = errors.New("notifications: category is not optional")
)

// ExpiryExpirer is the narrow existing credit-expiry surface wired only when a
// positive interval is configured.
type ExpiryExpirer interface {
	ExpireDueAll(ctx context.Context) (int, error)
}

// Service owns the sweeps, preferences, in-app reads and the email worker.
type Service struct {
	Store           ports.NotificationStore
	Source          ports.NotificationSource
	Auth            ports.AuthStore
	Sender          ports.EmailSender
	Policy          Policy
	EmailFrom       string
	HashKey         string
	PublicOrigin    string
	ReviewedLocales []string
	DefaultLocale   string
	Expiry          ExpiryExpirer
	ExpiryInterval  time.Duration
	Tick            time.Duration
	WorkerID        string
	Now             func() time.Time
	Metrics         *metrics.Registry
	Log             *slog.Logger
	// Gate is the in-memory production approval gate, nil outside an approved
	// production composition. It is never a bypass flag.
	Gate *ProductionGate

	startMu sync.Mutex
	started bool
	closed  bool
	cancel  context.CancelFunc
	done    chan struct{}

	enableMu     sync.Mutex
	enableAt     time.Time
	enableSynced bool
}

// PreferenceResult is the owner preference projection plus whether email delivery is
// available. It never exposes provider configuration or secrets.
type PreferenceResult struct {
	Preference      domain.NotificationPreference `json:"preference"`
	EmailAvailable  bool                          `json:"email_available"`
	ReviewedLocales []string                      `json:"reviewed_locales,omitempty"`
	Categories      []CategoryPreference          `json:"categories,omitempty"`
}

// CategoryPreference is the owner-visible classification and effective channel choice.
// Required confirmations are marked so a preference UI cannot present them as optional.
type CategoryPreference struct {
	Kind           string `json:"kind"`
	Classification string `json:"classification"`
	Email          bool   `json:"email"`
	InApp          bool   `json:"in_app"`
}

// CategoryPreferenceInput updates one policy category's optional channels.
type CategoryPreferenceInput struct {
	Kind  string `json:"kind"`
	Email bool   `json:"email"`
	InApp bool   `json:"in_app"`
}

// SavePreferenceInput carries the legacy booleans plus a requested locale. When
// Categories is non-empty it is the authoritative per-category update; otherwise the
// four legacy booleans keep applying to call_outcome and both legacy credit kinds.
type SavePreferenceInput struct {
	Locale            string                    `json:"locale"`
	CallOutcomesEmail bool                      `json:"call_outcomes_email"`
	CallOutcomesInApp bool                      `json:"call_outcomes_in_app"`
	CreditExpiryEmail bool                      `json:"credit_expiry_email"`
	CreditExpiryInApp bool                      `json:"credit_expiry_in_app"`
	Categories        []CategoryPreferenceInput `json:"categories,omitempty"`
}

// NotificationPage is an owner list page. Cursor is the last returned in-app ID.
type NotificationPage struct {
	Notifications []domain.InAppNotification `json:"notifications"`
	NextCursor    string                     `json:"next_cursor,omitempty"`
}

// Status is PII-free outbox/preference state for operator commands.
type Status struct {
	Email   map[domain.EmailOutboxState]int       `json:"email"`
	Oldest  map[domain.EmailOutboxState]time.Time `json:"oldest,omitempty"`
	Pending int                                   `json:"pending"`
}

func (s *Service) now() time.Time {
	if s != nil && s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func (s *Service) log() *slog.Logger {
	if s != nil && s.Log != nil {
		return s.Log
	}
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func (s *Service) defaultLocale() string {
	if loc := strings.TrimSpace(s.DefaultLocale); loc != "" {
		return loc
	}
	return "en"
}

func (s *Service) localeReviewed(locale string) bool {
	locale = strings.ToLower(strings.TrimSpace(locale))
	if locale == "" {
		return false
	}
	if len(s.ReviewedLocales) == 0 {
		return locale == s.defaultLocale()
	}
	for _, l := range s.ReviewedLocales {
		if strings.EqualFold(strings.TrimSpace(l), locale) {
			return true
		}
	}
	return false
}

// EmailAvailable reports whether an email sender is wired (log, the development Resend
// adapter or a test fake). Production composition still requires the approval/legal
// gates before a sender is wired.
func (s *Service) EmailAvailable() bool { return s != nil && s.Sender != nil }

// Start runs the dispatcher/email loop until Close or context cancellation. It is
// idempotent. Notifications are only composed when enabled with a valid policy.
func (s *Service) Start(ctx context.Context) {
	if s == nil {
		return
	}
	s.startMu.Lock()
	defer s.startMu.Unlock()
	if s.started || s.closed {
		return
	}
	s.started = true
	// Record enablement and the source cursor at start, not at the first tick. A failed
	// store sync retains this timestamp and is retried by the first loop pass, so the
	// window between Start and a later successful sync is never skipped.
	s.enableMu.Lock()
	s.enableAt = s.now()
	s.enableSynced = false
	s.enableMu.Unlock()
	if err := s.syncEnablementForRun(ctx, s.enableAt); err != nil && ctx.Err() == nil {
		s.log().Warn("notification enablement sync failed; retrying with start timestamp", "error_class", safeErrorClass(err))
	}
	loopCtx, cancel := context.WithCancel(ctx)
	s.cancel = cancel
	s.done = make(chan struct{})
	go func() {
		defer close(s.done)
		tick := s.Tick
		if tick <= 0 {
			tick = 30 * time.Second
		}
		ticker := time.NewTicker(tick)
		defer ticker.Stop()
		for {
			select {
			case <-loopCtx.Done():
				return
			case <-ticker.C:
				if err := s.RunOnce(loopCtx); err != nil && loopCtx.Err() == nil {
					s.log().Warn("notification tick failed", "error_class", safeErrorClass(err))
				}
			}
		}
	}()
}

// Close stops the loop and waits for the current tick to finish. Leases expire on
// their own after a crash; a graceful stop releases the dispatcher lease best effort.
func (s *Service) Close(ctx context.Context) error {
	if s == nil {
		return nil
	}
	s.startMu.Lock()
	if !s.started || s.closed {
		s.closed = true
		s.startMu.Unlock()
		return nil
	}
	s.closed = true
	cancel := s.cancel
	done := s.done
	s.startMu.Unlock()
	if cancel != nil {
		cancel()
	}
	if done != nil {
		select {
		case <-done:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}

// RunOnce performs one bounded expiry sweep (when configured), source sweep and email
// delivery pass under a singleton dispatcher lease. All stages are idempotent.
func (s *Service) RunOnce(ctx context.Context) error {
	if s == nil || s.Store == nil || s.Source == nil {
		return errors.New("notifications: service is not configured")
	}
	now := s.now()
	owner := s.workerID()
	claimed, err := s.Store.ClaimNotificationDispatchLease(ctx, owner, now, now.Add(DispatcherLease))
	if err != nil {
		return err
	}
	if !claimed {
		return nil
	}
	defer func() {
		_ = s.Store.ReleaseNotificationDispatchLease(context.Background(), owner)
	}()
	// Enablement state and the source cursor are synchronized before any sweep. A
	// disabled/re-enabled trigger restarts at its enablement time and never backfills.
	if err := s.syncEnablementForRun(ctx, now); err != nil {
		return err
	}
	if s.creditExpiryEnabled() {
		if err := s.initWatermark(ctx, sourceCreditEnabled, now); err != nil {
			return err
		}
		if _, err := s.Expiry.ExpireDueAll(ctx); err != nil {
			return fmt.Errorf("credit expiry sweep: %w", err)
		}
	}
	if err := s.sweepCallFacts(ctx, now); err != nil {
		return err
	}
	if err := s.sweepWithdrawalFacts(ctx, now); err != nil {
		return err
	}
	if s.creditExpiryEnabled() {
		if err := s.sweepCreditFacts(ctx, now); err != nil {
			return err
		}
		if err := s.sweepReminders(ctx, now); err != nil {
			return err
		}
	}
	if err := s.applyPendingEmailFeedback(ctx, now, 100); err != nil {
		return err
	}
	if _, err := s.deliverDue(ctx, now); err != nil {
		return err
	}
	s.recordOutboxMetrics(ctx, now)
	return nil
}

// recordOutboxMetrics publishes the pending count and oldest pending age using fixed
// state labels only. It is best-effort; failures are ignored.
func (s *Service) recordOutboxMetrics(ctx context.Context, now time.Time) {
	if s.Metrics == nil {
		return
	}
	counts, err := s.Store.EmailOutboxCounts(ctx)
	if err == nil {
		pending := counts[domain.EmailPending] + counts[domain.EmailSending] + counts[domain.EmailRetry]
		s.Metrics.Set("insteadly_email_outbox_pending", nil, float64(pending))
	}
	oldest, err := s.Store.EmailOutboxOldest(ctx)
	if err == nil {
		var maxAge float64
		for _, state := range []domain.EmailOutboxState{domain.EmailPending, domain.EmailSending, domain.EmailRetry} {
			at, ok := oldest[state]
			if !ok || at.IsZero() {
				continue
			}
			age := now.Sub(at).Seconds()
			if age < 0 {
				age = 0
			}
			if age > maxAge {
				maxAge = age
			}
		}
		s.Metrics.Set("insteadly_email_outbox_oldest_age_seconds", nil, maxAge)
	}
}

func (s *Service) recordEmail(kind domain.NotificationKind, result string) {
	if s.Metrics != nil {
		s.Metrics.Inc("insteadly_email_deliveries_total", map[string]string{"kind": string(kind), "result": result})
	}
}

// creditExpiryEnabled gates both credit_expired and reminder derivation. A periodic
// expiry interval is required; without it no expiry fact is claimed even when a
// reviewed reminder lead is present.
func (s *Service) creditExpiryEnabled() bool {
	return s != nil && s.Expiry != nil && s.ExpiryInterval > 0
}

func (s *Service) workerID() string {
	if s.WorkerID != "" {
		return s.WorkerID
	}
	return "insteadly-notify"
}

// syncEnablementForRun preserves the Start timestamp until the initial enablement
// sync succeeds. Subsequent calls use the current tick time to detect disabled/re-enabled
// triggers. This makes a failed Start sync retry at the original enablement time rather
// than reopening a gap on the first tick.
func (s *Service) syncEnablementForRun(ctx context.Context, now time.Time) error {
	s.enableMu.Lock()
	defer s.enableMu.Unlock()
	effective := now
	if !s.enableSynced && !s.enableAt.IsZero() {
		effective = s.enableAt
	}
	if err := s.syncEnablement(ctx, effective); err != nil {
		return err
	}
	s.enableSynced = true
	return nil
}

// syncEnablement records the current policy's trigger enablement. The store atomically
// resets a trigger's source cursor on first enablement or re-enablement, so the period
// while the trigger was disabled is never swept/backfilled. Call/credit legacy
// categories and confirmation triggers are tracked separately.
func (s *Service) syncEnablement(ctx context.Context, now time.Time) error {
	type enablement struct {
		marker  string
		source  string
		enabled bool
	}
	_, callEnabled := s.Policy.Category(domain.NotificationCallOutcome)
	_, creditEnabled := s.Policy.Category(domain.NotificationCreditExpired)
	items := []enablement{
		{marker: "enable:call_outcome", source: sourceCallFacts, enabled: callEnabled},
		{marker: "enable:credit_expired", source: sourceCreditFacts, enabled: creditEnabled},
		{
			marker: "enable:trigger:" + ConfirmationTriggerWithdrawalReceived, source: sourceWithdrawalIn,
			enabled: s.Policy.HasConfirmationTrigger(ConfirmationTriggerWithdrawalReceived),
		},
		{
			marker: "enable:trigger:" + ConfirmationTriggerWithdrawalStatus, source: sourceWithdrawalDone,
			enabled: s.Policy.HasConfirmationTrigger(ConfirmationTriggerWithdrawalStatus),
		},
	}
	for _, item := range items {
		if err := s.Store.SyncSourceEnablement(ctx, item.marker, item.source, item.enabled, now); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) initWatermark(ctx context.Context, source string, now time.Time) error {
	_, ok, err := s.Store.GetSourceWatermark(ctx, source)
	if err != nil {
		return err
	}
	if ok {
		return nil
	}
	return s.Store.InitSourceWatermark(ctx, source, now)
}

// SweepFacts runs only the source sweeps (used by tests and the loop). It initializes
// missing watermarks to the current time so historical terminal state is not backfilled.
func (s *Service) SweepFacts(ctx context.Context) error {
	if s == nil || s.Store == nil || s.Source == nil {
		return errors.New("notifications: service is not configured")
	}
	now := s.now()
	if err := s.syncEnablementForRun(ctx, now); err != nil {
		return err
	}
	if s.creditExpiryEnabled() {
		if err := s.initWatermark(ctx, sourceCreditEnabled, now); err != nil {
			return err
		}
	}
	if err := s.sweepCallFacts(ctx, now); err != nil {
		return err
	}
	if err := s.sweepWithdrawalFacts(ctx, now); err != nil {
		return err
	}
	if s.creditExpiryEnabled() {
		if err := s.sweepCreditFacts(ctx, now); err != nil {
			return err
		}
		return s.sweepReminders(ctx, now)
	}
	return nil
}

func (s *Service) sweepCallFacts(ctx context.Context, now time.Time) error {
	wm, ok, err := s.Store.GetSourceWatermark(ctx, sourceCallFacts)
	if err != nil {
		return err
	}
	if !ok {
		return nil
	}
	facts, err := s.Source.ListCompletedCallOutcomeFacts(ctx, wm.At, wm.ID, now, 100)
	if err != nil {
		return err
	}
	for _, fact := range facts {
		if fact.Outcome == domain.NotifyOutcomeAborted && fact.AbortSource == string(domain.AbortConsumer) {
			if err := s.Store.SetSourceWatermark(ctx, sourceCallFacts, fact.CompletedAt, fact.RequestID); err != nil {
				return err
			}
			continue
		}
		event := domain.NotificationEvent{
			ID: domain.NewNotificationEventID(), UserID: fact.UserID,
			Kind: domain.NotificationCallOutcome, SubjectType: domain.NotificationSubjectCallRequest,
			SubjectID: fact.RequestID, Outcome: fact.Outcome, OccurredAt: fact.CompletedAt,
			CreatedAt: now, DedupeKey: "call_outcome:" + fact.RequestID,
		}
		if _, err := s.enqueue(ctx, event); err != nil {
			return err
		}
		if err := s.Store.SetSourceWatermark(ctx, sourceCallFacts, fact.CompletedAt, fact.RequestID); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) sweepCreditFacts(ctx context.Context, now time.Time) error {
	wm, ok, err := s.Store.GetSourceWatermark(ctx, sourceCreditFacts)
	if err != nil {
		return err
	}
	if !ok {
		return nil
	}
	cutoff, hasCutoff, err := s.Store.GetSourceWatermark(ctx, sourceCreditEnabled)
	if err != nil {
		return err
	}
	facts, err := s.Source.ListCreditExpiryFacts(ctx, wm.At, wm.ID, now, 100)
	if err != nil {
		return err
	}
	for _, fact := range facts {
		if hasCutoff && !fact.ExpiresAt.After(cutoff.At) {
			// The lot expired before notifications were enabled; it is an old historical
			// fact, never a new notification. The cursor still advances past it.
			if err := s.Store.SetSourceWatermark(ctx, sourceCreditFacts, fact.OccurredAt, fact.LedgerEntryID); err != nil {
				return err
			}
			continue
		}
		expires := fact.ExpiresAt
		event := domain.NotificationEvent{
			ID: domain.NewNotificationEventID(), UserID: fact.UserID,
			Kind: domain.NotificationCreditExpired, SubjectType: domain.NotificationSubjectCreditLot,
			SubjectID: fact.LotID, CreditExpiresAt: &expires, OccurredAt: fact.OccurredAt,
			CreatedAt: now, DedupeKey: "credit_expired:" + fact.LotID,
		}
		if _, err := s.enqueue(ctx, event); err != nil {
			return err
		}
		if err := s.Store.SetSourceWatermark(ctx, sourceCreditFacts, fact.OccurredAt, fact.LedgerEntryID); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) sweepReminders(ctx context.Context, now time.Time) error {
	if s.Policy.ReminderLead <= 0 {
		return nil
	}
	facts, err := s.Source.ListCreditReminderFacts(ctx, now, s.Policy.ReminderLead, 100)
	if err != nil {
		return err
	}
	for _, fact := range facts {
		expires := fact.ExpiresAt
		event := domain.NotificationEvent{
			ID: domain.NewNotificationEventID(), UserID: fact.UserID,
			Kind: domain.NotificationCreditExpiring, SubjectType: domain.NotificationSubjectCreditLot,
			SubjectID: fact.LotID, CreditExpiresAt: &expires, OccurredAt: now,
			CreatedAt: now, DedupeKey: fmt.Sprintf("credit_expiring:%s:%d", fact.LotID, fact.ExpiresAt.Unix()),
		}
		if _, err := s.enqueue(ctx, event); err != nil {
			return err
		}
	}
	return nil
}

// sweepWithdrawalFacts derives only the confirmation triggers and statuses approved in
// the validated catalog. It never runs inside the withdrawal transaction. Watermarks
// start at trigger enablement; a status/time that the catalog does not approve is
// skipped, a not-yet-due status leaves the cursor for the next pass, and replays or
// later status changes cannot duplicate the fixed dedupe keys.
func (s *Service) sweepWithdrawalFacts(ctx context.Context, now time.Time) error {
	if entry, ok := s.Policy.ConfirmationFor(ConfirmationTriggerWithdrawalReceived, ""); ok {
		wm, exists, err := s.Store.GetSourceWatermark(ctx, sourceWithdrawalIn)
		if err != nil {
			return err
		}
		if exists {
			facts, err := s.Source.ListWithdrawalReceivedFacts(ctx, wm.At, wm.ID, now, 100)
			if err != nil {
				return err
			}
			for _, fact := range facts {
				if fact.OccurredAt.After(now.Add(-entry.Delay)) {
					break
				}
				event := domain.NotificationEvent{
					ID: domain.NewNotificationEventID(), UserID: fact.UserID,
					Kind: entry.Kind, SubjectType: domain.NotificationSubjectWithdrawalRequest,
					SubjectID: fact.RequestID, OccurredAt: fact.OccurredAt, CreatedAt: now,
					DedupeKey: "withdrawal_received:" + fact.RequestID,
				}
				if _, err := s.enqueue(ctx, event); err != nil {
					return err
				}
				if err := s.Store.SetSourceWatermark(ctx, sourceWithdrawalIn, fact.OccurredAt, fact.RequestID); err != nil {
					return err
				}
			}
		}
	}
	if s.Policy.HasConfirmationTrigger(ConfirmationTriggerWithdrawalStatus) {
		wm, exists, err := s.Store.GetSourceWatermark(ctx, sourceWithdrawalDone)
		if err != nil {
			return err
		}
		if exists {
			facts, err := s.Source.ListWithdrawalStatusFacts(ctx, wm.At, wm.ID, now, 100)
			if err != nil {
				return err
			}
			for _, fact := range facts {
				entry, ok := s.Policy.ConfirmationFor(ConfirmationTriggerWithdrawalStatus, string(fact.Status))
				if !ok {
					// The approved catalog does not authorize this terminal status.
					if err := s.Store.SetSourceWatermark(ctx, sourceWithdrawalDone, fact.OccurredAt, fact.RequestID); err != nil {
						return err
					}
					continue
				}
				if fact.OccurredAt.After(now.Add(-entry.Delay)) {
					break
				}
				event := domain.NotificationEvent{
					ID: domain.NewNotificationEventID(), UserID: fact.UserID,
					Kind: entry.Kind, SubjectType: domain.NotificationSubjectWithdrawalRequest,
					SubjectID: fact.RequestID, OccurredAt: fact.OccurredAt, CreatedAt: now,
					DedupeKey: "withdrawal_status:" + fact.RequestID,
				}
				if _, err := s.enqueue(ctx, event); err != nil {
					return err
				}
				if err := s.Store.SetSourceWatermark(ctx, sourceWithdrawalDone, fact.OccurredAt, fact.RequestID); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (s *Service) enqueue(ctx context.Context, event domain.NotificationEvent) (bool, error) {
	pref, err := s.effectivePreference(ctx, event.UserID)
	if err != nil {
		return false, err
	}
	channels := ports.NotificationChannels{}
	if _, ok := s.Policy.Category(event.Kind); ok {
		channels.InApp = s.inAppEnabled(pref, event.Kind)
		channels.Email = s.emailEnabled(pref, event.Kind) && s.EmailAvailable()
	}
	created, err := s.Store.EnqueueNotification(ctx, event, channels)
	if err != nil {
		return false, err
	}
	if created && s.Metrics != nil {
		s.Metrics.Inc("insteadly_notification_events_total", map[string]string{"kind": string(event.Kind)})
		if event.Kind == domain.NotificationCreditExpired {
			s.Metrics.Inc("insteadly_credit_expiry_total", nil)
		}
	}
	return created, nil
}

// EffectivePreference returns the saved row or the reviewed policy defaults.
func (s *Service) EffectivePreference(ctx context.Context, userID domain.UserID) (domain.NotificationPreference, error) {
	return s.effectivePreference(ctx, userID)
}

func (s *Service) effectivePreference(ctx context.Context, userID domain.UserID) (domain.NotificationPreference, error) {
	pref, hadRow, err := s.Store.GetNotificationPreference(ctx, userID)
	if err != nil {
		return domain.NotificationPreference{}, err
	}
	if !hadRow {
		pref = domain.NotificationPreference{UserID: userID, Locale: s.defaultLocale()}
	}
	if !s.localeReviewed(pref.Locale) {
		pref.Locale = s.defaultLocale()
	}
	if pref.CategoryPreferences == nil {
		pref.CategoryPreferences = map[string]domain.NotificationCategoryPreference{}
	}
	// The map is authoritative. Older rows only carry the four legacy booleans; fill
	// missing entries from those once so call_outcome and the two credit kinds are
	// independently addressable without losing the saved legacy choice.
	for _, kind := range knownKinds {
		if _, exists := pref.CategoryPreferences[string(kind)]; exists {
			continue
		}
		category, ok := s.Policy.Category(kind)
		if !ok {
			continue
		}
		choice := domain.NotificationCategoryPreference{Email: category.Email, InApp: category.InApp}
		if hadRow {
			switch kind {
			case domain.NotificationCallOutcome:
				choice = domain.NotificationCategoryPreference{Email: pref.CallOutcomesEmail, InApp: pref.CallOutcomesInApp}
			case domain.NotificationCreditExpiring, domain.NotificationCreditExpired:
				choice = domain.NotificationCategoryPreference{Email: pref.CreditExpiryEmail, InApp: pref.CreditExpiryInApp}
			}
		}
		pref.CategoryPreferences[string(kind)] = choice
	}
	syncLegacyPreferenceFields(&pref)
	return pref, nil
}

// syncLegacyPreferenceFields keeps the four compatibility booleans as projections of
// the authoritative per-category map. Credit expiry remains a legacy shared projection:
// it is on only when both independently controlled credit categories are on.
func syncLegacyPreferenceFields(pref *domain.NotificationPreference) {
	if pref == nil {
		return
	}
	if pref.CategoryPreferences == nil {
		return
	}
	if choice, ok := pref.CategoryPreferences[string(domain.NotificationCallOutcome)]; ok {
		pref.CallOutcomesEmail, pref.CallOutcomesInApp = choice.Email, choice.InApp
	}
	expiring, expiringOK := pref.CategoryPreferences[string(domain.NotificationCreditExpiring)]
	expired, expiredOK := pref.CategoryPreferences[string(domain.NotificationCreditExpired)]
	if expiringOK && expiredOK {
		pref.CreditExpiryEmail = expiring.Email && expired.Email
		pref.CreditExpiryInApp = expiring.InApp && expired.InApp
	} else if expiringOK {
		pref.CreditExpiryEmail, pref.CreditExpiryInApp = expiring.Email, expiring.InApp
	} else if expiredOK {
		pref.CreditExpiryEmail, pref.CreditExpiryInApp = expired.Email, expired.InApp
	}
}

// channelChoice applies the approved classification: required confirmations use the
// policy channel defaults and ignore preferences; optional categories are
// preference-controlled.
func (s *Service) channelChoice(pref domain.NotificationPreference, kind domain.NotificationKind) (Category, bool, bool, bool) {
	category, ok := s.Policy.Category(kind)
	if !ok {
		return Category{}, false, false, false
	}
	if category.Classification == RequiredConfirmation {
		return category, true, category.Email, category.InApp
	}
	if choice, found := pref.CategoryPreferences[string(kind)]; found {
		return category, true, choice.Email, choice.InApp
	}
	return category, true, category.Email, category.InApp
}

func (s *Service) emailEnabled(pref domain.NotificationPreference, kind domain.NotificationKind) bool {
	_, ok, email, _ := s.channelChoice(pref, kind)
	return ok && email
}

func (s *Service) inAppEnabled(pref domain.NotificationPreference, kind domain.NotificationKind) bool {
	_, ok, _, inApp := s.channelChoice(pref, kind)
	return ok && inApp
}

// Categories returns the effective policy categories in the fixed kind order.
func (s *Service) Categories(ctx context.Context, userID domain.UserID) ([]CategoryPreference, error) {
	pref, err := s.effectivePreference(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := make([]CategoryPreference, 0, len(knownKinds))
	for _, kind := range knownKinds {
		category, ok, email, inApp := s.channelChoice(pref, kind)
		if !ok {
			continue
		}
		out = append(out, CategoryPreference{
			Kind: string(kind), Classification: string(category.Classification), Email: email, InApp: inApp,
		})
	}
	return out, nil
}

// Preferences returns the owner's effective preference and email availability.
func (s *Service) Preferences(ctx context.Context, userID domain.UserID) (PreferenceResult, error) {
	pref, err := s.effectivePreference(ctx, userID)
	if err != nil {
		return PreferenceResult{}, err
	}
	result := PreferenceResult{Preference: pref, EmailAvailable: s.EmailAvailable()}
	categories, err := s.Categories(ctx, userID)
	if err != nil {
		return PreferenceResult{}, err
	}
	result.Categories = categories
	if s.localeReviewed(s.defaultLocale()) {
		result.ReviewedLocales = append([]string(nil), s.ReviewedLocales...)
		if len(result.ReviewedLocales) == 0 {
			result.ReviewedLocales = []string{s.defaultLocale()}
		}
	}
	return result, nil
}

// SavePreference stores all four booleans and a reviewed locale. Unknown locales fall
// back to the reviewed default. Turning an email category off cancels queued mail.
func (s *Service) SavePreference(ctx context.Context, userID domain.UserID, in SavePreferenceInput) (domain.NotificationPreference, error) {
	locale := strings.ToLower(strings.TrimSpace(in.Locale))
	if !s.localeReviewed(locale) {
		locale = s.defaultLocale()
	}
	now := s.now()
	existing, err := s.effectivePreference(ctx, userID)
	if err != nil {
		return domain.NotificationPreference{}, err
	}
	if existing.CategoryPreferences == nil {
		existing.CategoryPreferences = map[string]domain.NotificationCategoryPreference{}
	}
	if len(in.Categories) > 0 {
		for _, update := range in.Categories {
			kind := domain.NotificationKind(strings.TrimSpace(update.Kind))
			category, ok := s.Policy.Category(kind)
			if !ok {
				return domain.NotificationPreference{}, ports.ErrInvalidInput
			}
			// Required confirmations are not preference-controlled; accepting their
			// current effective values from a full-page save is harmless, but a client
			// cannot turn them off.
			if category.Classification != OptionalService {
				continue
			}
			existing.CategoryPreferences[string(kind)] = domain.NotificationCategoryPreference{
				Email: update.Email, InApp: update.InApp,
			}
		}
	} else {
		existing.CategoryPreferences[string(domain.NotificationCallOutcome)] = domain.NotificationCategoryPreference{
			Email: in.CallOutcomesEmail, InApp: in.CallOutcomesInApp,
		}
		credit := domain.NotificationCategoryPreference{Email: in.CreditExpiryEmail, InApp: in.CreditExpiryInApp}
		existing.CategoryPreferences[string(domain.NotificationCreditExpiring)] = credit
		existing.CategoryPreferences[string(domain.NotificationCreditExpired)] = credit
	}
	pref := existing
	pref.UserID = userID
	pref.Locale = locale
	pref.UpdatedAt = now
	syncLegacyPreferenceFields(&pref)
	if err := s.Store.SaveNotificationPreference(ctx, pref); err != nil {
		return domain.NotificationPreference{}, err
	}
	var cancelledKinds []domain.NotificationKind
	for _, kind := range knownKinds {
		if _, ok := s.Policy.Category(kind); !ok {
			continue
		}
		if !s.emailEnabled(pref, kind) {
			cancelledKinds = append(cancelledKinds, kind)
		}
	}
	if len(cancelledKinds) > 0 {
		if _, err := s.Store.CancelPendingEmailsForUserKinds(ctx, userID, cancelledKinds, now); err != nil {
			return domain.NotificationPreference{}, err
		}
	}
	return pref, nil
}

// List returns the owner in-app notifications newest first.
func (s *Service) List(ctx context.Context, userID domain.UserID, limit int, cursor string) (NotificationPage, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	items, next, err := s.Store.ListInAppNotifications(ctx, userID, limit, cursor)
	if err != nil {
		return NotificationPage{}, err
	}
	return NotificationPage{Notifications: items, NextCursor: next}, nil
}

// MarkRead is owner-scoped and idempotent; another user's/unknown ID is ErrNotFound.
func (s *Service) MarkRead(ctx context.Context, userID domain.UserID, id string) (domain.InAppNotification, error) {
	return s.Store.MarkInAppNotificationRead(ctx, userID, strings.TrimSpace(id), s.now())
}

// CancelForUser cancels queued email for an incident/account-containment action.
func (s *Service) CancelForUser(ctx context.Context, userID domain.UserID) (int, error) {
	return s.Store.CancelPendingEmailsForUser(ctx, userID, s.now())
}

// Status returns PII-free state counts.
func (s *Service) Status(ctx context.Context) (Status, error) {
	counts, err := s.Store.EmailOutboxCounts(ctx)
	if err != nil {
		return Status{}, err
	}
	oldest, err := s.Store.EmailOutboxOldest(ctx)
	if err != nil {
		return Status{}, err
	}
	status := Status{Email: counts, Oldest: oldest}
	for state, n := range counts {
		if state == domain.EmailPending || state == domain.EmailRetry || state == domain.EmailSending {
			status.Pending += n
		}
	}
	return status, nil
}

// RecipientHash is the keyed HMAC of the normalized address. The raw address is never
// stored in the outbox, suppression table or logs.
func (s *Service) RecipientHash(email string) string {
	mac := hmac.New(sha256.New, []byte(s.HashKey))
	_, _ = mac.Write([]byte(strings.ToLower(strings.TrimSpace(email))))
	return hex.EncodeToString(mac.Sum(nil))
}

// deliverDue claims due outbox rows and sends them with re-checks at send time.
func (s *Service) deliverDue(ctx context.Context, now time.Time) (int, error) {
	if s.Sender == nil || s.Auth == nil {
		return 0, nil
	}
	owner := s.workerID()
	items, err := s.Store.ClaimEmailOutbox(ctx, now, now.Add(DispatcherLease), owner, ClaimBatch, MaxAttempts)
	if err != nil {
		return 0, err
	}
	sent := 0
	for _, item := range items {
		done, err := s.deliverOne(ctx, item, owner, now)
		if err != nil {
			return sent, err
		}
		if done {
			sent++
		}
	}
	return sent, nil
}

// renderEmail applies the approved template and, for an optional versioned category,
// adds the signed preference/unsubscribe link plus RFC 8058 headers. The legacy
// development/test template keeps its previous behavior.
func (s *Service) renderEmail(userID domain.UserID, kind domain.NotificationKind) (subject, text string, headers map[string]string, ok bool) {
	category, ok := s.Policy.Category(kind)
	if !ok {
		return "", "", nil, false
	}
	template, ok := s.Policy.Template(kind)
	if !ok {
		return "", "", nil, false
	}
	base := strings.TrimRight(strings.TrimSpace(s.PublicOrigin), "/")
	if len(s.Policy.Templates) == 0 {
		subject, text, ok = messageFor(kind, base)
		return subject, text, nil, ok
	}
	subject = template.Subject
	text = strings.ReplaceAll(template.Text, "{{app_origin}}", base)
	if category.Classification == OptionalService {
		token, err := s.UnsubscribeToken(userID, kind)
		if err != nil {
			return "", "", nil, false
		}
		unsubscribeURL := base + "/unsubscribe?token=" + url.QueryEscape(token)
		text = strings.ReplaceAll(text, "{{unsubscribe_url}}", unsubscribeURL)
		headers = map[string]string{
			"List-Unsubscribe":      "<" + unsubscribeURL + ">",
			"List-Unsubscribe-Post": "List-Unsubscribe=One-Click",
		}
	}
	return subject, text, headers, true
}

// UnsubscribeToken returns an opaque, authenticated token for one optional category.
// The token encrypts the internal user/category reference with AES-GCM under a key
// derived from the existing email hash secret; no raw user ID, email address or content
// appears in the URL. A tampered, truncated or required-category token is rejected.
func (s *Service) UnsubscribeToken(userID domain.UserID, kind domain.NotificationKind) (string, error) {
	category, ok := s.Policy.Category(kind)
	if !ok {
		return "", ErrInvalidUnsubscribeToken
	}
	if category.Classification != OptionalService {
		return "", ErrNotUnsubscribable
	}
	if s == nil || strings.TrimSpace(s.HashKey) == "" || strings.TrimSpace(string(userID)) == "" {
		return "", errors.New("notifications: unsubscribe signing material is unavailable")
	}
	key := sha256.Sum256([]byte("insteadly-unsubscribe-v1:" + s.HashKey))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return "", err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	plaintext, err := json.Marshal(struct {
		UserID string `json:"u"`
		Kind   string `json:"k"`
	}{string(userID), string(kind)})
	if err != nil {
		return "", err
	}
	sealed := make([]byte, 0, len(nonce)+len(plaintext)+aead.Overhead())
	sealed = append(sealed, nonce...)
	sealed = aead.Seal(sealed, nonce, plaintext, []byte("insteadly-unsubscribe-v1"))
	return base64.RawURLEncoding.EncodeToString(sealed), nil
}

func (s *Service) parseUnsubscribeToken(token string) (domain.UserID, domain.NotificationKind, error) {
	if s == nil || strings.TrimSpace(s.HashKey) == "" {
		return "", "", ErrInvalidUnsubscribeToken
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimSpace(token))
	if err != nil || len(raw) < 12 || len(raw) > 512 {
		return "", "", ErrInvalidUnsubscribeToken
	}
	key := sha256.Sum256([]byte("insteadly-unsubscribe-v1:" + s.HashKey))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return "", "", ErrInvalidUnsubscribeToken
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return "", "", ErrInvalidUnsubscribeToken
	}
	nonce := raw[:aead.NonceSize()]
	plaintext, err := aead.Open(nil, nonce, raw[aead.NonceSize():], []byte("insteadly-unsubscribe-v1"))
	if err != nil {
		return "", "", ErrInvalidUnsubscribeToken
	}
	var payload struct {
		UserID string `json:"u"`
		Kind   string `json:"k"`
	}
	if err := json.Unmarshal(plaintext, &payload); err != nil {
		return "", "", ErrInvalidUnsubscribeToken
	}
	kind := domain.NotificationKind(payload.Kind)
	category, ok := s.Policy.Category(kind)
	if !ok || category.Classification != OptionalService || strings.TrimSpace(payload.UserID) == "" {
		return "", "", ErrInvalidUnsubscribeToken
	}
	return domain.UserID(payload.UserID), kind, nil
}

// UnsubscribeKind validates a token for the GET confirmation page without changing
// any preference.
func (s *Service) UnsubscribeKind(token string) (domain.NotificationKind, error) {
	_, kind, err := s.parseUnsubscribeToken(token)
	return kind, err
}

// Unsubscribe applies the one-click change: email off for that optional category and
// cancellation of queued mail for it. Required confirmations are refused.
func (s *Service) Unsubscribe(ctx context.Context, token string) (domain.NotificationKind, error) {
	userID, kind, err := s.parseUnsubscribeToken(token)
	if err != nil {
		return "", err
	}
	if s.Auth != nil {
		if _, err := s.Auth.GetUser(ctx, userID); err != nil {
			if errors.Is(err, ports.ErrNotFound) {
				return "", ErrInvalidUnsubscribeToken
			}
			return "", err
		}
	}
	pref, err := s.effectivePreference(ctx, userID)
	if err != nil {
		return "", err
	}
	category, _ := s.Policy.Category(kind)
	choice, found := pref.CategoryPreferences[string(kind)]
	if !found {
		choice = domain.NotificationCategoryPreference{Email: category.Email, InApp: category.InApp}
	}
	choice.Email = false
	pref.CategoryPreferences[string(kind)] = choice
	now := s.now()
	pref.UpdatedAt = now
	syncLegacyPreferenceFields(&pref)
	if err := s.Store.SaveNotificationPreference(ctx, pref); err != nil {
		return "", err
	}
	if _, err := s.Store.CancelPendingEmailsForUserKinds(ctx, userID, []domain.NotificationKind{kind}, now); err != nil {
		return "", err
	}
	return kind, nil
}

func (s *Service) deliverOne(ctx context.Context, item domain.EmailOutboxItem, owner string, now time.Time) (bool, error) {
	user, err := s.Auth.GetUser(ctx, item.UserID)
	if err != nil {
		if errors.Is(err, ports.ErrNotFound) {
			if merr := s.Store.MarkEmailSuppressed(ctx, item.ID, owner, "account_missing", now); merr != nil {
				return false, merr
			}
			s.recordEmail(item.Kind, "suppressed")
			return false, nil
		}
		return false, err
	}
	if user.Status != domain.UserActive || !user.EmailVerified || strings.TrimSpace(user.Email) == "" {
		if merr := s.Store.MarkEmailSuppressed(ctx, item.ID, owner, "account_unverified", now); merr != nil {
			return false, merr
		}
		s.recordEmail(item.Kind, "suppressed")
		return false, nil
	}
	pref, err := s.effectivePreference(ctx, item.UserID)
	if err != nil {
		return false, err
	}
	if !s.emailEnabled(pref, item.Kind) {
		if merr := s.Store.MarkEmailCancelled(ctx, item.ID, owner, now); merr != nil {
			return false, merr
		}
		s.recordEmail(item.Kind, "cancelled")
		return false, nil
	}
	recipientHash := s.RecipientHash(user.Email)
	if _, found, err := s.Store.FindEmailSuppression(ctx, recipientHash); err != nil {
		return false, err
	} else if found {
		if merr := s.Store.MarkEmailSuppressed(ctx, item.ID, owner, "recipient_suppressed", now); merr != nil {
			return false, merr
		}
		s.recordEmail(item.Kind, "suppressed")
		return false, nil
	}
	subject, text, headers, ok := s.renderEmail(item.UserID, item.Kind)
	if !ok || subject == "" || strings.TrimSpace(s.EmailFrom) == "" {
		if merr := s.Store.MarkEmailFailed(ctx, item.ID, owner, "template_unavailable", now); merr != nil {
			return false, merr
		}
		s.recordEmail(item.Kind, "failed")
		return false, nil
	}
	sendCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	providerID, sendErr := s.Sender.Send(sendCtx, ports.EmailMessage{
		IdempotencyKey: item.ID, Recipient: user.Email, Subject: subject, Text: text, Headers: headers,
	})
	if sendErr != nil {
		if ports.IsPermanentEmailError(sendErr) || item.Attempts >= MaxAttempts {
			if merr := s.Store.MarkEmailFailed(ctx, item.ID, owner, ports.EmailErrorClass(sendErr), now); merr != nil {
				return false, merr
			}
			s.recordEmail(item.Kind, "failed")
			return false, nil
		}
		if merr := s.Store.MarkEmailRetry(ctx, item.ID, owner, ports.EmailErrorClass(sendErr), now, now.Add(Backoff(item.Attempts))); merr != nil {
			return false, merr
		}
		s.recordEmail(item.Kind, "retry")
		return false, nil
	}
	if strings.TrimSpace(providerID) == "" {
		providerID = "log:" + item.ID
	}
	if err := s.Store.MarkEmailSent(ctx, item.ID, owner, providerID, recipientHash, now); err != nil {
		return false, err
	}
	if err := s.applyPendingFeedbackForProvider(ctx, providerID, now); err != nil {
		return false, err
	}
	s.recordEmail(item.Kind, "sent")
	s.log().Info("notification email sent", "kind", string(item.Kind), "state", "sent")
	return true, nil
}

// Backoff returns exponential backoff starting at one minute, capped at six hours.
func Backoff(attempts int) time.Duration {
	if attempts < 1 {
		attempts = 1
	}
	d := BaseBackoff
	for i := 1; i < attempts; i++ {
		d *= 2
		if d >= MaxBackoff {
			return MaxBackoff
		}
	}
	if d > MaxBackoff {
		return MaxBackoff
	}
	return d
}

// ApplyEmailFeedback maps a signed provider feedback event from a provider message ID
// to a keyed suppression and cancels future sends for that hash. A feedback event that
// arrives before the outbox row stores the provider id/hash is retained as safe pending
// provider-id feedback and applied once the row is linked; no recipient, subject or body
// is stored. Invalid feedback kinds are rejected.
func (s *Service) ApplyEmailFeedback(ctx context.Context, providerMessageID, kind string) error {
	if kind != "bounce" && kind != "complaint" {
		return ports.ErrInvalidInput
	}
	providerID := strings.TrimSpace(providerMessageID)
	if providerID == "" {
		return nil
	}
	now := s.now()
	item, found, err := s.Store.FindEmailByProviderMessageID(ctx, providerID)
	if err != nil {
		return err
	}
	if !found || item.RecipientHash == "" {
		// The provider can deliver a signed feedback event before MarkEmailSent stores
		// the message id and recipient hash. Keep the safe pending record and apply it
		// once the outbox row is linked; never silently drop the suppression.
		return s.Store.RecordPendingEmailFeedback(ctx, providerID, kind, now)
	}
	return s.applyFeedbackForItem(ctx, item, kind, now)
}

func (s *Service) applyFeedbackForItem(ctx context.Context, item domain.EmailOutboxItem, kind string, now time.Time) error {
	if item.RecipientHash == "" {
		return s.Store.RecordPendingEmailFeedback(ctx, item.ProviderMessageID, kind, now)
	}
	if err := s.Store.RecordEmailSuppression(ctx, domain.EmailSuppression{
		RecipientHash: item.RecipientHash, Reason: kind, Source: "provider_feedback", CreatedAt: now,
	}); err != nil {
		return err
	}
	if _, err := s.Store.SuppressPendingEmailsByHash(ctx, item.RecipientHash, kind, now); err != nil {
		return err
	}
	// Queued rows for the same owner intentionally have no stored recipient hash yet.
	// Suppress them only when the current account email still matches the feedback hash;
	// a changed email must not lose mail that the provider never rejected.
	if s.Auth != nil && item.UserID != "" {
		user, err := s.Auth.GetUser(ctx, item.UserID)
		if err != nil {
			if errors.Is(err, ports.ErrNotFound) {
				return nil
			}
			return err
		}
		if strings.TrimSpace(user.Email) != "" && s.RecipientHash(user.Email) == item.RecipientHash {
			if _, err := s.Store.SuppressPendingEmailsForUser(ctx, item.UserID, "recipient_suppressed", now); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Service) applyPendingFeedbackForProvider(ctx context.Context, providerID string, now time.Time) error {
	pending, found, err := s.Store.GetPendingEmailFeedback(ctx, providerID)
	if err != nil || !found {
		return err
	}
	item, ok, err := s.Store.FindEmailByProviderMessageID(ctx, providerID)
	if err != nil || !ok || item.RecipientHash == "" {
		return err
	}
	if err := s.applyFeedbackForItem(ctx, item, pending.Kind, now); err != nil {
		return err
	}
	return s.Store.DeletePendingEmailFeedback(ctx, providerID)
}

func (s *Service) applyPendingEmailFeedback(ctx context.Context, now time.Time, limit int) error {
	if limit <= 0 {
		limit = 100
	}
	after := ""
	for {
		pending, err := s.Store.ListPendingEmailFeedback(ctx, after, limit)
		if err != nil {
			return err
		}
		if len(pending) == 0 {
			return nil
		}
		for _, item := range pending {
			if err := s.applyPendingFeedbackForProvider(ctx, item.ProviderMessageID, now); err != nil {
				return err
			}
		}
		after = pending[len(pending)-1].ProviderMessageID
		if len(pending) < limit {
			return nil
		}
	}
}

func safeErrorClass(err error) string {
	if err == nil {
		return ""
	}
	var pe *ports.EmailDeliveryError
	if errors.As(err, &pe) {
		return ports.EmailErrorClass(err)
	}
	return "internal"
}
