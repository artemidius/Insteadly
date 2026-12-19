package app_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/artemidius/insteadly/internal/adapters/catalogue/fixture"
	directoryfixture "github.com/artemidius/insteadly/internal/adapters/directory/fixture"
	legalfake "github.com/artemidius/insteadly/internal/adapters/legal/fake"
	"github.com/artemidius/insteadly/internal/adapters/storage/local"
	"github.com/artemidius/insteadly/internal/core/agent"
	"github.com/artemidius/insteadly/internal/core/callcard"
	"github.com/artemidius/insteadly/internal/core/calls"
	"github.com/artemidius/insteadly/internal/core/credits"
	"github.com/artemidius/insteadly/internal/core/directory"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
	"github.com/artemidius/insteadly/internal/core/runner"
)

// callsTestTelephony is a loopback-only fake: every dial is answered and connected.
type callsTestTelephony struct {
	mu    sync.Mutex
	dials int
}

func (t *callsTestTelephony) Dial(context.Context, domain.Order) (ports.CallSession, error) {
	t.mu.Lock()
	t.dials++
	t.mu.Unlock()
	s := newIntegrationSession()
	s.sendProgress()
	return readyIntegrationSession{session: s}, nil
}

type stage4aHarness struct {
	store   *local.Store
	service *calls.Service
	credits *credits.Service
	user    domain.User
	request domain.CallRequest
	clock   time.Time
}

func newStage4aHarness(t *testing.T, outcome domain.Outcome) *stage4aHarness {
	return newStage4aHarnessWith(t, &m2Agent{outcomes: []domain.Outcome{outcome}}, &callsTestTelephony{})
}

func newStage4aHarnessWith(t *testing.T, engine agent.Engine, telephony ports.Telephony) *stage4aHarness {
	t.Helper()
	ctx := context.Background()
	store, err := local.New(t.TempDir())
	if err != nil {
		t.Fatalf("local.New: %v", err)
	}
	fixed := time.Date(2026, 1, 5, 9, 30, 0, 0, time.UTC) // Monday 10:30 Europe/Vienna
	store.SetClock(func() time.Time { return fixed })
	phoneAt := fixed.Add(-time.Hour)
	user, _, err := store.UpsertFirebaseUser(ctx, domain.FirebaseUserInput{
		FirebaseUID: "calls-uid", Email: "calls@example.test", EmailVerified: true,
		PhoneNumber: "+99900000000", PhoneVerified: true, PhoneVerifiedAt: &phoneAt,
	})
	if err != nil {
		t.Fatalf("UpsertFirebaseUser: %v", err)
	}
	catalogue, err := fixture.New()
	if err != nil {
		t.Fatal(err)
	}
	legal := legalfake.New()
	dirStore, err := directoryfixture.New()
	if err != nil {
		t.Fatal(err)
	}
	dir := &directory.Service{Reader: dirStore, Catalogue: catalogue, AllowSynthetic: true}
	batch := dirStore.Batch()
	practiceID := batch.Practices[0].ID
	cardSvc := &callcard.Service{Store: store, Directory: dir, Catalogue: catalogue, Legal: legal,
		MaxCreditSpend: 1, ReviewedLocales: []string{"en"}, Now: func() time.Time { return fixed }}
	card, err := cardSvc.Create(ctx, user.ID, domain.CallCard{
		MarketID: "at-vienna", Locale: "en",
		Target:      domain.CallCardTarget{Mode: domain.TargetSpecificPractice, PracticeID: &practiceID, MaxCreditSpend: 1},
		Requester:   domain.Requester{FullName: "Synthetic Requester", Relationship: domain.RelationshipSelf},
		Patient:     domain.CallCardPatient{FullName: "Synthetic Patient"},
		Reason:      "Synthetic reason",
		Preferences: domain.CallCardPreferences{CallLanguage: "de"},
	})
	if err != nil {
		t.Fatalf("card create: %v", err)
	}
	docs, err := legal.RequiredCallConsentDocuments(ctx, "en")
	if err != nil {
		t.Fatal(err)
	}
	accepted := make([]domain.LegalAcceptance, 0, len(docs))
	for _, d := range docs {
		accepted = append(accepted, domain.LegalAcceptance{DocumentID: d.ID, Version: d.Version,
			EffectiveDate: d.EffectiveDate, Locale: "en", AcceptedAt: fixed})
	}
	request, _, err := cardSvc.Confirm(ctx, user.ID, card.ID, 1, true, true, accepted, fixed)
	if err != nil {
		t.Fatalf("card confirm: %v", err)
	}
	creditSvc := &creditsServiceForTest{Service: &credits.Service{
		Store: store, Catalogue: catalogue, Requests: store, Now: func() time.Time { return fixed },
	}}
	if _, err := creditSvc.GrantAdmin(ctx, creditsAdminInput(user.ID, fixed)); err != nil {
		t.Fatalf("grant credits: %v", err)
	}
	run, err := runner.New(runner.Config{
		Telephony: telephony, Orders: store.CallAttemptStore(), Agent: engine,
		CallTimeout: 3 * time.Second, CleanupTimeout: time.Second, ReadinessTimeout: time.Second,
	})
	if err != nil {
		t.Fatalf("runner.New: %v", err)
	}
	service := &calls.Service{
		Store: store.CallStore(), Credits: creditSvc, Resolver: dir, Catalogue: catalogue,
		Consent: legal, Users: store, Cards: store, Runner: run,
		Events: calls.NewStatusHub(16), Registry: calls.NewActiveRegistry(),
		Clock: func() time.Time { return fixed }, Config: calls.Config{MaxConcurrent: 1},
		Profiles: calls.DefaultProfiles(), Log: nil,
	}
	if err := store.CallStore().WriteCallControl(ctx, domain.CallControl{
		DialingEnabled: true, Actor: "test", Reason: "synthetic test", UpdatedAt: fixed,
	}); err != nil {
		t.Fatalf("write control: %v", err)
	}
	return &stage4aHarness{store: store, service: service, credits: creditSvc.Service, user: user, request: request, clock: fixed}
}

func (h *stage4aHarness) drive(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	for i := 0; i < 2; i++ {
		if err := h.service.RunOnce(ctx); err != nil {
			t.Fatalf("RunOnce %d: %v", i, err)
		}
		waitCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		if err := h.service.Wait(waitCtx); err != nil {
			cancel()
			t.Fatalf("Wait %d: %v", i, err)
		}
		cancel()
	}
}

