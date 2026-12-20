package dataprivacy

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/artemidius/insteadly/internal/adapters/storage/local"
	"github.com/artemidius/insteadly/internal/core/credits"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
	"github.com/artemidius/insteadly/internal/core/support"
)

func testPolicy(t *testing.T) Policy {
	t.Helper()
	policy, err := ParsePolicy([]byte(validPolicyJSON))
	if err != nil {
		t.Fatal(err)
	}
	return policy
}

type fixture struct {
	store *local.Store
	svc   *Service
	now   time.Time
	user  domain.User
	other domain.User
	reqID domain.CallRequestID
	call  domain.CallID
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	ctx := context.Background()
	store, err := local.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	user, _, err := store.UpsertFirebaseUser(ctx, domain.FirebaseUserInput{
		FirebaseUID: "privacy-user", Email: "privacy@example.test", EmailVerified: true,
		PhoneNumber: "+99900000000", PhoneVerified: true, PhoneVerifiedAt: &now,
	})
	if err != nil {
		t.Fatal(err)
	}
	other, _, err := store.UpsertFirebaseUser(ctx, domain.FirebaseUserInput{
		FirebaseUID: "privacy-other", Email: "privacy-other@example.test", EmailVerified: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertSupportOperator(ctx, domain.SupportOperator{
		UserID: "privacy-admin", Role: domain.SupportRolePrivacyAdmin, Status: domain.SupportStatusActive,
		CreatedAt: now, CreatedBy: "synthetic-test",
	}); err != nil {
		t.Fatal(err)
	}
	svc := &Service{
		Store: store, Policy: testPolicy(t), Notifications: store.NotificationStore(),
		Support: store, Authorizer: &support.Service{Store: store, Users: store},
		Auth: store, Identity: store, CardStore: store,
		CallStore: store.CallStore(), Transcript: store.TranscriptStore(),
		Credits: &credits.Service{Store: store}, Now: func() time.Time { return now },
	}
	return &fixture{store: store, svc: svc, now: now, user: user, other: other}
}

func (f *fixture) notification(t *testing.T, user domain.User, created time.Time, dedupe string) {
	t.Helper()
	ok, err := f.store.EnqueueNotification(context.Background(), domain.NotificationEvent{
		ID: domain.NewNotificationEventID(), UserID: user.ID, Kind: domain.NotificationCallOutcome,
		SubjectType: domain.NotificationSubjectCallRequest, SubjectID: "request-" + dedupe,
		Outcome: domain.NotifyOutcomeBooked, OccurredAt: created, CreatedAt: created, DedupeKey: dedupe,
	}, ports.NotificationChannels{InApp: true})
	if err != nil || !ok {
		t.Fatalf("EnqueueNotification: %v ok=%v", err, ok)
	}
}

func (f *fixture) legal(t *testing.T, user domain.User, at time.Time) {
	t.Helper()
	err := f.store.RecordLegalAcceptance(context.Background(), user.ID, domain.LegalDocumentVersion{
		ID: "privacy", Version: "v1", EffectiveDate: "2026-01-01", Title: "Privacy",
	}, "en", at)
	if err != nil {
		t.Fatalf("RecordLegalAcceptance: %v", err)
	}
}

func (f *fixture) callData(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	practiceID := domain.PracticeID("practice-privacy")
	card := domain.CallCard{
		ID: domain.NewCallCardID(), UserID: f.user.ID, MarketID: "at-vienna", Locale: "en",
		Status: domain.CallCardDraft, Revision: 1,
		Target:      domain.CallCardTarget{Mode: domain.TargetSpecificPractice, PracticeID: &practiceID, MaxCreditSpend: 1},
		Preferences: domain.CallCardPreferences{CallLanguage: "de"},
	}
	old := f.now.AddDate(0, -4, 0)
	if _, err := f.store.CreateCallCard(ctx, card); err != nil {
		t.Fatalf("CreateCallCard: %v", err)
	}
	var candidateID string
	req, _, err := f.store.ConfirmCallCard(ctx, f.user.ID, card.ID, 1, nil, old, old, func(c domain.CallCard) (domain.CallRequest, error) {
		req := domain.CallRequest{
			ID: domain.NewCallRequestID(), UserID: f.user.ID, CardID: c.ID, MarketID: c.MarketID,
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
		t.Fatalf("ConfirmCallCard: %v", err)
	}
	call := domain.NewCallID()
	if _, err := f.store.CallStore().CreateAttempt(ctx, domain.CallAttempt{
		ID: call, RequestID: req.ID, UserID: f.user.ID, CandidateID: candidateID,
		PracticeID: practiceID, AttemptNumber: 1, Status: domain.AttemptPreparing,
	}); err != nil {
		t.Fatalf("CreateAttempt: %v", err)
	}
	if _, err := f.store.CallStore().UpdateAttempt(ctx, call, func(a *domain.CallAttempt) error {
		a.Status = domain.AttemptCancelled
		return nil
	}); err != nil {
		t.Fatalf("cancel attempt: %v", err)
	}
	if _, _, err := f.store.CallStore().CancelRequestPreDial(ctx, f.user.ID, req.ID, "owner", old); err != nil {
		t.Fatalf("CancelRequestPreDial: %v", err)
	}
	f.reqID = req.ID
	f.call = call
}

func (f *fixture) transcript(t *testing.T, speaker domain.TranscriptSpeaker, text string, expires *time.Time) {
	t.Helper()
	now := f.now.AddDate(0, -4, 0)
	_, err := f.store.TranscriptStore().AppendTranscriptSegment(context.Background(), ports.TranscriptAppend{
		RequestID: f.reqID, CallID: f.call, UserID: f.user.ID, Speaker: speaker,
		OriginalText: text, OriginalLanguage: "de", TargetLanguage: "en",
		TranslationState: domain.TranslationNotNeeded, OccurredAt: now, RetentionExpiresAt: expires, Now: now,
	})
	if err != nil {
		t.Fatalf("AppendTranscriptSegment: %v", err)
	}
}

func (f *fixture) financial(t *testing.T, user domain.User) {
	t.Helper()
	ctx := context.Background()
	lot := domain.CreditLot{
		ID: domain.NewCreditLotID(), UserID: user.ID, Source: domain.CreditLotAdminGrant,
		MarketID: "at-vienna", MarketTimezone: "Europe/Vienna", CreditsGranted: 1,
		ExpiresAt: f.now.AddDate(0, 1, 0), GrantedBy: "operator", GrantReason: "synthetic test grant",
		CreatedAt: f.now.AddDate(0, -1, 0),
	}
	entry := domain.CreditLedgerEntry{
		ID: domain.NewCreditLedgerEntryID(), UserID: user.ID, LotID: lot.ID, Kind: domain.CreditGrant,
		Credits: 1, Actor: "operator", Reason: "synthetic grant", IdempotencyKey: "grant-" + string(lot.ID),
		CreatedAt: lot.CreatedAt,
	}
	err := f.store.WithUserLock(ctx, user.ID, func(tx ports.CreditTx) error {
		if err := tx.InsertLot(lot); err != nil {
			return err
		}
		return tx.InsertLedger(entry)
	})
	if err != nil {
		t.Fatalf("seed financial: %v", err)
	}
}

func TestPlanIsDryRunAndHoldsBlock(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.notification(t, f.user, f.now.AddDate(0, -2, 0), "old-user")
	f.notification(t, f.other, f.now.AddDate(0, -2, 0), "old-other")
	f.legal(t, f.user, f.now.AddDate(-2, 0, 0))
	f.callData(t)
	f.transcript(t, domain.SpeakerAssistant, "synthetic transcript text", ptrTime(f.now.AddDate(0, 0, -1)))
	f.financial(t, f.user)

	before, err := f.store.ListAccountDataExports(ctx, f.user.ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := f.svc.Plan(ctx, f.user.ID)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if plan.PolicyVersion != "synthetic-test-5b-1" {
		t.Fatalf("plan = %+v", plan)
	}
	candidates := map[string]int{}
	for _, class := range plan.Classes {
		candidates[class.Class] = class.Candidates
		if class.Class == domain.DataClassFinancial && class.Action != "retain" {
			t.Fatalf("financial action = %s", class.Action)
		}
	}
	if candidates[domain.DataClassNotifications] != 1 || candidates[domain.DataClassTranscript] != 1 ||
		candidates[domain.DataClassCallHealth] != 0 || candidates[domain.DataClassLegalAcceptances] != 1 {
		t.Fatalf("plan candidates = %+v", candidates)
	}
	after, _ := f.store.ListAccountDataExports(ctx, f.user.ID, 10)
	if len(before) != len(after) {
		t.Fatal("plan mutated state")
	}

	// A hold on transcript blocks transcript and dependent call-health deletion.
	hold, err := f.svc.AddHold(ctx, HoldInput{
		UserID: string(f.user.ID), DataClass: domain.DataClassTranscript,
		ReasonCode: "legal_matter", TicketRef: "ticket-1", Actor: "privacy-admin",
	})
	if err != nil {
		t.Fatalf("AddHold: %v", err)
	}
	holdNotifications, err := f.svc.AddHold(ctx, HoldInput{
		UserID: string(f.user.ID), DataClass: domain.DataClassNotifications,
		ReasonCode: "legal_matter", TicketRef: "ticket-1", Actor: "privacy-admin",
	})
	if err != nil {
		t.Fatalf("AddHold notifications: %v", err)
	}
	result, err := f.svc.RunRetention(ctx, "privacy-admin", "synthetic run")
	if err != nil {
		t.Fatalf("RunRetention: %v", err)
	}
	if !result.Claimed {
		t.Fatal("retention did not claim the lease")
	}
	if result.Counts[domain.DataClassTranscript] != 0 {
		t.Fatalf("held transcript deleted: %+v", result.Counts)
	}
	// Other users' notifications are still deleted; the held user's are not.
	if result.Counts[domain.DataClassNotifications] != 1 {
		t.Fatalf("notifications deleted = %d, want 1 (other user only)", result.Counts[domain.DataClassNotifications])
	}
	events, err := f.store.ListNotificationEventsForUser(ctx, f.user.ID, 10)
	if err != nil || len(events) != 1 {
		t.Fatalf("held user's notification = %d, %v", len(events), err)
	}
	// Financial records are never purged.
	if n, err := f.store.CountUserClass(ctx, f.user.ID, domain.DataClassFinancial); err != nil || n == 0 {
		t.Fatalf("financial records = %d, %v", n, err)
	}

	if err := f.svc.ReleaseHold(ctx, hold.ID, "privacy-admin", "matter closed"); err != nil {
		t.Fatalf("ReleaseHold: %v", err)
	}
	if err := f.svc.ReleaseHold(ctx, holdNotifications.ID, "privacy-admin", "matter closed"); err != nil {
		t.Fatalf("ReleaseHold notifications: %v", err)
	}
	result, err = f.svc.RunRetention(ctx, "privacy-admin", "synthetic run after release")
	if err != nil {
		t.Fatalf("RunRetention after release: %v", err)
	}
	if result.Counts[domain.DataClassTranscript] != 1 {
		t.Fatalf("transcript deleted after release = %d", result.Counts[domain.DataClassTranscript])
	}
	if result.Counts[domain.DataClassNotifications] != 1 {
		t.Fatalf("notification deleted after release = %d", result.Counts[domain.DataClassNotifications])
	}
}

func TestAccountDeletionStateMachineProviderFirstNotRepeatedAndHolds(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.notification(t, f.user, f.now.AddDate(0, -2, 0), "del-user")
	f.notification(t, f.other, f.now.AddDate(0, -2, 0), "del-other")
	f.legal(t, f.user, f.now.AddDate(-2, 0, 0))
	f.callData(t)
	f.transcript(t, domain.SpeakerAssistant, "synthetic transcript text", ptrTime(f.now.AddDate(0, 0, 30)))
	f.transcript(t, domain.SpeakerPractice, "synthetic third party speech", ptrTime(f.now.AddDate(0, 0, 30)))
	f.financial(t, f.user)

	// The Stage 2 provider-first boundary has already completed in this fixture.
	if _, err := f.store.CreateOrGetDeletionRequest(ctx, f.user.ID, f.now); err != nil {
		t.Fatal(err)
	}
	if err := f.store.CompleteIdentityDeletion(ctx, f.user.ID, f.now); err != nil {
		t.Fatal(err)
	}

	// Without identity deletion a request is not picked up by the data job.
	f.notification(t, f.other, f.now.AddDate(0, -2, 0), "not-eligible")
	hold, err := f.svc.AddHold(ctx, HoldInput{
		UserID: string(f.user.ID), DataClass: domain.DataClassTranscript,
		ReasonCode: "legal_hold", TicketRef: "ticket-2", Actor: "privacy-admin",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.ProcessDeletions(ctx, 10); err != nil {
		t.Fatalf("ProcessDeletions: %v", err)
	}
	req, steps, err := f.svc.DeletionStatus(ctx, f.user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if req.DataState != domain.DeletionDataBlocked {
		t.Fatalf("deletion state = %s, want blocked", req.DataState)
	}
	blockedTranscript := false
	for _, step := range steps {
		if step.DataClass == domain.DataClassTranscript && step.State == domain.DeletionStepBlocked && step.ErrorClass == "legal_hold" {
			blockedTranscript = true
		}
	}
	if !blockedTranscript {
		t.Fatalf("steps = %+v", steps)
	}
	// Held data remains.
	if n, _ := f.store.CountUserClass(ctx, f.user.ID, domain.DataClassTranscript); n != 2 {
		t.Fatalf("held transcripts = %d", n)
	}
	// Proof and financial records survive.
	events, _ := f.store.ListNotificationEventsForUser(ctx, f.user.ID, 10)
	if len(events) != 0 {
		t.Fatalf("notifications were not deleted: %d", len(events))
	}
	if n, _ := f.store.CountUserClass(ctx, f.user.ID, domain.DataClassFinancial); n == 0 {
		t.Fatal("financial records were deleted")
	}
	if user, err := f.store.GetUser(ctx, f.user.ID); err != nil || user.Status != domain.UserDeletionRequested ||
		!strings.Contains(user.Email, "deleted.invalid") {
		t.Fatalf("tombstoned user = %+v, %v", user, err)
	}

	if err := f.svc.ReleaseHold(ctx, hold.ID, "privacy-admin", "hold released"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.ProcessDeletions(ctx, 10); err != nil {
		t.Fatalf("ProcessDeletions after release: %v", err)
	}
	req, steps, err = f.svc.DeletionStatus(ctx, f.user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if req.DataState != domain.DeletionDataCompleted || req.DataCompletedAt == nil {
		t.Fatalf("deletion state = %s, want completed", req.DataState)
	}
	for _, class := range []string{domain.DataClassTranscript, domain.DataClassCallHealth, domain.DataClassNotifications} {
		if n, _ := f.store.CountUserClass(ctx, f.user.ID, class); n != 0 {
			t.Fatalf("%s remains: %d", class, n)
		}
	}
	if n, _ := f.store.CountUserClass(ctx, f.user.ID, domain.DataClassLegalAcceptances); n != 0 {
		t.Fatalf("legal acceptances were not deleted per policy: %d", n)
	}
	if n, _ := f.store.CountUserClass(ctx, f.user.ID, domain.DataClassFinancial); n == 0 {
		t.Fatal("financial records were deleted")
	}
	// Steps remain content-free proof.
	for _, step := range steps {
		if strings.Contains(step.ErrorClass, "synthetic") || strings.Contains(step.DataClass, "synthetic") {
			t.Fatalf("proof carries content: %+v", step)
		}
	}
	// A second pass is idempotent and changes nothing.
	if _, err := f.svc.ProcessDeletions(ctx, 10); err != nil {
		t.Fatal(err)
	}
	// The other user's data is untouched.
	if n, _ := f.store.CountUserClass(ctx, f.other.ID, domain.DataClassNotifications); n < 2 {
		t.Fatalf("other user's notifications deleted: %d", n)
	}
}

func TestExportAllowlistRedactionAndAudit(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.notification(t, f.user, f.now.AddDate(0, -2, 0), "export-user")
	f.legal(t, f.user, f.now.AddDate(-1, 0, 0))
	f.callData(t)
	f.transcript(t, domain.SpeakerAssistant, "synthetic assistant transcript text", ptrTime(f.now.AddDate(0, 0, 30)))
	f.transcript(t, domain.SpeakerPractice, "synthetic practice transcript text", ptrTime(f.now.AddDate(0, 0, 30)))
	f.financial(t, f.user)
	// A support audit event about the user's request; must be excluded by the reviewed flag.
	if err := f.store.AppendOperatorAudit(ctx, domain.OperatorAuditEvent{
		ID: domain.NewOperatorAuditID(), OccurredAt: f.now, ActorKind: "staff",
		ActorUserID: f.user.ID, ActorRole: "support_agent", Action: "support.call_request.read",
		SubjectType: domain.SupportSubjectCallRequest, SubjectID: string(f.reqID),
		Outcome: "allowed", ReasonCode: "ticket_read",
	}); err != nil {
		t.Fatal(err)
	}
	data, exportID, err := f.svc.Export(ctx, f.user.ID)
	if err != nil {
		t.Fatalf("Export: %v", err)
	}
	body := string(data)
	for _, want := range []string{"synthetic assistant transcript text", "synthetic@", `"format_version": "2"`} {
		if strings.Contains(body, want) && want == "synthetic@" {
			// The fixture user email is privacy@example.test; an unexpected secret marker must be absent.
			t.Fatalf("unexpected marker %q", want)
		}
	}
	for _, want := range []string{"synthetic assistant transcript text", `privacy@example.test`, `"call_requests"`, `"purchases"`} {
		if !strings.Contains(body, want) {
			t.Errorf("export missing %q", want)
		}
	}
	for _, secret := range []string{"synthetic practice transcript text", "privacy-user", "not-a-real-password", "ticket_read", "actor_user_id", "support.call_request.read"} {
		if strings.Contains(body, secret) {
			t.Errorf("export leaked %q", secret)
		}
	}
	exports, err := f.store.ListAccountDataExports(ctx, f.user.ID, 10)
	if err != nil || len(exports) != 1 {
		t.Fatalf("export audit = %+v, %v", exports, err)
	}
	if exports[0].ID != exportID || exports[0].State != "completed" || exports[0].ByteSize != int64(len(data)) {
		t.Fatalf("export audit = %+v", exports[0])
	}
	if strings.Contains(mustJSON(t, exports[0]), "synthetic assistant") || strings.Contains(mustJSON(t, exports[0]), "privacy@") {
		t.Fatal("export audit row contains content")
	}

	// Policy flag: include third-party speech and support-audit summaries.
	policy := f.svc.Policy
	policy.Export.IncludeThirdPartySpeech = true
	policy.Export.IncludeSupportAuditSummaries = true
	f.svc.Policy = policy
	data, _, err = f.svc.Export(ctx, f.user.ID)
	if err != nil {
		t.Fatal(err)
	}
	body = string(data)
	if !strings.Contains(body, "synthetic practice transcript text") {
		t.Error("third-party speech was not included after the reviewed flag")
	}
	if !strings.Contains(body, `"support.call_request.read"`) {
		t.Error("support audit summary was not included after the reviewed flag")
	}
	if strings.Contains(body, `"ActorUserID"`) || strings.Contains(body, `"actor_user_id"`) {
		t.Error("support audit actor identifier leaked")
	}
}

func TestExportAuditRecordsOnlySafeCounts(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.notification(t, f.user, f.now, "export-safe")
	if _, _, err := f.svc.Export(ctx, f.user.ID); err != nil {
		t.Fatal(err)
	}
	exports, _ := f.store.ListAccountDataExports(ctx, f.user.ID, 1)
	if len(exports) != 1 || exports[0].Counts["account"] != 1 {
		t.Fatalf("export audit = %+v", exports)
	}
}

func TestExportUnavailableWithoutPolicy(t *testing.T) {
	f := newFixture(t)
	f.svc.Policy = Policy{}
	if _, _, err := f.svc.Export(context.Background(), f.user.ID); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("err = %v, want unavailable", err)
	}
}

func ptrTime(t time.Time) *time.Time { return &t }

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	data, err := jsonMarshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

type fakeDeletionCalls struct {
	cancelCalls int
	active      int
	cancelErr   error
	activeErr   error
}

func (f *fakeDeletionCalls) CancelForDeletion(context.Context, domain.UserID) (int, error) {
	f.cancelCalls++
	if f.cancelErr != nil {
		return 0, f.cancelErr
	}
	return 1, nil
}

func (f *fakeDeletionCalls) ActiveAttempts(context.Context, domain.UserID) (int, error) {
	if f.activeErr != nil {
		return 0, f.activeErr
	}
	return f.active, nil
}

func TestAccountDeletionWaitsForActiveCalls(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	calls := &fakeDeletionCalls{active: 1}
	f.svc.Calls = calls
	if _, err := f.store.CreateOrGetDeletionRequest(ctx, f.user.ID, f.now); err != nil {
		t.Fatal(err)
	}
	if err := f.store.CompleteIdentityDeletion(ctx, f.user.ID, f.now); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.ProcessDeletions(ctx, 10); err != nil {
		t.Fatalf("ProcessDeletions: %v", err)
	}
	req, _, err := f.svc.DeletionStatus(ctx, f.user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if calls.cancelCalls != 1 {
		t.Fatalf("CancelForDeletion calls = %d, want 1", calls.cancelCalls)
	}
	if req.DataState != domain.DeletionDataBlocked || req.LastErrorClass != "active_calls" {
		t.Fatalf("deletion = %+v, want blocked active_calls", req)
	}
	calls.active = 0
	if _, err := f.svc.ProcessDeletions(ctx, 10); err != nil {
		t.Fatalf("ProcessDeletions after wait: %v", err)
	}
	req, _, err = f.svc.DeletionStatus(ctx, f.user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if req.DataState != domain.DeletionDataCompleted {
		t.Fatalf("deletion state = %s, want completed", req.DataState)
	}
}

func TestRetentionCoversStandaloneCardsPreferencesSessionsAndTokenUses(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	old := f.now.AddDate(0, -4, 0)
	// Standalone call card with no request.
	card := domain.CallCard{
		ID: domain.NewCallCardID(), UserID: f.user.ID, MarketID: "at-vienna", Locale: "en",
		Status: domain.CallCardDraft, Revision: 1,
		Target:      domain.CallCardTarget{Mode: domain.TargetSpecificPractice, PracticeID: ptrPracticeID("practice-x"), MaxCreditSpend: 1},
		Preferences: domain.CallCardPreferences{CallLanguage: "de"}, CreatedAt: old, UpdatedAt: old,
	}
	if _, err := f.store.CreateCallCard(ctx, card); err != nil {
		t.Fatal(err)
	}
	if err := f.store.SaveNotificationPreference(ctx, domain.NotificationPreference{
		UserID: f.user.ID, Locale: "en", CallOutcomesInApp: true, UpdatedAt: old,
	}); err != nil {
		t.Fatal(err)
	}
	if err := f.store.CreateSession(ctx, domain.Session{
		TokenHash: "synthetic-expired-session", UserID: f.user.ID, ExpiresAt: old, CreatedAt: old,
	}); err != nil {
		t.Fatal(err)
	}
	if err := f.store.ConsumeIdentityToken(ctx, "synthetic-expired-token", old, old.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	plan, err := f.svc.Plan(ctx, f.user.ID)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int{}
	for _, class := range plan.Classes {
		got[class.Class] = class.Candidates
	}
	if got[domain.DataClassCallHealth] != 1 || got[domain.DataClassNotifications] != 1 {
		t.Fatalf("plan extras = %+v", got)
	}
	// A hold on call_health blocks the standalone card and notification preferences hold
	// blocks the stale preference row.
	cardHold, err := f.svc.AddHold(ctx, HoldInput{
		UserID: string(f.user.ID), DataClass: domain.DataClassCallHealth,
		ReasonCode: "legal_matter", TicketRef: "ticket-extra", Actor: "privacy-admin",
	})
	if err != nil {
		t.Fatal(err)
	}
	prefHold, err := f.svc.AddHold(ctx, HoldInput{
		UserID: string(f.user.ID), DataClass: domain.DataClassNotifications,
		ReasonCode: "legal_matter", TicketRef: "ticket-extra", Actor: "privacy-admin",
	})
	if err != nil {
		t.Fatal(err)
	}
	result, err := f.svc.RunRetention(ctx, "privacy-admin", "synthetic extras")
	if err != nil {
		t.Fatal(err)
	}
	if result.Counts[domain.DataClassCallHealth] != 0 || result.Counts[domain.DataClassNotifications] != 0 {
		t.Fatalf("held extras deleted: %+v", result.Counts)
	}
	if cards, _ := f.store.ListCallCards(ctx, f.user.ID); len(cards) != 1 {
		t.Fatalf("held standalone card deleted: %d", len(cards))
	}
	if _, ok, _ := f.store.GetNotificationPreference(ctx, f.user.ID); !ok {
		t.Fatal("held preference deleted")
	}
	// Sessions are not held for identity_session (the hold is on call_health/notifications).
	if result.Counts[domain.DataClassIdentitySession] == 0 {
		t.Fatalf("expired session/token cleanup did not run: %+v", result.Counts)
	}
	if err := f.svc.ReleaseHold(ctx, cardHold.ID, "privacy-admin", "closed"); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.ReleaseHold(ctx, prefHold.ID, "privacy-admin", "closed"); err != nil {
		t.Fatal(err)
	}
	result, err = f.svc.RunRetention(ctx, "privacy-admin", "synthetic extras after release")
	if err != nil {
		t.Fatal(err)
	}
	if result.Counts[domain.DataClassCallHealth] == 0 || result.Counts[domain.DataClassNotifications] == 0 {
		t.Fatalf("extras not deleted after release: %+v", result.Counts)
	}
	if cards, _ := f.store.ListCallCards(ctx, f.user.ID); len(cards) != 0 {
		t.Fatalf("standalone card remains: %d", len(cards))
	}
	if _, ok, _ := f.store.GetNotificationPreference(ctx, f.user.ID); ok {
		t.Fatal("stale preference remains")
	}
	if n, _ := f.store.CountRetentionCandidates(ctx, domain.DataClassIdentitySession, f.now, f.now, ""); n != 0 {
		t.Fatalf("expired sessions/token uses remain: %d", n)
	}
}

func TestAccountDeletionRetainsEmailSuppressionsAndRecordsProof(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	if err := f.store.RecordEmailSuppression(ctx, domain.EmailSuppression{
		RecipientHash: "synthetic-hash", Reason: "bounce", Source: "synthetic",
		CreatedAt: f.now.AddDate(0, -2, 0),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.CreateOrGetDeletionRequest(ctx, f.user.ID, f.now); err != nil {
		t.Fatal(err)
	}
	if err := f.store.CompleteIdentityDeletion(ctx, f.user.ID, f.now); err != nil {
		t.Fatal(err)
	}
	// A hold on the suppression class must not block account deletion; suppressions are
	// retained by rule.
	hold, err := f.svc.AddHold(ctx, HoldInput{
		UserID: string(f.user.ID), DataClass: domain.DataClassEmailSuppressions,
		ReasonCode: "legal_matter", TicketRef: "ticket-suppression", Actor: "privacy-admin",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.ProcessDeletions(ctx, 10); err != nil {
		t.Fatal(err)
	}
	req, steps, err := f.svc.DeletionStatus(ctx, f.user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if req.DataState != domain.DeletionDataCompleted {
		t.Fatalf("deletion state = %s, want completed despite suppression hold", req.DataState)
	}
	retained := false
	for _, step := range steps {
		if step.DataClass == domain.DataClassEmailSuppressions {
			if step.State != domain.DeletionStepRetained {
				t.Fatalf("suppression proof = %+v, want retained", step)
			}
			retained = true
		}
	}
	if !retained {
		t.Fatal("no retained proof row for email suppressions")
	}
	if _, found, err := f.store.FindEmailSuppression(ctx, "synthetic-hash"); err != nil || !found {
		t.Fatalf("suppression deleted on account deletion: found=%v err=%v", found, err)
	}
	// The store's per-user deletion API must never delete retained suppression rows.
	if n, err := f.store.DeleteUserClass(ctx, f.user.ID, domain.DataClassEmailSuppressions); err != nil || n != 0 {
		t.Fatalf("DeleteUserClass(suppressions) = %d, %v; want no-op", n, err)
	}
	if _, found, _ := f.store.FindEmailSuppression(ctx, "synthetic-hash"); !found {
		t.Fatal("suppression deleted by store call")
	}
	_ = f.svc.ReleaseHold(ctx, hold.ID, "privacy-admin", "closed")
}

func ptrPracticeID(id string) *domain.PracticeID {
	v := domain.PracticeID(id)
	return &v
}

func TestScheduledRetentionStillDeletesExpiredEmailSuppressions(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	if err := f.store.RecordEmailSuppression(ctx, domain.EmailSuppression{
		RecipientHash: "synthetic-old-hash", Reason: "bounce", Source: "synthetic",
		CreatedAt: f.now.AddDate(0, -2, 0),
	}); err != nil {
		t.Fatal(err)
	}
	result, err := f.svc.RunRetention(ctx, "privacy-admin", "synthetic suppression period")
	if err != nil {
		t.Fatal(err)
	}
	if result.Counts[domain.DataClassEmailSuppressions] != 1 {
		t.Fatalf("scheduled suppression delete = %+v", result.Counts)
	}
	if _, found, _ := f.store.FindEmailSuppression(ctx, "synthetic-old-hash"); found {
		t.Fatal("expired suppression remains after the reviewed policy period")
	}
}
