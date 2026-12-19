//go:build postgres

package postgres_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	cataloguefixture "github.com/artemidius/insteadly/internal/adapters/catalogue/fixture"
	"github.com/artemidius/insteadly/internal/core/credits"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

func TestStage4ACallAttemptStoreLedgerAndAppointmentRoundTrip(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, testDSN)
	if err != nil {
		t.Fatalf("pgx.Connect: %v", err)
	}
	defer func() { _ = conn.Close(ctx) }()
	suffix := time.Now().UnixNano()
	practiceID := fmt.Sprintf("stage4a-practice-%d", suffix)
	cardID := fmt.Sprintf("stage4a-card-%d", suffix)
	requestID := fmt.Sprintf("stage4a-request-%d", suffix)
	now := time.Now().UTC()
	user, _, err := store.UpsertFirebaseUser(ctx, domain.FirebaseUserInput{
		FirebaseUID: fmt.Sprintf("stage4a-uid-%d", suffix), Email: fmt.Sprintf("stage4a-%d@example.test", suffix),
		EmailVerified: true, PhoneNumber: "+99900000000", PhoneVerified: true, PhoneVerifiedAt: &now,
	})
	if err != nil {
		t.Fatalf("UpsertFirebaseUser: %v", err)
	}
	if _, err := conn.Exec(ctx, `INSERT INTO directory_practices
		(id, market_id, name, phone_e164, address_line1, postal_code, city, country_code, languages,
		 specialty_codes, opening_hours, source_name, source_url, source_license, last_verified_at,
		 verification_status, is_synthetic, version, created_at, updated_at)
		VALUES ($1,'at-vienna','Synthetic Practice One','+99900000001','1 Synthetic Street','1010','Test City','AT',
		 ARRAY['de','en'], ARRAY['general_medicine'], $2::jsonb, 'Synthetic test directory fixture',
		 'https://example.invalid/synthetic-directory','Test fixture only', $3, 'verified', false, 1, $3, $3)`,
		practiceID, `{"timezone":"Europe/Vienna","days":[{"day":1,"ranges":[{"open":"09:00","close":"12:00"}]}]}`, now); err != nil {
		t.Fatalf("insert practice: %v", err)
	}
	if _, err := conn.Exec(ctx, `INSERT INTO call_cards
		(id,user_id,market_id,locale,status,revision,target_mode,target_practice_id,target_max_credit_spend,card,confirmed_at,created_at,updated_at)
		VALUES ($1,$2,'at-vienna','en','confirmed',1,'specific_practice',$3,1,'{}',$4,$4,$4)`,
		cardID, string(user.ID), practiceID, now); err != nil {
		t.Fatalf("insert card: %v", err)
	}
	if _, err := conn.Exec(ctx, `INSERT INTO call_requests
		(id,card_id,user_id,market_id,locale,target_mode,target_practice_id,target_max_credit_spend,
		 call_language,authorization_attested,authorized_at,status,confirmed_at,created_at,updated_at)
		VALUES ($1,$2,$3,'at-vienna','en','specific_practice',$4,1,'de',true,$5,'confirmed',$5,$5,$5)`,
		requestID, cardID, string(user.ID), practiceID, now); err != nil {
		t.Fatalf("insert request: %v", err)
	}
	snapshot, err := json.Marshal(domain.Practice{
		ID: domain.PracticeID(practiceID), MarketID: "at-vienna", Name: "Synthetic Practice One",
		PhoneE164: "+99900000001", OpeningHours: domain.OpeningHours{Timezone: "Europe/Vienna", Days: []domain.OpeningDay{{Day: 1, Ranges: []domain.OpeningRange{{Open: "09:00", Close: "12:00"}}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	candidateID := domain.NewCallRequestCandidateID()
	if _, err := conn.Exec(ctx, `INSERT INTO call_request_candidates
		(id,request_id,practice_id,practice_snapshot,status,position,attempt_count,created_at)
		VALUES ($1,$2,$3,$4,'selected',1,0,$5)`, candidateID, requestID, practiceID, snapshot, now); err != nil {
		t.Fatalf("insert candidate: %v", err)
	}
	catalogue, err := cataloguefixture.New()
	if err != nil {
		t.Fatal(err)
	}
	creditSvc := &credits.Service{Store: store, Catalogue: catalogue, Requests: store}
	if _, err := creditSvc.GrantAdmin(ctx, credits.AdminGrantInput{
		UserID: user.ID, Credits: 1, MarketID: "at-vienna", MarketTimezone: "Europe/Vienna",
		ExpiresAt: now.Add(time.Hour), Actor: "pg-test", Reason: "stage4a", IdempotencyKey: "stage4a-grant-" + requestID,
	}); err != nil {
		t.Fatalf("GrantAdmin: %v", err)
	}
	callsStore := store.CallStore()
	attemptID := domain.NewCallID()
	attempt := domain.CallAttempt{
		ID: attemptID, RequestID: domain.CallRequestID(requestID), UserID: user.ID,
		CandidateID: candidateID, PracticeID: domain.PracticeID(practiceID), AttemptNumber: 1,
		Status: domain.AttemptPreparing, DialPractice: domain.Practice{
			ID: domain.PracticeID(practiceID), MarketID: "at-vienna", Name: "Synthetic Practice One",
			PhoneE164: "+99900000001", OpeningHours: domain.OpeningHours{Timezone: "Europe/Vienna"},
		},
		LanguagePack: "de", STTLanguage: "de-CUSTOM", TTSVoice: "voice-custom", MarketTimezone: "Europe/Berlin",
	}
	if _, err := callsStore.CreateAttempt(ctx, attempt); err != nil {
		t.Fatalf("CreateAttempt: %v", err)
	}
	storedAttempt, err := callsStore.GetAttempt(ctx, attemptID)
	if err != nil {
		t.Fatalf("GetAttempt: %v", err)
	}
	if storedAttempt.LanguagePack != "de" || storedAttempt.STTLanguage != "de-CUSTOM" ||
		storedAttempt.TTSVoice != "voice-custom" || storedAttempt.MarketTimezone != "Europe/Berlin" {
		t.Fatalf("persisted profile/timezone = %+v", storedAttempt)
	}
	// One-active-attempt constraint.
	second := attempt
	second.ID = domain.NewCallID()
	second.AttemptNumber = 2
	if _, err := callsStore.CreateAttempt(ctx, second); !errors.Is(err, ports.ErrConflict) {
		t.Fatalf("second active attempt err = %v, want conflict", err)
	}
	callID := attemptID
	reservation, err := creditSvc.Reserve(ctx, credits.ReserveInput{
		UserID: user.ID, RequestID: domain.CallRequestID(requestID), CallID: &callID,
		Actor: "pg-test", Reason: "stage4a", IdempotencyKey: "stage4a-reserve-" + requestID,
	})
	if err != nil {
		t.Fatalf("Reserve: %v", err)
	}
	// One outstanding reservation per request.
	otherCall := domain.NewCallID()
	if _, err := creditSvc.Reserve(ctx, credits.ReserveInput{
		UserID: user.ID, RequestID: domain.CallRequestID(requestID), CallID: &otherCall,
		Actor: "pg-test", Reason: "duplicate", IdempotencyKey: "stage4a-reserve-dup-" + requestID,
	}); !errors.Is(err, ports.ErrConflict) {
		t.Fatalf("second reservation err = %v, want conflict", err)
	}
	if _, err := callsStore.ScheduleAttempt(ctx, user.ID, domain.CallRequestID(requestID), attemptID,
		reservation.ID, now, now); err != nil {
		t.Fatalf("ScheduleAttempt: %v", err)
	}
	if _, err := callsStore.MarkCalling(ctx, user.ID, domain.CallRequestID(requestID), now); err != nil {
		t.Fatalf("MarkCalling: %v", err)
	}
	for _, status := range []domain.CallAttemptStatus{domain.AttemptDialing, domain.AttemptRinging, domain.AttemptInCall, domain.AttemptFinished} {
		if _, err := callsStore.UpdateAttempt(ctx, attemptID, func(a *domain.CallAttempt) error {
			a.Status = status
			if status == domain.AttemptFinished {
				a.Outcome = &domain.Outcome{Kind: domain.OutcomeBooked, Detail: "booked"}
			}
			return nil
		}); err != nil {
			t.Fatalf("UpdateAttempt %s: %v", status, err)
		}
	}
	if _, err := creditSvc.Consume(ctx, credits.ConsumeInput{
		UserID: user.ID, ReservationID: reservation.ID, CallID: &callID,
		Actor: "pg-test", Reason: "connected", IdempotencyKey: "stage4a-consume-" + requestID,
	}); err != nil {
		t.Fatalf("Consume: %v", err)
	}
	start := now.Add(24 * time.Hour)
	appointment := &domain.Appointment{
		UserID: user.ID, RequestID: domain.CallRequestID(requestID), CandidateID: &candidateID,
		PracticeID: domain.PracticeID(practiceID), DoctorName: "Dr Synthetic",
		StartsAt: start, EndsAt: start.Add(30 * time.Minute), Timezone: "Europe/Vienna",
		ConfirmationReference: "CONF-PG", SourceCallID: &attemptID, Status: "confirmed",
	}
	finalization := domain.AttemptFinalization{
		AttemptID: attemptID, RequestID: domain.CallRequestID(requestID), UserID: user.ID,
		CandidateID: candidateID, CandidateStatus: domain.CandidateBooked,
		RequestStatus:  domain.RequestCompleted,
		RequestOutcome: &domain.Outcome{Kind: domain.OutcomeBooked, Detail: "booked"},
		Appointment:    appointment, Now: now, ConsumeCredit: true,
	}
	if _, err := callsStore.UpdateAttempt(ctx, attemptID, func(a *domain.CallAttempt) error {
		a.FinalizationPlan = &finalization
		a.FinalizationState = "crediting"
		return nil
	}); err != nil {
		t.Fatalf("persist finalization plan: %v", err)
	}
	planned, err := callsStore.GetAttempt(ctx, attemptID)
	if err != nil {
		t.Fatalf("GetAttempt plan: %v", err)
	}
	if planned.FinalizationState != "crediting" || planned.FinalizationPlan == nil ||
		planned.FinalizationPlan.RequestStatus != domain.RequestCompleted || !planned.FinalizationPlan.ConsumeCredit {
		t.Fatalf("finalization plan = %+v", planned)
	}
	final, err := callsStore.FinalizeAttempt(ctx, finalization)
	if err != nil {
		t.Fatalf("FinalizeAttempt: %v", err)
	}
	if final.Status != domain.RequestCompleted || final.Outcome == nil || final.Outcome.Kind != domain.OutcomeBooked {
		t.Fatalf("final request = %+v", final)
	}
	// Idempotent repeat must not create a second appointment.
	if _, err := callsStore.FinalizeAttempt(ctx, domain.AttemptFinalization{
		AttemptID: attemptID, RequestID: domain.CallRequestID(requestID), UserID: user.ID,
		CandidateID: candidateID, CandidateStatus: domain.CandidateBooked,
		RequestStatus:  domain.RequestCompleted,
		RequestOutcome: &domain.Outcome{Kind: domain.OutcomeBooked, Detail: "booked"},
		Appointment:    appointment, Now: now,
	}); err != nil {
		t.Fatalf("repeat FinalizeAttempt: %v", err)
	}
	appointments, err := store.ListAppointments(ctx, user.ID)
	if err != nil {
		t.Fatalf("ListAppointments: %v", err)
	}
	if len(appointments) != 1 || appointments[0].DoctorName != "Dr Synthetic" || appointments[0].PracticeName != "Synthetic Practice One" ||
		appointments[0].ConfirmationReference != "CONF-PG" || appointments[0].CandidateID == nil || *appointments[0].CandidateID != candidateID {
		t.Fatalf("appointments = %+v", appointments)
	}
	balance, err := creditSvc.Balance(ctx, user.ID)
	if err != nil || balance.Available != 0 || balance.Reserved != 0 {
		t.Fatalf("balance = %+v err=%v", balance, err)
	}
	if _, err := store.GetAppointment(ctx, user.ID, appointments[0].ID); err != nil {
		t.Fatalf("GetAppointment: %v", err)
	}
}