func TestStage4AConfirmedRequestBooksThroughExistingEngine(t *testing.T) {
	start := time.Now().UTC().Add(24 * time.Hour)
	outcome := domain.Outcome{
		Kind: domain.OutcomeBooked, Detail: "booked",
		BookedSlot: &domain.BookedSlot{
			DateTime: start, EndsAt: func() *time.Time { v := start.Add(30 * time.Minute); return &v }(), Doctor: "Dr Synthetic",
			Practice: "Synthetic Practice One", ConfirmationCode: "CONF-SYNTHETIC",
		},
	}
	h := newStage4aHarness(t, outcome)
	h.drive(t)
	ctx := context.Background()
	detail, err := h.service.GetRequestDetail(ctx, h.user.ID, h.request.ID)
	if err != nil {
		t.Fatalf("GetRequestDetail: %v", err)
	}
	if detail.Request.Status != domain.RequestCompleted || detail.Request.Outcome == nil ||
		detail.Request.Outcome.Kind != domain.OutcomeBooked {
		t.Fatalf("request = %+v", detail.Request)
	}
	if detail.Appointment == nil {
		t.Fatal("booked outcome did not create an appointment")
	}
	a := detail.Appointment
	if a.CandidateID == nil || a.DoctorName != "Dr Synthetic" || a.ConfirmationReference != "CONF-SYNTHETIC" ||
		!a.StartsAt.Equal(start) || !a.EndsAt.Equal(start.Add(30*time.Minute)) {
		t.Fatalf("appointment = %+v", a)
	}
	if a.SourceCallID == nil || len(detail.Attempts) != 1 || *a.SourceCallID != detail.Attempts[0].ID {
		t.Fatalf("source call = %+v attempts=%+v", a.SourceCallID, detail.Attempts)
	}
	balance, err := h.credits.Balance(ctx, h.user.ID)
	if err != nil {
		t.Fatalf("Balance: %v", err)
	}
	if balance.Reserved != 0 || balance.Available != 1 {
		t.Fatalf("balance after booked = %+v, want one consumed and one available", balance)
	}
	orders, err := h.store.Orders().List(ctx)
	if err != nil {
		t.Fatalf("List orders: %v", err)
	}
	if len(orders) != 0 {
		t.Fatalf("call request wrote legacy orders: %+v", orders)
	}
	if callsTestTelephonyCount := h.service.Runner; callsTestTelephonyCount == nil {
		t.Fatal("second engine runner is not wired")
	}
}

// creditsServiceForTest keeps the test harness readable while exercising the real
// Stage 3B service and ledger. These aliases are deliberately narrow.
type creditsServiceForTest struct {
	*credits.Service
}

func creditsAdminInput(user domain.UserID, now time.Time) credits.AdminGrantInput {
	return credits.AdminGrantInput{
		UserID: user, Credits: 2, MarketID: "at-vienna", MarketTimezone: "Europe/Vienna",
		ExpiresAt: now.AddDate(0, 1, 0), Actor: "test", Reason: "synthetic test credits",
		IdempotencyKey: "test-grant-" + string(user),
	}
}

func (h *stage4aHarness) driveOnce(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	if err := h.service.RunOnce(ctx); err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	waitCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := h.service.Wait(waitCtx); err != nil {
		t.Fatalf("Wait: %v", err)
	}
}

// blockingCallsAgent stays connected until the scheduler cancels its context. It lets
// tests exercise owner/kill-switch cancellation without a real or remote call.
type blockingCallsAgent struct {
	started chan struct{}
	once    sync.Once
}

func (a *blockingCallsAgent) Run(ctx context.Context, _ domain.Order, _ agent.AudioSession,
	_ <-chan domain.CallEvent, _ <-chan domain.CallEvent) (domain.Outcome, error) {
	a.once.Do(func() { close(a.started) })
	<-ctx.Done()
	return domain.Outcome{}, ctx.Err()
}

