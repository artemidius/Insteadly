package app

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/artemidius/insteadly/internal/core/credits"
	"github.com/artemidius/insteadly/internal/core/domain"
	coretranscript "github.com/artemidius/insteadly/internal/core/transcript"
)

// ErrDemoSeedUnavailable is returned when seeding is requested outside demo.mode=mock.
var ErrDemoSeedUnavailable = errors.New("demo seed is only available in demo.mode=mock")

const (
	demoSeedTimeout = 20 * time.Second
	demoSeedPoll    = 50 * time.Millisecond
)

// DemoSeedResult is the owner-safe summary of the idempotent first-run seed.
type DemoSeedResult struct {
	RequestID     string `json:"request_id,omitempty"`
	CallID        string `json:"call_id,omitempty"`
	AppointmentID string `json:"appointment_id,omitempty"`
	DraftCardID   string `json:"draft_card_id,omitempty"`
	AlreadySeeded bool   `json:"already_seeded"`
}

// DemoSeeder creates the first-run demo dataset per owner through the real services.
// It never fabricates responses or writes stores directly: credits go through the
// ledger (a labelled grant, not a purchase), the card/request through the call-card
// service, and the outcome/appointment/notification through the real scheduler and
// notification sweep over the mock runner.
type DemoSeeder struct {
	app     *App
	timeout time.Duration
	poll    time.Duration
	locks   sync.Map // domain.UserID -> *sync.Mutex
}

// NewDemoSeeder wires the seeder to an already-built app.
func NewDemoSeeder(a *App) *DemoSeeder {
	return &DemoSeeder{app: a, timeout: demoSeedTimeout, poll: demoSeedPoll}
}

func (s *DemoSeeder) userLock(userID domain.UserID) *sync.Mutex {
	value, _ := s.locks.LoadOrStore(userID, &sync.Mutex{})
	return value.(*sync.Mutex)
}

// Seed is per-user idempotent and single-flight. Repeated or concurrent calls produce
// one grant, one completed seeded request and one seeded draft card.
func (s *DemoSeeder) Seed(ctx context.Context, userID domain.UserID) (DemoSeedResult, error) {
	if s == nil || s.app == nil || !demoModeEnabled(s.app.Config) {
		return DemoSeedResult{}, ErrDemoSeedUnavailable
	}
	a := s.app
	if a.Credits == nil || a.CallCards == nil || a.Calls == nil || a.Directory == nil || a.Transcript == nil {
		return DemoSeedResult{}, fmt.Errorf("demo seed: services are not wired")
	}
	if userID == "" {
		return DemoSeedResult{}, fmt.Errorf("demo seed: user is required")
	}
	lock := s.userLock(userID)
	lock.Lock()
	defer lock.Unlock()
	marker := demoSeedMarker(userID)
	now := time.Now().UTC()
	// Initialize the notification source watermark before the request completes so the
	// real sweep can observe the new terminal fact even when no worker loop is running.
	if a.Notifications != nil {
		_ = a.Notifications.SweepFacts(ctx)
	}
	if _, err := a.Credits.GrantAdmin(ctx, credits.AdminGrantInput{
		UserID: userID, Credits: demoSeedCredits, MarketID: demoSeedMarketID,
		MarketTimezone: demoSeedMarketTimezone, OfferID: "demo-grant", OfferVersion: "demo-provisional-1",
		ExpiresAt: now.AddDate(0, 0, demoSeedExpiryDays), Actor: demoSeedActor,
		Reason: demoSeedCreditReason, IdempotencyKey: "demo-seed:" + string(userID),
	}); err != nil {
		return DemoSeedResult{}, fmt.Errorf("demo seed: demo grant: %w", err)
	}
	// The demo practice is resolved through the real directory service so visibility
	// and market gates still apply.
	if _, err := a.Directory.ResolveCallPractice(ctx, demoSeedMarketID, demoSeedPracticeID, demoSeedCallLanguage); err != nil {
		return DemoSeedResult{}, fmt.Errorf("demo seed: demo practice unavailable: %w", err)
	}
	cards, err := a.CallCards.List(ctx, userID)
	if err != nil {
		return DemoSeedResult{}, fmt.Errorf("demo seed: list cards: %w", err)
	}
	requests, err := a.CallCards.ListRequests(ctx, userID)
	if err != nil {
		return DemoSeedResult{}, fmt.Errorf("demo seed: list requests: %w", err)
	}
	confirmedCards := map[domain.CallCardID]bool{}
	var draftCard *domain.CallCard
	for i := range cards {
		if cards[i].Preferences.Notes != marker {
			continue
		}
		if cards[i].Status == domain.CallCardDraft {
			card := cards[i]
			draftCard = &card
		} else {
			confirmedCards[cards[i].ID] = true
		}
	}
	var request *domain.CallRequest
	for i := range requests {
		if confirmedCards[requests[i].CardID] {
			req := requests[i]
			request = &req
			break
		}
	}
	result := DemoSeedResult{AlreadySeeded: request != nil && draftCard != nil}
	if request == nil {
		card, err := a.CallCards.Create(ctx, userID, demoCallCard(marker, false))
		if err != nil {
			return DemoSeedResult{}, fmt.Errorf("demo seed: create card: %w", err)
		}
		requirements, err := a.CallCards.Requirements(ctx, demoSeedLocale)
		if err != nil {
			return DemoSeedResult{}, fmt.Errorf("demo seed: requirements: %w", err)
		}
		if !requirements.Legal.Ready || len(requirements.Legal.Required) == 0 {
			return DemoSeedResult{}, fmt.Errorf("demo seed: provisional call consent is unavailable")
		}
		accepted := make([]domain.LegalAcceptance, 0, len(requirements.Legal.Required))
		for _, doc := range requirements.Legal.Required {
			accepted = append(accepted, domain.LegalAcceptance{
				DocumentID: doc.ID, Version: doc.Version, EffectiveDate: doc.EffectiveDate, Locale: demoSeedLocale,
			})
		}
		confirmedRequest, _, err := a.CallCards.Confirm(ctx, userID, card.ID, card.Revision, true, true, accepted, now)
		if err != nil {
			return DemoSeedResult{}, fmt.Errorf("demo seed: confirm card: %w", err)
		}
		request = &confirmedRequest
	}
	if draftCard == nil {
		card, err := a.CallCards.Create(ctx, userID, demoCallCard(marker, true))
		if err != nil {
			return DemoSeedResult{}, fmt.Errorf("demo seed: create draft: %w", err)
		}
		draftCard = &card
	}
	result.RequestID = string(request.ID)
	result.DraftCardID = string(draftCard.ID)
	if err := s.waitForCompletion(ctx, userID, request.ID, &result); err != nil {
		return DemoSeedResult{}, err
	}
	return result, nil
}

