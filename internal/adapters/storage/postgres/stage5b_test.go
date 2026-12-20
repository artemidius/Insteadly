//go:build postgres

package postgres_test

import (
	"context"
	"testing"
	"time"

	directoryfixture "github.com/artemidius/insteadly/internal/adapters/directory/fixture"
	"github.com/artemidius/insteadly/internal/core/dataprivacy"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
	"github.com/artemidius/insteadly/internal/core/support"
)

const pgStage5BPolicy = `{
  "version": "synthetic-pg-test-1",
  "retention": {
    "transcript_segments": {"mode": "record_expiry"},
    "call_health": {"period": "P30D"},
    "notifications": {"period": "P30D"},
    "email_suppressions": {"period": "P30D"},
    "legal_acceptances": {"period": "P365D", "on_account_deletion": "delete"},
    "data_rights_records": {"period": "P365D"},
    "support_request": {"retain": true},
    "support_audit": {"retain": true},
    "financial_records": {"purge": false}
  },
  "export": {"include_support_audit_summaries": false, "include_support_requests": false, "include_third_party_speech": false}
}`

func TestStage5BPostgresRetentionDetachAndDeletion(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	now := time.Now().UTC()
	old := now.AddDate(0, -4, 0)

	user, _, err := store.UpsertFirebaseUser(ctx, domain.FirebaseUserInput{
		FirebaseUID: "pg-privacy-user", Email: "pg-privacy@example.test", EmailVerified: true,
		PhoneNumber: "+99900000000", PhoneVerified: true, PhoneVerifiedAt: &now,
	})
	if err != nil {
		t.Fatal(err)
	}
	other, _, err := store.UpsertFirebaseUser(ctx, domain.FirebaseUserInput{
		FirebaseUID: "pg-privacy-other", Email: "pg-privacy-other@example.test", EmailVerified: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	admin, _, err := store.UpsertFirebaseUser(ctx, domain.FirebaseUserInput{
		FirebaseUID: "pg-privacy-admin", Email: "pg-privacy-admin@example.test", EmailVerified: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertSupportOperator(ctx, domain.SupportOperator{
		UserID: admin.ID, Role: domain.SupportRolePrivacyAdmin, Status: domain.SupportStatusActive,
		CreatedAt: now, CreatedBy: "synthetic-test",
	}); err != nil {
		t.Fatal(err)
	}

	enqueue := func(u domain.User, dedupe string) {
		t.Helper()
		ok, err := store.EnqueueNotification(ctx, domain.NotificationEvent{
			ID: domain.NewNotificationEventID(), UserID: u.ID, Kind: domain.NotificationCallOutcome,
			SubjectType: domain.NotificationSubjectCallRequest, SubjectID: "request-" + dedupe,
			Outcome: domain.NotifyOutcomeBooked, OccurredAt: old, CreatedAt: old, DedupeKey: dedupe,
		}, ports.NotificationChannels{InApp: true})
		if err != nil || !ok {
			t.Fatalf("EnqueueNotification: %v ok=%v", err, ok)
		}
	}
	enqueue(user, "pg-old-user")
	enqueue(other, "pg-old-other")
	if err := store.RecordLegalAcceptance(ctx, user.ID, domain.LegalDocumentVersion{
		ID: "privacy", Version: "v1", EffectiveDate: "2026-01-01", Title: "Privacy",
	}, "en", old); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveNotificationPreference(ctx, domain.NotificationPreference{
		UserID: other.ID, Locale: "en", CallOutcomesInApp: true, UpdatedAt: old,
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.CreateSession(ctx, domain.Session{
		TokenHash: "synthetic-pg-expired-session", UserID: user.ID, ExpiresAt: old, CreatedAt: old,
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.ConsumeIdentityToken(ctx, "synthetic-pg-expired-token", old, old.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := store.RecordEmailSuppression(ctx, domain.EmailSuppression{
		RecipientHash: "synthetic-pg-suppression", Reason: "bounce", Source: "synthetic",
		CreatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	// Call request + attempt + transcript. A directory practice row is required by the
	// attempt FK; the fixture is synthetic and local to the test container.
	fixture, err := directoryfixture.New()
	if err != nil {
		t.Fatal(err)
	}
	batch := fixture.Batch()
	for i := range batch.Practices {
		batch.Practices[i].VerificationStatus = domain.VerificationVerified
		batch.Practices[i].IsSynthetic = false
	}
	for i := range batch.Doctors {
		batch.Doctors[i].VerificationStatus = domain.VerificationVerified
		batch.Doctors[i].IsSynthetic = false
	}
	if err := store.ImportDirectory(ctx, domain.DirectoryImportRun{
		ID: domain.NewDirectoryImportRunID(), Operator: "test-operator",
		SourceName: "synthetic fixture", SourceURL: "https://example.invalid/source",
		SourceLicense: "synthetic licence", FileSHA256: "hash", RecordCount: len(batch.Practices),
		StartedAt: now, CompletedAt: now,
	}, batch); err != nil {
		t.Fatal(err)
	}
	practiceID := batch.Practices[0].ID
	// Standalone card with no request: same call-health class, ages by creation.
	standalone := domain.CallCard{
		ID: domain.NewCallCardID(), UserID: user.ID, MarketID: "at-vienna", Locale: "en",
		Status: domain.CallCardDraft, Revision: 1,
		Target:      domain.CallCardTarget{Mode: domain.TargetSpecificPractice, PracticeID: &practiceID, MaxCreditSpend: 1},
		Preferences: domain.CallCardPreferences{CallLanguage: "de"}, CreatedAt: old, UpdatedAt: old,
	}
	if _, err := store.CreateCallCard(ctx, standalone); err != nil {
		t.Fatal(err)
	}

	card := domain.CallCard{
		ID: domain.NewCallCardID(), UserID: user.ID, MarketID: "at-vienna", Locale: "en",
		Status: domain.CallCardDraft, Revision: 1,
		Target:      domain.CallCardTarget{Mode: domain.TargetSpecificPractice, PracticeID: &practiceID, MaxCreditSpend: 1},
		Preferences: domain.CallCardPreferences{CallLanguage: "de"},
	}
	if _, err := store.CreateCallCard(ctx, card); err != nil {
		t.Fatal(err)
	}
	var candidateID string
	req, _, err := store.ConfirmCallCard(ctx, user.ID, card.ID, 1, nil, old, old, func(c domain.CallCard) (domain.CallRequest, error) {
		req := domain.CallRequest{
			ID: domain.NewCallRequestID(), UserID: user.ID, CardID: c.ID, MarketID: c.MarketID,
			Locale: c.Locale, Target: c.Target, CallLanguage: "de", Status: "confirmed",
			ConfirmedAt: old, CreatedAt: old, UpdatedAt: old,
		}
		candidateID = domain.NewCallRequestCandidateID()
		req.Candidates = []domain.CallRequestCandidate{{
			ID: candidateID, RequestID: req.ID, PracticeID: practiceID,
			PracticeSnapshot: domain.Practice{ID: practiceID, MarketID: c.MarketID, Name: "Synthetic Practice"},
			Status:           "selected", Position: 1, CreatedAt: old,
		}}
		return req, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	call := domain.NewCallID()
	if _, err := store.CallStore().CreateAttempt(ctx, domain.CallAttempt{
		ID: call, RequestID: req.ID, UserID: user.ID, CandidateID: candidateID,
		PracticeID: practiceID, AttemptNumber: 1, Status: domain.AttemptPreparing,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.CallStore().UpdateAttempt(ctx, call, func(a *domain.CallAttempt) error {
		a.Status = domain.AttemptCancelled
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.CallStore().CancelRequestPreDial(ctx, user.ID, req.ID, "owner", old); err != nil {
		t.Fatal(err)
	}
	if _, err := store.TranscriptStore().AppendTranscriptSegment(ctx, ports.TranscriptAppend{
		RequestID: req.ID, CallID: call, UserID: user.ID, Speaker: domain.SpeakerAssistant,
		OriginalText: "synthetic postgres transcript", OriginalLanguage: "de", TargetLanguage: "en",
		TranslationState: domain.TranslationNotNeeded, OccurredAt: old, Now: old, RetentionExpiresAt: &old,
	}); err != nil {
		t.Fatal(err)
	}

	// Financial rows reference the call request; the migration must detach, not cascade.
	lotID := domain.NewCreditLotID()
	resID := domain.NewCreditReservationID()
	if err := store.WithUserLock(ctx, user.ID, func(tx ports.CreditTx) error {
		if err := tx.InsertLot(domain.CreditLot{
			ID: lotID, UserID: user.ID, Source: domain.CreditLotAdminGrant, MarketID: "at-vienna",
			MarketTimezone: "Europe/Vienna", CreditsGranted: 2, ExpiresAt: now.AddDate(0, 1, 0),
			GrantedBy: "operator", GrantReason: "synthetic", CreatedAt: old,
		}); err != nil {
			return err
		}
		if err := tx.InsertReservation(domain.CreditReservation{
			ID: resID, UserID: user.ID, LotID: lotID, RequestID: req.ID, Credits: 1,
			State: domain.ReservationReserved, IdempotencyKey: "pg-res-" + string(resID),
			ReservedAt: old,
		}); err != nil {
			return err
		}
		return tx.InsertLedger(domain.CreditLedgerEntry{
			ID: domain.NewCreditLedgerEntryID(), UserID: user.ID, LotID: lotID,
			ReservationID: &resID, RequestID: &req.ID, Kind: domain.CreditReserve,
			Credits: 1, Actor: "calls", Reason: "synthetic reserve",
			IdempotencyKey: "pg-ledger-" + string(resID), CreatedAt: old,
		})
	}); err != nil {
		t.Fatalf("seed financial: %v", err)
	}

	policy, err := dataprivacy.ParsePolicy([]byte(pgStage5BPolicy))
	if err != nil {
		t.Fatal(err)
	}
	svc := &dataprivacy.Service{
		Store: store, Policy: policy, Notifications: store, Support: store,
		Authorizer: &support.Service{Store: store, Users: store}, Auth: store,
		Identity: store, CardStore: store, CallStore: store.CallStore(), Transcript: store,
		Now: func() time.Time { return now },
	}
	hold, err := svc.AddHold(ctx, dataprivacy.HoldInput{
		UserID: string(user.ID), DataClass: domain.DataClassNotifications,
		ReasonCode: "legal_matter", TicketRef: "ticket-1", Actor: string(admin.ID),
	})
	if err != nil {
		t.Fatal(err)
	}
	result, err := svc.RunRetention(ctx, string(admin.ID), "synthetic postgres run")
	if err != nil {
		t.Fatalf("RunRetention: %v", err)
	}
	if !result.Claimed {
		t.Fatal("retention did not claim")
	}
	if result.Counts[domain.DataClassTranscript] != 1 {
		t.Fatalf("transcript deleted = %d", result.Counts[domain.DataClassTranscript])
	}
	if result.Counts[domain.DataClassCallHealth] == 0 {
		t.Fatalf("call health not deleted: %+v", result.Counts)
	}
	if result.Counts[domain.DataClassNotifications] == 0 {
		t.Fatalf("other user's notifications were not deleted: %+v", result.Counts)
	}
	if result.Counts[domain.DataClassIdentitySession] == 0 {
		t.Fatalf("expired sessions/token uses were not cleaned: %+v", result.Counts)
	}
	if _, err := store.GetCallCard(ctx, user.ID, standalone.ID); err == nil {
		t.Fatal("standalone call card was not deleted")
	}
	if ok := func() bool {
		_, ok, _ := store.GetNotificationPreference(ctx, other.ID)
		return ok
	}(); ok {
		t.Fatal("stale notification preference was not deleted")
	}
	if n, _ := store.CountRetentionCandidates(ctx, domain.DataClassIdentitySession, now, now, ""); n != 0 {
		t.Fatalf("expired sessions/token uses remain: %d", n)
	}
	// The held user's notifications survive, and call request references detach while
	// purchase/credit rows stay.
	if events, err := store.ListNotificationEventsForUser(ctx, user.ID, 10); err != nil || len(events) != 1 {
		t.Fatalf("held notifications = %d, %v", len(events), err)
	}
	if _, err := store.CallStore().GetCallRequest(ctx, user.ID, req.ID); err == nil {
		t.Fatal("call request was not deleted")
	}
	reservation, err := store.GetReservation(ctx, user.ID, resID)
	if err != nil {
		t.Fatalf("reservation should be retained: %v", err)
	}
	if reservation.RequestID != "" {
		t.Fatalf("reservation request reference not detached: %q", reservation.RequestID)
	}
	ledger, err := store.ListAllLedger(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(ledger) != 1 || ledger[0].RequestID != nil {
		t.Fatalf("ledger request reference not detached: %+v", ledger)
	}
	if n, err := store.CountUserClass(ctx, user.ID, domain.DataClassFinancial); err != nil || n < 2 {
		t.Fatalf("financial records = %d, %v", n, err)
	}

	// Account deletion after release removes the remaining health data and retains
	// financial rows and proof.
	if err := svc.ReleaseHold(ctx, hold.ID, string(admin.ID), "closed"); err != nil {
		t.Fatal(err)
	}
	suppressionHold, err := svc.AddHold(ctx, dataprivacy.HoldInput{
		UserID: string(user.ID), DataClass: domain.DataClassEmailSuppressions,
		ReasonCode: "legal_matter", TicketRef: "ticket-suppression", Actor: string(admin.ID),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateOrGetDeletionRequest(ctx, user.ID, now); err != nil {
		t.Fatal(err)
	}
	if err := store.CompleteIdentityDeletion(ctx, user.ID, now); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ProcessDeletions(ctx, 10); err != nil {
		t.Fatalf("ProcessDeletions: %v", err)
	}
	delReq, found, err := store.GetAccountDeletionRequest(ctx, user.ID)
	if err != nil || !found {
		t.Fatalf("deletion request = %+v, %v, %v", delReq, found, err)
	}
	if delReq.DataState != domain.DeletionDataCompleted || delReq.DataCompletedAt == nil {
		t.Fatalf("deletion state = %s, want completed despite suppression hold", delReq.DataState)
	}
	if _, found, err := store.FindEmailSuppression(ctx, "synthetic-pg-suppression"); err != nil || !found {
		t.Fatalf("email suppression deleted on account deletion: found=%v err=%v", found, err)
	}
	steps, err := store.ListDeletionSteps(ctx, user.ID)
	if err != nil {
		t.Fatal(err)
	}
	suppressionRetained := false
	for _, step := range steps {
		if step.DataClass == domain.DataClassEmailSuppressions && step.State == domain.DeletionStepRetained {
			suppressionRetained = true
		}
	}
	if !suppressionRetained {
		t.Fatalf("no retained suppression proof: %+v", steps)
	}
	if _, err := store.DeleteUserClass(ctx, user.ID, domain.DataClassEmailSuppressions); err != nil {
		t.Fatal(err)
	}
	if n, _ := store.DeleteUserClass(ctx, user.ID, domain.DataClassEmailSuppressions); n != 0 {
		t.Fatalf("DeleteUserClass(suppressions) = %d, want 0", n)
	}
	if _, found, _ := store.FindEmailSuppression(ctx, "synthetic-pg-suppression"); !found {
		t.Fatal("suppression deleted by store call")
	}
	if n, _ := store.CountUserClass(ctx, user.ID, domain.DataClassNotifications); n != 0 {
		t.Fatalf("notifications remain: %d", n)
	}
	if n, _ := store.CountUserClass(ctx, user.ID, domain.DataClassLegalAcceptances); n != 0 {
		t.Fatalf("legal acceptances remain: %d", n)
	}
	if n, _ := store.CountUserClass(ctx, user.ID, domain.DataClassFinancial); n < 2 {
		t.Fatalf("financial records deleted: %d", n)
	}
	if len(steps) == 0 {
		t.Fatal("deletion steps are empty")
	}
	// Other user untouched.
	if n, _ := store.CountUserClass(ctx, other.ID, domain.DataClassNotifications); n != 0 {
		t.Fatalf("other user notifications remain: %d", n)
	}
	_ = svc.ReleaseHold(ctx, suppressionHold.ID, string(admin.ID), "closed")
}