func TestStage4APreDialCancelReleasesReservationAndPlacesNoCall(t *testing.T) {
	h := newStage4aHarness(t, domain.Outcome{Kind: domain.OutcomeBooked, Detail: "booked"})
	h.driveOnce(t)
	ctx := context.Background()
	before, err := h.credits.Balance(ctx, h.user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if before.Reserved != 1 || before.Available != 1 {
		t.Fatalf("scheduled balance = %+v", before)
	}
	updated, outcome, err := h.service.Cancel(ctx, h.user.ID, h.request.ID)
	if err != nil {
		t.Fatalf("Cancel: %v", err)
	}
	if outcome != calls.CancelPreDial || updated.Status != domain.RequestCancelled || updated.CancelledBy != "owner" {
		t.Fatalf("cancel = %+v outcome=%s", updated, outcome)
	}
	after, err := h.credits.Balance(ctx, h.user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.Reserved != 0 || after.Available != 2 {
		t.Fatalf("pre-dial cancel balance = %+v", after)
	}
	detail, err := h.service.GetRequestDetail(ctx, h.user.ID, h.request.ID)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Request.Outcome != nil || detail.Appointment != nil {
		t.Fatalf("pre-dial cancel produced outcome/appointment: %+v", detail)
	}
	if len(detail.Attempts) != 1 || detail.Attempts[0].Status != domain.AttemptCancelled {
		t.Fatalf("pre-dial attempts = %+v", detail.Attempts)
	}
}

func TestStage4AInFlightOwnerCancelConsumesConnectedCall(t *testing.T) {
	blocker := &blockingCallsAgent{started: make(chan struct{})}
	h := newStage4aHarnessWith(t, blocker, &callsTestTelephony{})
	h.driveOnce(t)
	ctx := context.Background()
	if err := h.service.RunOnce(ctx); err != nil {
		t.Fatalf("RunOnce calling: %v", err)
	}
	select {
	case <-blocker.started:
	case <-time.After(3 * time.Second):
		t.Fatal("agent did not start")
	}
	updated, outcome, err := h.service.Cancel(ctx, h.user.ID, h.request.ID)
	if err != nil {
		t.Fatalf("Cancel calling: %v", err)
	}
	if outcome != calls.CancelCalling || updated.CancelRequestedAt == nil {
		t.Fatalf("calling cancel = %+v outcome=%s", updated, outcome)
	}
	waitCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := h.service.Wait(waitCtx); err != nil {
		t.Fatalf("Wait: %v", err)
	}
	detail, err := h.service.GetRequestDetail(ctx, h.user.ID, h.request.ID)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Request.Status != domain.RequestCompleted || detail.Request.Outcome == nil ||
		detail.Request.Outcome.Kind != domain.OutcomeAborted ||
		detail.Request.Outcome.AbortSource != domain.AbortConsumer {
		t.Fatalf("consumer-cancelled request = %+v", detail.Request)
	}
	if len(detail.Attempts) != 1 || detail.Attempts[0].ConnectedAt == nil {
		t.Fatalf("connected attempt = %+v", detail.Attempts)
	}
	if detail.Appointment != nil {
		t.Fatal("aborted call created an appointment")
	}
	balance, err := h.credits.Balance(ctx, h.user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if balance.Available != 1 || balance.Reserved != 0 {
		t.Fatalf("connected consumer abort should consume: %+v", balance)
	}
}

func TestStage4AKillSwitchAbortsConnectedCallAndReleases(t *testing.T) {
	blocker := &blockingCallsAgent{started: make(chan struct{})}
	h := newStage4aHarnessWith(t, blocker, &callsTestTelephony{})
	h.driveOnce(t)
	ctx := context.Background()
	if err := h.service.RunOnce(ctx); err != nil {
		t.Fatalf("RunOnce calling: %v", err)
	}
	select {
	case <-blocker.started:
	case <-time.After(3 * time.Second):
		t.Fatal("agent did not start")
	}
	if err := h.store.CallStore().WriteCallControl(ctx, domain.CallControl{
		DialingEnabled: false, CancelActive: true, Actor: "test", Reason: "kill switch",
		UpdatedAt: h.clock,
	}); err != nil {
		t.Fatalf("kill switch: %v", err)
	}
	if err := h.service.RunOnce(ctx); err != nil {
		t.Fatalf("kill switch tick: %v", err)
	}
	waitCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := h.service.Wait(waitCtx); err != nil {
		t.Fatalf("Wait: %v", err)
	}
	detail, err := h.service.GetRequestDetail(ctx, h.user.ID, h.request.ID)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Request.Status != domain.RequestCompleted || detail.Request.Outcome == nil ||
		detail.Request.Outcome.Kind != domain.OutcomeAborted ||
		detail.Request.Outcome.AbortSource != domain.AbortKillSwitch {
		t.Fatalf("kill-switch request = %+v", detail.Request)
	}
	balance, err := h.credits.Balance(ctx, h.user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if balance.Available != 2 || balance.Reserved != 0 {
		t.Fatalf("kill-switch abort should release: %+v", balance)
	}
}

func TestStage4APreConnectBusyReleasesAndRetries(t *testing.T) {
	h := newStage4aHarnessWith(t,
		&m2Agent{outcomes: []domain.Outcome{{Kind: domain.OutcomeBooked, Detail: "unused"}}},
		&m2Telephony{scripts: []m2Script{{busy: true}}})
	h.drive(t)
	ctx := context.Background()
	detail, err := h.service.GetRequestDetail(ctx, h.user.ID, h.request.ID)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Request.Status != domain.RequestNeedsCredits || detail.Request.Outcome != nil ||
		detail.Request.BlockedReason == "" || detail.Request.NextAttemptAt == nil {
		t.Fatalf("busy request = %+v", detail.Request)
	}
	if len(detail.Attempts) != 1 || detail.Attempts[0].ConnectedAt != nil {
		t.Fatalf("busy attempt = %+v", detail.Attempts)
	}
	balance, err := h.credits.Balance(ctx, h.user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if balance.Available != 2 || balance.Reserved != 0 {
		t.Fatalf("busy should release: %+v", balance)
	}
}

func TestStage4AUnknownConnectedAbortReleasesAndInvalidBookingDoesNotAppointment(t *testing.T) {
	t.Run("unknown abort releases", func(t *testing.T) {
		h := newStage4aHarness(t, domain.Outcome{Kind: domain.OutcomeAborted, Detail: "aborted"})
		h.drive(t)
		ctx := context.Background()
		detail, err := h.service.GetRequestDetail(ctx, h.user.ID, h.request.ID)
		if err != nil {
			t.Fatal(err)
		}
		if detail.Request.Status != domain.RequestCompleted || detail.Request.Outcome == nil ||
			detail.Request.Outcome.AbortSource != domain.AbortUnknown {
			t.Fatalf("unknown abort request = %+v", detail.Request)
		}
		if detail.Appointment != nil {
			t.Fatal("unknown abort created an appointment")
		}
		balance, err := h.credits.Balance(ctx, h.user.ID)
		if err != nil {
			t.Fatal(err)
		}
		if balance.Available != 2 || balance.Reserved != 0 {
			t.Fatalf("unattributed connected abort must release: %+v", balance)
		}
	})

	t.Run("invalid booked release and no appointment", func(t *testing.T) {
		start := time.Now().UTC().Add(24 * time.Hour)
		h := newStage4aHarness(t, domain.Outcome{
			Kind: domain.OutcomeBooked, Detail: "booked",
			BookedSlot: &domain.BookedSlot{DateTime: start, Doctor: "Dr Synthetic"},
		})
		h.drive(t)
		ctx := context.Background()
		detail, err := h.service.GetRequestDetail(ctx, h.user.ID, h.request.ID)
		if err != nil {
			t.Fatal(err)
		}
		if detail.Request.Status != domain.RequestCompleted || detail.Request.Outcome == nil ||
			detail.Request.Outcome.FailReason != "appointment_invalid" {
			t.Fatalf("invalid booking request = %+v", detail.Request)
		}
		if detail.Appointment != nil {
			t.Fatal("invalid booking created an appointment")
		}
		balance, err := h.credits.Balance(ctx, h.user.ID)
		if err != nil {
			t.Fatal(err)
		}
		if balance.Available != 2 || balance.Reserved != 0 {
			t.Fatalf("invalid booking must release: %+v", balance)
		}
	})
}

func TestStage4ALeaseClaimIsExclusive(t *testing.T) {
	h := newStage4aHarness(t, domain.Outcome{Kind: domain.OutcomeBooked, Detail: "booked"})
	h.driveOnce(t)
	ctx := context.Background()
	var wg sync.WaitGroup
	var mu sync.Mutex
	success := 0
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := h.store.CallStore().ClaimRequest(ctx, h.request.ID, "worker-"+string(rune('a'+i)), time.Now().Add(time.Minute))
			if err == nil {
				mu.Lock()
				success++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if success != 1 {
		t.Fatalf("concurrent claims succeeded = %d, want exactly 1", success)
	}
}

func TestStage4ACrashRecoveryNeverRetriesUncertainConnectedAttempts(t *testing.T) {
	ctx := context.Background()
	prepare := func(t *testing.T) *stage4aHarness {
		h := newStage4aHarness(t, domain.Outcome{Kind: domain.OutcomeBooked, Detail: "booked"})
		h.driveOnce(t)
		if _, err := h.store.CallStore().MarkCalling(ctx, h.user.ID, h.request.ID, h.clock); err != nil {
			t.Fatalf("MarkCalling: %v", err)
		}
		attempts, err := h.store.CallStore().ListAttemptsByRequest(ctx, h.user.ID, h.request.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, status := range []domain.CallAttemptStatus{domain.AttemptDialing, domain.AttemptRinging, domain.AttemptInCall} {
			if _, err := h.store.CallStore().UpdateAttempt(ctx, attempts[0].ID, func(a *domain.CallAttempt) error {
				a.Status = status
				return nil
			}); err != nil {
				t.Fatalf("advance attempt to %s: %v", status, err)
			}
		}
		return h
	}

	t.Run("abandoned connected attempt releases and is terminal", func(t *testing.T) {
		h := prepare(t)
		if err := h.service.RunOnce(ctx); err != nil {
			t.Fatalf("recovery tick: %v", err)
		}
		detail, err := h.service.GetRequestDetail(ctx, h.user.ID, h.request.ID)
		if err != nil {
			t.Fatal(err)
		}
		if detail.Request.Status != domain.RequestCompleted || detail.Request.Outcome == nil ||
			detail.Request.Outcome.FailReason != "attempt_abandoned" {
			t.Fatalf("abandoned request = %+v", detail.Request)
		}
		balance, err := h.credits.Balance(ctx, h.user.ID)
		if err != nil {
			t.Fatal(err)
		}
		if balance.Available != 2 || balance.Reserved != 0 {
			t.Fatalf("abandoned attempt should release: %+v", balance)
		}
		// A second tick cannot make a second attempt: the request is terminal.
		if err := h.service.RunOnce(ctx); err != nil {
			t.Fatal(err)
		}
		after, err := h.service.GetRequestDetail(ctx, h.user.ID, h.request.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(after.Attempts) != 1 {
			t.Fatalf("recovery auto-retried: %+v", after.Attempts)
		}
	})

	t.Run("durable owner cancel request survives crash and consumes connected", func(t *testing.T) {
		h := prepare(t)
		if _, err := h.store.CallStore().MarkCancelRequested(ctx, h.user.ID, h.request.ID, h.clock); err != nil {
			t.Fatalf("MarkCancelRequested: %v", err)
		}
		if err := h.service.RunOnce(ctx); err != nil {
			t.Fatalf("recovery tick: %v", err)
		}
		detail, err := h.service.GetRequestDetail(ctx, h.user.ID, h.request.ID)
		if err != nil {
			t.Fatal(err)
		}
		if detail.Request.Status != domain.RequestCompleted || detail.Request.Outcome == nil ||
			detail.Request.Outcome.Kind != domain.OutcomeAborted ||
			detail.Request.Outcome.AbortSource != domain.AbortConsumer {
			t.Fatalf("crashed consumer cancel = %+v", detail.Request)
		}
		balance, err := h.credits.Balance(ctx, h.user.ID)
		if err != nil {
			t.Fatal(err)
		}
		if balance.Available != 1 || balance.Reserved != 0 {
			t.Fatalf("connected consumer cancel must consume: %+v", balance)
		}
	})
}

type marketTZSource struct {
	base ports.CatalogueSource
	tz   string
}

func (s *marketTZSource) Snapshot(ctx context.Context) (domain.CatalogueSnapshot, error) {
	snapshot, err := s.base.Snapshot(ctx)
	if err != nil {
		return snapshot, err
	}
	for i := range snapshot.Markets {
		if snapshot.Markets[i].ID == "at-vienna" {
			snapshot.Markets[i].Timezone = s.tz
		}
	}
	return snapshot, nil
}

func TestStage4AConfiguredProfileAndMarketTimezoneReachEngine(t *testing.T) {
	h := newStage4aHarness(t, domain.Outcome{Kind: domain.OutcomeBooked, Detail: "booked"})
	h.service.Profiles = map[string]calls.Profile{
		"de": {CallLanguage: "de", PromptPack: "de", STTLanguage: "de-CUSTOM", TTSVoice: "voice-custom"},
	}
	h.service.Catalogue = &marketTZSource{base: h.service.Catalogue, tz: "Europe/Berlin"}
	h.driveOnce(t)
	ctx := context.Background()
	attempts, err := h.store.CallStore().ListAttemptsByRequest(ctx, h.user.ID, h.request.ID)
	if err != nil || len(attempts) != 1 {
		t.Fatalf("attempts = %+v err=%v", attempts, err)
	}
	attempt := attempts[0]
	if attempt.LanguagePack != "de" || attempt.STTLanguage != "de-CUSTOM" || attempt.TTSVoice != "voice-custom" {
		t.Fatalf("persisted attempt profile = %+v", attempt)
	}
	if attempt.MarketTimezone != "Europe/Berlin" {
		t.Fatalf("persisted market timezone = %q, want Europe/Berlin", attempt.MarketTimezone)
	}
	if attempt.DialPractice.OpeningHours.Timezone != "Europe/Vienna" {
		t.Fatalf("practice timezone was conflated with market timezone: %q", attempt.DialPractice.OpeningHours.Timezone)
	}
	order, err := h.store.CallAttemptStore().Get(ctx, domain.OrderID(attempt.ID))
	if err != nil {
		t.Fatalf("attempt projection: %v", err)
	}
	if order.Brief == nil || order.Brief.LanguagePack != "de" || order.Brief.STTLanguage != "de-CUSTOM" ||
		order.Brief.TTSVoice != "voice-custom" || order.Brief.MarketTimezone != "Europe/Berlin" ||
		order.Brief.PracticeTimezone != "Europe/Vienna" {
		t.Fatalf("engine brief = %+v", order.Brief)
	}
}

type cancelRaceStore struct {
	ports.CallStore
	fakeCallingOnce bool
	getCalls        int
	markCompleted   bool
}

func (s *cancelRaceStore) GetCallRequest(ctx context.Context, userID domain.UserID, id domain.CallRequestID) (domain.CallRequest, error) {
	req, err := s.CallStore.GetCallRequest(ctx, userID, id)
	if err != nil {
		return req, err
	}
	if s.fakeCallingOnce && s.getCalls == 0 {
		s.getCalls++
		req.Status = domain.RequestCalling
		req.CancelRequestedAt = nil
		return req, nil
	}
	s.getCalls++
	return req, nil
}

func (s *cancelRaceStore) MarkCancelRequested(ctx context.Context, userID domain.UserID, id domain.CallRequestID, now time.Time) (domain.CallRequest, error) {
	if s.markCompleted {
		outcome := domain.Outcome{Kind: domain.OutcomeFailed, FailReason: "other", Detail: "safe"}
		if _, err := s.CompleteRequest(ctx, userID, id, outcome, now); err != nil {
			return domain.CallRequest{}, err
		}
		return domain.CallRequest{}, ports.ErrConflict
	}
	return s.CallStore.MarkCancelRequested(ctx, userID, id, now)
}

func TestStage4ACancelRetriesAndAppliesPreDialStateChange(t *testing.T) {
	ctx := context.Background()
	t.Run("calling race re-reads and applies pre-dial cancel", func(t *testing.T) {
		h := newStage4aHarness(t, domain.Outcome{Kind: domain.OutcomeBooked, Detail: "booked"})
		h.driveOnce(t) // scheduled with a reservation
		h.service.Store = &cancelRaceStore{CallStore: h.store.CallStore(), fakeCallingOnce: true}
		updated, outcome, err := h.service.Cancel(ctx, h.user.ID, h.request.ID)
		if err != nil {
			t.Fatalf("Cancel: %v", err)
		}
		if outcome != calls.CancelPreDial || updated.Status != domain.RequestCancelled {
			t.Fatalf("cancel result = %+v outcome=%s", updated, outcome)
		}
		detail, err := h.service.GetRequestDetail(ctx, h.user.ID, h.request.ID)
		if err != nil {
			t.Fatal(err)
		}
		if detail.Request.Status != domain.RequestCancelled {
			t.Fatalf("request was not durably cancelled: %+v", detail.Request)
		}
		balance, err := h.credits.Balance(ctx, h.user.ID)
		if err != nil || balance.Available != 2 || balance.Reserved != 0 {
			t.Fatalf("pre-dial race balance = %+v err=%v", balance, err)
		}
	})
	t.Run("completed conflict returns real terminal state", func(t *testing.T) {
		h := newStage4aHarness(t, domain.Outcome{Kind: domain.OutcomeBooked, Detail: "booked"})
		h.driveOnce(t)
		h.service.Store = &cancelRaceStore{CallStore: h.store.CallStore(), fakeCallingOnce: true, markCompleted: true}
		_, _, err := h.service.Cancel(ctx, h.user.ID, h.request.ID)
		if !errors.Is(err, calls.ErrAlreadyCompleted) {
			t.Fatalf("cancel err = %v, want ErrAlreadyCompleted", err)
		}
	})
}

func TestStage4ARecoveryHonorsCallingCancelBeforeDial(t *testing.T) {
	ctx := context.Background()
	h := newStage4aHarness(t, domain.Outcome{Kind: domain.OutcomeBooked, Detail: "booked"})
	h.driveOnce(t)
	if _, err := h.store.CallStore().MarkCalling(ctx, h.user.ID, h.request.ID, h.clock); err != nil {
		t.Fatalf("MarkCalling: %v", err)
	}
	if _, err := h.store.CallStore().MarkCancelRequested(ctx, h.user.ID, h.request.ID, h.clock); err != nil {
		t.Fatalf("MarkCancelRequested: %v", err)
	}
	if err := h.service.RunOnce(ctx); err != nil {
		t.Fatalf("recovery tick: %v", err)
	}
	detail, err := h.service.GetRequestDetail(ctx, h.user.ID, h.request.ID)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Request.Status != domain.RequestCompleted || detail.Request.Outcome == nil ||
		detail.Request.Outcome.Kind != domain.OutcomeAborted ||
		detail.Request.Outcome.AbortSource != domain.AbortConsumer {
		t.Fatalf("recovered request = %+v", detail.Request)
	}
	if len(detail.Attempts) != 1 {
		t.Fatalf("recovery created another attempt: %+v", detail.Attempts)
	}
	balance, err := h.credits.Balance(ctx, h.user.ID)
	if err != nil || balance.Available != 2 || balance.Reserved != 0 {
		t.Fatalf("recovery balance = %+v err=%v", balance, err)
	}
}

func TestStage4ADurableCancelOverridesRetryFinalization(t *testing.T) {
	ctx := context.Background()
	h := newStage4aHarness(t, domain.Outcome{Kind: domain.OutcomeBooked, Detail: "booked"})
	h.driveOnce(t)
	if _, err := h.store.CallStore().MarkCalling(ctx, h.user.ID, h.request.ID, h.clock); err != nil {
		t.Fatalf("MarkCalling: %v", err)
	}
	attempts, err := h.store.CallStore().ListAttemptsByRequest(ctx, h.user.ID, h.request.ID)
	if err != nil || len(attempts) != 1 {
		t.Fatalf("attempts = %+v err=%v", attempts, err)
	}
	for _, status := range []domain.CallAttemptStatus{domain.AttemptDialing, domain.AttemptRinging, domain.AttemptInCall} {
		if _, err := h.store.CallStore().UpdateAttempt(ctx, attempts[0].ID, func(a *domain.CallAttempt) error {
			a.Status = status
			return nil
		}); err != nil {
			t.Fatalf("advance attempt: %v", err)
		}
	}
	if _, err := h.store.CallStore().MarkCancelRequested(ctx, h.user.ID, h.request.ID, h.clock); err != nil {
		t.Fatalf("MarkCancelRequested: %v", err)
	}
	// The engine persisted a retryable failure while the owner cancel was durable.
	failed := domain.Outcome{Kind: domain.OutcomeFailed, FailReason: "error", Detail: "engine failure"}
	if _, err := h.store.CallStore().UpdateAttempt(ctx, attempts[0].ID, func(a *domain.CallAttempt) error {
		a.Status = domain.AttemptFinished
		a.Outcome = &failed
		return nil
	}); err != nil {
		t.Fatalf("finish failed attempt: %v", err)
	}
	if err := h.service.RunOnce(ctx); err != nil {
		t.Fatalf("recovery tick: %v", err)
	}
	detail, err := h.service.GetRequestDetail(ctx, h.user.ID, h.request.ID)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Request.Status != domain.RequestCompleted || detail.Request.Outcome == nil ||
		detail.Request.Outcome.Kind != domain.OutcomeAborted ||
		detail.Request.Outcome.AbortSource != domain.AbortConsumer {
		t.Fatalf("retry finalization ignored durable cancel: %+v", detail.Request)
	}
	if len(detail.Attempts) != 1 {
		t.Fatalf("durable cancel requeued: %+v", detail.Attempts)
	}
	balance, err := h.credits.Balance(ctx, h.user.ID)
	if err != nil || balance.Available != 1 || balance.Reserved != 0 {
		t.Fatalf("connected consumer cancel balance = %+v err=%v", balance, err)
	}
}

type uncertainCallsRunner struct {
	store *local.Store
	runs  int
}

func (r *uncertainCallsRunner) Run(ctx context.Context, id domain.OrderID) (domain.Order, error) {
	r.runs++
	attemptID := domain.CallID(id)
	for _, status := range []domain.CallAttemptStatus{domain.AttemptDialing, domain.AttemptRinging, domain.AttemptInCall} {
		if _, err := r.store.CallStore().UpdateAttempt(ctx, attemptID, func(a *domain.CallAttempt) error {
			a.Status = status
			return nil
		}); err != nil {
			return domain.Order{}, err
		}
	}
	return domain.Order{}, errors.New("engine lost the terminal state")
}

func TestStage4AUncertainConnectedAttemptNeverAutoRetries(t *testing.T) {
	h := newStage4aHarness(t, domain.Outcome{Kind: domain.OutcomeBooked, Detail: "booked"})
	h.driveOnce(t)
	runner := &uncertainCallsRunner{store: h.store}
	h.service.Runner = runner
	h.driveOnce(t)
	ctx := context.Background()
	detail, err := h.service.GetRequestDetail(ctx, h.user.ID, h.request.ID)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Request.Status != domain.RequestCompleted || detail.Request.Outcome == nil ||
		detail.Request.Outcome.FailReason != "attempt_abandoned" {
		t.Fatalf("uncertain attempt request = %+v", detail.Request)
	}
	if len(detail.Attempts) != 1 {
		t.Fatalf("uncertain connected attempt retried: %+v", detail.Attempts)
	}
	if runner.runs != 1 {
		t.Fatalf("runner runs = %d, want 1", runner.runs)
	}
	balance, err := h.credits.Balance(ctx, h.user.ID)
	if err != nil || balance.Available != 2 || balance.Reserved != 0 {
		t.Fatalf("uncertain attempt balance = %+v err=%v", balance, err)
	}
}

func TestStage4AConcurrentCancelAndReserveLeavesNoReservation(t *testing.T) {
	for i := 0; i < 5; i++ {
		h := newStage4aHarness(t, domain.Outcome{Kind: domain.OutcomeBooked, Detail: "booked"})
		ctx := context.Background()
		callID := domain.NewCallID()
		start := make(chan struct{})
		var wg sync.WaitGroup
		var cancelErr error
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			_, err := h.credits.Reserve(ctx, credits.ReserveInput{
				UserID: h.user.ID, RequestID: h.request.ID, CallID: &callID,
				Actor: "test", Reason: "race", IdempotencyKey: "race-reserve-" + string(callID),
			})
			_ = err
		}()
		go func() {
			defer wg.Done()
			<-start
			_, _, cancelErr = h.service.Cancel(ctx, h.user.ID, h.request.ID)
		}()
		close(start)
		wg.Wait()
		if cancelErr != nil {
			t.Fatalf("iteration %d cancel err: %v", i, cancelErr)
		}
		detail, err := h.service.GetRequestDetail(ctx, h.user.ID, h.request.ID)
		if err != nil {
			t.Fatal(err)
		}
		if detail.Request.Status != domain.RequestCancelled {
			t.Fatalf("iteration %d request = %+v", i, detail.Request)
		}
		reserved, consumed, err := h.credits.RequestCreditUsage(ctx, h.user.ID, h.request.ID)
		if err != nil || reserved != 0 || consumed != 0 {
			t.Fatalf("iteration %d reservation after cancel = %d/%d err=%v", i, reserved, consumed, err)
		}
	}
}

func finishAttemptWithDurableCancel(t *testing.T, h *stage4aHarness, outcome domain.Outcome) {
	t.Helper()
	ctx := context.Background()
	h.driveOnce(t)
	if _, err := h.store.CallStore().MarkCalling(ctx, h.user.ID, h.request.ID, h.clock); err != nil {
		t.Fatalf("MarkCalling: %v", err)
	}
	attempts, err := h.store.CallStore().ListAttemptsByRequest(ctx, h.user.ID, h.request.ID)
	if err != nil || len(attempts) != 1 {
		t.Fatalf("attempts = %+v err=%v", attempts, err)
	}
	for _, status := range []domain.CallAttemptStatus{domain.AttemptDialing, domain.AttemptRinging, domain.AttemptInCall} {
		if _, err := h.store.CallStore().UpdateAttempt(ctx, attempts[0].ID, func(a *domain.CallAttempt) error {
			a.Status = status
			return nil
		}); err != nil {
			t.Fatalf("advance attempt: %v", err)
		}
	}
	if _, err := h.store.CallStore().MarkCancelRequested(ctx, h.user.ID, h.request.ID, h.clock); err != nil {
		t.Fatalf("MarkCancelRequested: %v", err)
	}
	if _, err := h.store.CallStore().UpdateAttempt(ctx, attempts[0].ID, func(a *domain.CallAttempt) error {
		a.Status = domain.AttemptFinished
		a.Outcome = &outcome
		return nil
	}); err != nil {
		t.Fatalf("finish attempt: %v", err)
	}
}

func TestStage4ALateCancelPreservesTerminalOutcomes(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name          string
		outcome       domain.Outcome
		wantOutcome   domain.OutcomeKind
		wantFail      string
		wantSource    domain.AbortSource
		wantAvailable int
		wantAppoint   bool
	}{
		{name: "system abort", outcome: domain.Outcome{Kind: domain.OutcomeAborted, Detail: "aborted", AbortSource: domain.AbortSystem},
			wantOutcome: domain.OutcomeAborted, wantSource: domain.AbortSystem, wantAvailable: 2},
		{name: "operator abort", outcome: domain.Outcome{Kind: domain.OutcomeAborted, Detail: "aborted", AbortSource: domain.AbortOperator},
			wantOutcome: domain.OutcomeAborted, wantSource: domain.AbortOperator, wantAvailable: 2},
		{name: "kill switch abort", outcome: domain.Outcome{Kind: domain.OutcomeAborted, Detail: "aborted", AbortSource: domain.AbortKillSwitch},
			wantOutcome: domain.OutcomeAborted, wantSource: domain.AbortKillSwitch, wantAvailable: 2},
		{name: "runner shutdown abort", outcome: domain.Outcome{Kind: domain.OutcomeAborted, Detail: "aborted", AbortSource: domain.AbortRunnerShutdown},
			wantOutcome: domain.OutcomeAborted, wantSource: domain.AbortRunnerShutdown, wantAvailable: 2},
		{name: "consumer abort", outcome: domain.Outcome{Kind: domain.OutcomeAborted, Detail: "aborted", AbortSource: domain.AbortConsumer},
			wantOutcome: domain.OutcomeAborted, wantSource: domain.AbortConsumer, wantAvailable: 1},
		{name: "terminal failed rejected on specific", outcome: domain.Outcome{Kind: domain.OutcomeFailed, FailReason: "rejected", Detail: "rejected"},
			wantOutcome: domain.OutcomeFailed, wantFail: "rejected", wantAvailable: 1},
		{name: "appointment invalid", outcome: domain.Outcome{Kind: domain.OutcomeBooked, Detail: "booked", BookedSlot: &domain.BookedSlot{
			DateTime: time.Now().UTC().Add(24 * time.Hour), Doctor: "Dr Synthetic"}},
			wantOutcome: domain.OutcomeFailed, wantFail: "appointment_invalid", wantAvailable: 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newStage4aHarness(t, domain.Outcome{Kind: domain.OutcomeBooked, Detail: "booked"})
			finishAttemptWithDurableCancel(t, h, tc.outcome)
			if err := h.service.RunOnce(ctx); err != nil {
				t.Fatalf("recovery tick: %v", err)
			}
			detail, err := h.service.GetRequestDetail(ctx, h.user.ID, h.request.ID)
			if err != nil {
				t.Fatal(err)
			}
			if detail.Request.Status != domain.RequestCompleted || detail.Request.Outcome == nil ||
				detail.Request.Outcome.Kind != tc.wantOutcome ||
				detail.Request.Outcome.FailReason != tc.wantFail ||
				detail.Request.Outcome.AbortSource != tc.wantSource {
				t.Fatalf("terminal outcome was rewritten: %+v", detail.Request)
			}
			if (detail.Appointment != nil) != tc.wantAppoint {
				t.Fatalf("appointment = %+v want present=%v", detail.Appointment, tc.wantAppoint)
			}
			balance, err := h.credits.Balance(ctx, h.user.ID)
			if err != nil || balance.Available != tc.wantAvailable || balance.Reserved != 0 {
				t.Fatalf("balance = %+v err=%v want available=%d", balance, err, tc.wantAvailable)
			}
		})
	}
}

type blockingFinalizeStore struct {
	ports.CallStore
	entered chan struct{}
	release chan struct{}
	once    sync.Once
}

func (s *blockingFinalizeStore) FinalizeAttempt(ctx context.Context, in domain.AttemptFinalization) (domain.CallRequest, error) {
	s.once.Do(func() { close(s.entered) })
	<-s.release
	return s.CallStore.FinalizeAttempt(ctx, in)
}

func TestStage4ACancelCannotCommitBetweenCreditAndFinalization(t *testing.T) {
	ctx := context.Background()
	start := time.Now().UTC().Add(24 * time.Hour)
	end := start.Add(30 * time.Minute)
	cases := []struct {
		name          string
		outcome       domain.Outcome
		wantStatus    string
		wantKind      domain.OutcomeKind
		wantAvailable int
		wantCancelErr error
	}{
		{name: "terminal booked consumes and is preserved", outcome: domain.Outcome{
			Kind: domain.OutcomeBooked, Detail: "booked", BookedSlot: &domain.BookedSlot{
				DateTime: start, EndsAt: &end, Doctor: "Dr Synthetic",
				Practice: "Synthetic Practice One", ConfirmationCode: "RACE-CONF",
			}}, wantStatus: domain.RequestCompleted, wantKind: domain.OutcomeBooked, wantAvailable: 1, wantCancelErr: calls.ErrAlreadyCompleted},
		{name: "retryable system failure releases then cancel wins", outcome: domain.Outcome{
			Kind: domain.OutcomeFailed, FailReason: "error", Detail: "system failed"},
			wantStatus: domain.RequestCancelled, wantAvailable: 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newStage4aHarness(t, domain.Outcome{Kind: domain.OutcomeBooked, Detail: "booked"})
			h.driveOnce(t)
			if _, err := h.store.CallStore().MarkCalling(ctx, h.user.ID, h.request.ID, h.clock); err != nil {
				t.Fatalf("MarkCalling: %v", err)
			}
			attempts, err := h.store.CallStore().ListAttemptsByRequest(ctx, h.user.ID, h.request.ID)
			if err != nil || len(attempts) != 1 {
				t.Fatalf("attempts = %+v err=%v", attempts, err)
			}
			for _, status := range []domain.CallAttemptStatus{domain.AttemptDialing, domain.AttemptRinging, domain.AttemptInCall} {
				if _, err := h.store.CallStore().UpdateAttempt(ctx, attempts[0].ID, func(a *domain.CallAttempt) error {
					a.Status = status
					return nil
				}); err != nil {
					t.Fatalf("advance attempt: %v", err)
				}
			}
			if _, err := h.store.CallStore().UpdateAttempt(ctx, attempts[0].ID, func(a *domain.CallAttempt) error {
				a.Status = domain.AttemptFinished
				out := tc.outcome
				a.Outcome = &out
				return nil
			}); err != nil {
				t.Fatalf("finish attempt: %v", err)
			}
			blocking := &blockingFinalizeStore{CallStore: h.store.CallStore(), entered: make(chan struct{}), release: make(chan struct{})}
			h.service.Store = blocking
			runDone := make(chan error, 1)
			go func() { runDone <- h.service.RunOnce(ctx) }()
			select {
			case <-blocking.entered:
			case <-time.After(3 * time.Second):
				t.Fatal("finalization did not reach the store fence")
			}
			cancelDone := make(chan error, 1)
			go func() {
				_, _, err := h.service.Cancel(ctx, h.user.ID, h.request.ID)
				cancelDone <- err
			}()
			time.Sleep(20 * time.Millisecond)
			// The cancel must be waiting on the same user lock while finalization holds it.
			current, err := h.store.GetCallRequest(ctx, h.user.ID, h.request.ID)
			if err != nil {
				t.Fatal(err)
			}
			if current.CancelRequestedAt != nil {
				t.Fatalf("cancel committed between credit and finalization: %+v", current)
			}
			close(blocking.release)
			if err := <-runDone; err != nil {
				t.Fatalf("RunOnce: %v", err)
			}
			firstCancelErr := <-cancelDone
			if firstCancelErr != nil && !errors.Is(firstCancelErr, ports.ErrConflict) &&
				!errors.Is(firstCancelErr, ports.ErrNotEligible) && !errors.Is(firstCancelErr, calls.ErrAlreadyCompleted) {
				t.Fatalf("first cancel err = %v", firstCancelErr)
			}
			// A cancel that raced the crediting window was rejected without effect; after
			// finalization it must observe the real terminal/retry state and act or report it.
			_, _, secondCancelErr := h.service.Cancel(ctx, h.user.ID, h.request.ID)
			if tc.wantCancelErr != nil && !errors.Is(secondCancelErr, tc.wantCancelErr) {
				t.Fatalf("cancel err = %v, want %v", secondCancelErr, tc.wantCancelErr)
			}
			detail, err := h.service.GetRequestDetail(ctx, h.user.ID, h.request.ID)
			if err != nil {
				t.Fatal(err)
			}
			if detail.Request.Status != tc.wantStatus {
				t.Fatalf("request = %+v", detail.Request)
			}
			if tc.wantKind != "" && (detail.Request.Outcome == nil || detail.Request.Outcome.Kind != tc.wantKind) {
				t.Fatalf("outcome = %+v", detail.Request.Outcome)
			}
			balance, err := h.credits.Balance(ctx, h.user.ID)
			if err != nil || balance.Available != tc.wantAvailable || balance.Reserved != 0 {
				t.Fatalf("balance = %+v err=%v want available=%d", balance, err, tc.wantAvailable)
			}
		})
	}
}

type neverDialedCallsRunner struct{}

func (neverDialedCallsRunner) Run(context.Context, domain.OrderID) (domain.Order, error) {
	return domain.Order{}, errors.New("runner could not claim or dial")
}

func TestStage4AUncertainNotConnectedAttemptIsReleasedAndRescheduled(t *testing.T) {
	ctx := context.Background()
	h := newStage4aHarness(t, domain.Outcome{Kind: domain.OutcomeBooked, Detail: "booked"})
	h.driveOnce(t)
	h.service.Runner = neverDialedCallsRunner{}
	h.driveOnce(t)
	detail, err := h.service.GetRequestDetail(ctx, h.user.ID, h.request.ID)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Request.Status != domain.RequestNeedsCredits || detail.Request.Outcome != nil {
		t.Fatalf("provably not-connected failure should retry, request = %+v", detail.Request)
	}
	if len(detail.Attempts) != 1 || detail.Attempts[0].ConnectedAt != nil {
		t.Fatalf("attempt = %+v", detail.Attempts)
	}
	if detail.Request.NextAttemptAt == nil {
		t.Fatal("retry was not scheduled")
	}
	balance, err := h.credits.Balance(ctx, h.user.ID)
	if err != nil || balance.Available != 2 || balance.Reserved != 0 {
		t.Fatalf("not-connected failure should release: %+v err=%v", balance, err)
	}
}

type commitFailingCreditAPI struct {
	calls.CreditAPI
	fail bool
}

func (f *commitFailingCreditAPI) WithCreditTx(ctx context.Context, userID domain.UserID, fn func(ports.CreditTx) error) error {
	if !f.fail {
		return f.CreditAPI.WithCreditTx(ctx, userID, fn)
	}
	return f.CreditAPI.WithCreditTx(ctx, userID, func(tx ports.CreditTx) error {
		if err := fn(tx); err != nil {
			return err
		}
		return errors.New("injected credit commit failure")
	})
}

type failingFinalizeStore struct {
	ports.CallStore
	fail bool
}

func (s *failingFinalizeStore) FinalizeAttempt(ctx context.Context, in domain.AttemptFinalization) (domain.CallRequest, error) {
	if s.fail {
		return domain.CallRequest{}, errors.New("injected store finalization failure")
	}
	return s.CallStore.FinalizeAttempt(ctx, in)
}

func finishConnectedAttempt(t *testing.T, h *stage4aHarness, outcome domain.Outcome) {
	t.Helper()
	ctx := context.Background()
	h.driveOnce(t)
	if _, err := h.store.CallStore().MarkCalling(ctx, h.user.ID, h.request.ID, h.clock); err != nil {
		t.Fatalf("MarkCalling: %v", err)
	}
	attempts, err := h.store.CallStore().ListAttemptsByRequest(ctx, h.user.ID, h.request.ID)
	if err != nil || len(attempts) != 1 {
		t.Fatalf("attempts = %+v err=%v", attempts, err)
	}
	for _, status := range []domain.CallAttemptStatus{domain.AttemptDialing, domain.AttemptRinging, domain.AttemptInCall} {
		if _, err := h.store.CallStore().UpdateAttempt(ctx, attempts[0].ID, func(a *domain.CallAttempt) error {
			a.Status = status
			return nil
		}); err != nil {
			t.Fatalf("advance attempt: %v", err)
		}
	}
	if _, err := h.store.CallStore().UpdateAttempt(ctx, attempts[0].ID, func(a *domain.CallAttempt) error {
		a.Status = domain.AttemptFinished
		out := outcome
		a.Outcome = &out
		return nil
	}); err != nil {
		t.Fatalf("finish attempt: %v", err)
	}
}

func ledgerKindCount(t *testing.T, h *stage4aHarness, requestID domain.CallRequestID, kind domain.CreditLedgerKind) int {
	t.Helper()
	entries, _, err := h.credits.Ledger(context.Background(), h.user.ID, 100, "")
	if err != nil {
		t.Fatalf("Ledger: %v", err)
	}
	count := 0
	for _, e := range entries {
		if e.RequestID != nil && *e.RequestID == requestID && e.Kind == kind {
			count++
		}
	}
	return count
}

func TestStage4ACreditCommitFailureLeavesRecoverablePlan(t *testing.T) {
	ctx := context.Background()
	h := newStage4aHarness(t, domain.Outcome{Kind: domain.OutcomeBooked, Detail: "booked"})
	start := time.Now().UTC().Add(24 * time.Hour)
	end := start.Add(30 * time.Minute)
	finishConnectedAttempt(t, h, domain.Outcome{Kind: domain.OutcomeBooked, Detail: "booked", BookedSlot: &domain.BookedSlot{
		DateTime: start, EndsAt: &end, Doctor: "Dr Synthetic", Practice: "Synthetic Practice One", ConfirmationCode: "FAULT-CONF",
	}})
	original := h.service.Credits
	h.service.Credits = &commitFailingCreditAPI{CreditAPI: original, fail: true}
	if err := h.service.RunOnce(ctx); err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	detail, err := h.service.GetRequestDetail(ctx, h.user.ID, h.request.ID)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Request.Status == domain.RequestCompleted || len(detail.Attempts) != 1 ||
		detail.Attempts[0].FinalizationState != "crediting" || detail.Attempts[0].FinalizationPlan == nil {
		t.Fatalf("credit failure should leave a recoverable crediting plan: request=%+v attempts=%+v", detail.Request, detail.Attempts)
	}
	balance, err := h.credits.Balance(ctx, h.user.ID)
	if err != nil || balance.Available != 1 || balance.Reserved != 1 {
		t.Fatalf("credit failure must roll back the ledger action: %+v err=%v", balance, err)
	}
	h.service.Credits = original
	if err := h.service.RunOnce(ctx); err != nil {
		t.Fatalf("recovery RunOnce: %v", err)
	}
	detail, err = h.service.GetRequestDetail(ctx, h.user.ID, h.request.ID)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Request.Status != domain.RequestCompleted || detail.Request.Outcome == nil ||
		detail.Request.Outcome.Kind != domain.OutcomeBooked {
		t.Fatalf("recovery did not finalize the booked request: %+v", detail.Request)
	}
	reserved, consumed, err := h.credits.RequestCreditUsage(ctx, h.user.ID, h.request.ID)
	if err != nil || reserved != 0 || consumed != 1 {
		t.Fatalf("recovered credit usage = %d/%d err=%v", reserved, consumed, err)
	}
	if n := ledgerKindCount(t, h, h.request.ID, domain.CreditConsume); n != 1 {
		t.Fatalf("consume ledger entries = %d, want 1", n)
	}
}

func TestStage4AStoreFinalizeFailureLeavesRecoverablePlan(t *testing.T) {
	ctx := context.Background()
	h := newStage4aHarness(t, domain.Outcome{Kind: domain.OutcomeBooked, Detail: "booked"})
	finishConnectedAttempt(t, h, domain.Outcome{Kind: domain.OutcomeAborted, Detail: "aborted", AbortSource: domain.AbortSystem})
	original := h.service.Store
	h.service.Store = &failingFinalizeStore{CallStore: original, fail: true}
	if err := h.service.RunOnce(ctx); err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	detail, err := h.service.GetRequestDetail(ctx, h.user.ID, h.request.ID)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Request.Status == domain.RequestCompleted || len(detail.Attempts) != 1 ||
		detail.Attempts[0].FinalizationState != "crediting" || detail.Attempts[0].FinalizationPlan == nil {
		t.Fatalf("store failure should leave a recoverable crediting plan: request=%+v attempts=%+v", detail.Request, detail.Attempts)
	}
	balance, err := h.credits.Balance(ctx, h.user.ID)
	if err != nil || balance.Available != 2 || balance.Reserved != 0 {
		t.Fatalf("credit should already be durable before store finalization: %+v err=%v", balance, err)
	}
	h.service.Store = original
	if err := h.service.RunOnce(ctx); err != nil {
		t.Fatalf("recovery RunOnce: %v", err)
	}
	detail, err = h.service.GetRequestDetail(ctx, h.user.ID, h.request.ID)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Request.Status != domain.RequestCompleted || detail.Request.Outcome == nil ||
		detail.Request.Outcome.Kind != domain.OutcomeAborted ||
		detail.Request.Outcome.AbortSource != domain.AbortSystem {
		t.Fatalf("recovery did not finalize the terminal abort: %+v", detail.Request)
	}
	reserved, consumed, err := h.credits.RequestCreditUsage(ctx, h.user.ID, h.request.ID)
	if err != nil || reserved != 0 || consumed != 0 {
		t.Fatalf("recovered release usage = %d/%d err=%v", reserved, consumed, err)
	}
	if n := ledgerKindCount(t, h, h.request.ID, domain.CreditRelease); n != 1 {
		t.Fatalf("release ledger entries = %d, want 1", n)
	}
}

type barrierPendingStore struct {
	ports.CallStore
	mu         sync.Mutex
	arrived    int
	ready      chan struct{}
	violations int
}

func newBarrierPendingStore(base ports.CallStore) *barrierPendingStore {
	return &barrierPendingStore{CallStore: base, ready: make(chan struct{})}
}

func (s *barrierPendingStore) ListPendingFinalizationAttempts(ctx context.Context) ([]domain.CallAttempt, error) {
	attempts, err := s.CallStore.ListPendingFinalizationAttempts(ctx)
	s.mu.Lock()
	s.arrived++
	if s.arrived == 2 {
		close(s.ready)
	}
	ready := s.ready
	s.mu.Unlock()
	select {
	case <-ready:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return attempts, err
}

func (s *barrierPendingStore) UpdateAttempt(ctx context.Context, id domain.CallID, fn func(*domain.CallAttempt) error) (domain.CallAttempt, error) {
	before, err := s.GetAttempt(ctx, id)
	if err != nil {
		return domain.CallAttempt{}, err
	}
	after, err := s.CallStore.UpdateAttempt(ctx, id, fn)
	s.mu.Lock()
	if err == nil && before.FinalizationState == "finalized" && after.FinalizationState == "crediting" {
		s.violations++
	}
	s.mu.Unlock()
	return after, err
}

func TestStage4AConcurrentDuplicateFinalizationIsIdempotent(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	h := newStage4aHarness(t, domain.Outcome{Kind: domain.OutcomeBooked, Detail: "booked"})
	start := time.Now().UTC().Add(24 * time.Hour)
	end := start.Add(30 * time.Minute)
	finishConnectedAttempt(t, h, domain.Outcome{Kind: domain.OutcomeBooked, Detail: "booked", BookedSlot: &domain.BookedSlot{
		DateTime: start, EndsAt: &end, Doctor: "Dr Synthetic", Practice: "Synthetic Practice One", ConfirmationCode: "RACE-FINAL-CONF",
	}})
	h.service.Store = newBarrierPendingStore(h.store.CallStore())
	goCh := make(chan struct{})
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() {
			<-goCh
			errs <- h.service.RunOnce(ctx)
		}()
	}
	close(goCh)
	for i := 0; i < 2; i++ {
		if err := <-errs; err != nil {
			t.Fatalf("concurrent RunOnce: %v", err)
		}
	}
	detail, err := h.service.GetRequestDetail(ctx, h.user.ID, h.request.ID)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Request.Status != domain.RequestCompleted || detail.Request.Outcome == nil ||
		detail.Request.Outcome.Kind != domain.OutcomeBooked {
		t.Fatalf("request = %+v", detail.Request)
	}
	if len(detail.Attempts) != 1 || detail.Attempts[0].FinalizationState != "finalized" {
		t.Fatalf("attempt = %+v", detail.Attempts)
	}
	if detail.Appointment == nil {
		t.Fatal("booked appointment missing after duplicate finalization")
	}
	pending, err := h.store.CallStore().ListPendingFinalizationAttempts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(pending) != 0 {
		t.Fatalf("stuck crediting attempts: %+v", pending)
	}
	guard := h.service.Store.(*barrierPendingStore)
	guard.mu.Lock()
	violations := guard.violations
	guard.mu.Unlock()
	if violations != 0 {
		t.Fatalf("finalized attempt transitioned back to crediting %d times", violations)
	}
	if n := ledgerKindCount(t, h, h.request.ID, domain.CreditConsume); n != 1 {
		t.Fatalf("consume ledger entries = %d, want 1", n)
	}
	balance, err := h.credits.Balance(ctx, h.user.ID)
	if err != nil || balance.Available != 1 || balance.Reserved != 0 {
		t.Fatalf("balance = %+v err=%v", balance, err)
	}
	appointments, err := h.store.CallStore().ListAppointments(ctx, h.user.ID)
	if err != nil || len(appointments) != 1 {
		t.Fatalf("appointments = %+v err=%v", appointments, err)
	}
}