func demoCallCard(marker string, draft bool) domain.CallCard {
	practiceID := demoSeedPracticeID
	reason := demoSeedReason
	target := domain.CallCardTarget{Mode: domain.TargetSpecificPractice, PracticeID: &practiceID, MaxCreditSpend: 1}
	if draft {
		reason = demoSeedDraftReason
		target = domain.CallCardTarget{Mode: domain.TargetAnySuitable, MaxCreditSpend: 1}
	}
	return domain.CallCard{
		MarketID: demoSeedMarketID, Locale: demoSeedLocale, Target: target,
		Requester: domain.Requester{FullName: demoSeedRequesterName, Relationship: domain.RelationshipSelf},
		Patient:   domain.CallCardPatient{FullName: demoSeedPatientName},
		Reason:    reason,
		Preferences: domain.CallCardPreferences{
			CallLanguage: demoSeedCallLanguage, Notes: marker,
		},
	}
}

func (s *DemoSeeder) waitForCompletion(ctx context.Context, userID domain.UserID, requestID domain.CallRequestID, result *DemoSeedResult) error {
	a := s.app
	deadline := time.Now().Add(s.timeout)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		// Drive the real scheduler and wait for its owned worker so the mock runner can
		// finish the real attempt even when the background loop is not running.
		_ = a.Calls.RunOnce(ctx)
		waitCtx, cancel := context.WithTimeout(ctx, s.timeout)
		waitErr := a.Calls.Wait(waitCtx)
		cancel()
		if waitErr != nil && ctx.Err() != nil {
			return ctx.Err()
		}
		detail, err := a.Calls.GetRequestDetail(ctx, userID, requestID)
		if err == nil && detail.Request.Status == domain.RequestCompleted && detail.Request.Outcome != nil &&
			detail.Request.Outcome.Kind == domain.OutcomeBooked && detail.Appointment != nil {
			result.AppointmentID = string(detail.Appointment.ID)
			for _, attempt := range detail.Attempts {
				result.CallID = string(attempt.ID)
				break
			}
			if err := s.waitForTranscript(ctx, userID, requestID); err != nil {
				return err
			}
			if err := s.waitForNotification(ctx, userID, requestID, deadline); err != nil {
				return err
			}
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("demo seed: seeded request did not complete in time")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(s.poll):
		}
	}
}

func (s *DemoSeeder) waitForTranscript(ctx context.Context, userID domain.UserID, requestID domain.CallRequestID) error {
	a := s.app
	deadline := time.Now().Add(s.timeout)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		// The translation worker is driven here too, so a unit test with no background
		// loop still sees both original and translated text before the first render.
		_, _ = a.Transcript.RunTranslationOnce(ctx)
		snap, err := a.Transcript.Read(ctx, userID, requestID)
		if err == nil && len(snap.Segments) >= 4 && translationsSettled(snap.Segments) {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("demo seed: transcript did not settle in time")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(s.poll):
		}
	}
}

func translationsSettled(segments []coretranscript.SegmentView) bool {
	for _, seg := range segments {
		switch seg.TranslationState {
		case domain.TranslationPending:
			return false
		case domain.TranslationFailed:
			return false
		}
	}
	return true
}

func (s *DemoSeeder) waitForNotification(ctx context.Context, userID domain.UserID, requestID domain.CallRequestID, deadline time.Time) error {
	a := s.app
	if a.Notifications == nil {
		return nil
	}
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := a.Notifications.SweepFacts(ctx); err != nil {
			return fmt.Errorf("demo seed: notification sweep: %w", err)
		}
		page, err := a.Notifications.List(ctx, userID, 100, "")
		if err == nil {
			for _, item := range page.Notifications {
				if item.SubjectType == domain.NotificationSubjectCallRequest && string(item.SubjectID) == string(requestID) {
					return nil
				}
			}
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("demo seed: notification was not created in time")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(s.poll):
		}
	}
}
