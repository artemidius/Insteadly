//go:build postgres

package postgres_test

import (
	"context"
	"errors"
	"testing"
	"time"

	cataloguefixture "github.com/artemidius/insteadly/internal/adapters/catalogue/fixture"
	"github.com/artemidius/insteadly/internal/core/credits"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

func pgTestUser(t *testing.T, store interface {
	UpsertFirebaseUser(context.Context, domain.FirebaseUserInput) (domain.User, bool, error)
}, uid, email string) domain.User {
	t.Helper()
	user, _, err := store.UpsertFirebaseUser(context.Background(), domain.FirebaseUserInput{
		FirebaseUID: uid, Email: email, EmailVerified: true,
	})
	if err != nil {
		t.Fatalf("UpsertFirebaseUser: %v", err)
	}
	return user
}

func TestStage5ANotificationStoreContracts(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	user := pgTestUser(t, store, "pg-notify-uid", "pg-notify@example.test")
	now := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	event := domain.NotificationEvent{
		ID: domain.NewNotificationEventID(), UserID: user.ID, Kind: domain.NotificationCallOutcome,
		SubjectType: domain.NotificationSubjectCallRequest, SubjectID: "request-pg-1",
		Outcome: domain.NotifyOutcomeBooked, OccurredAt: now, CreatedAt: now, DedupeKey: "call_outcome:request-pg-1",
	}
	created, err := store.EnqueueNotification(ctx, event, ports.NotificationChannels{InApp: true, Email: true})
	if err != nil || !created {
		t.Fatalf("enqueue = %v, %v", created, err)
	}
	if created, err := store.EnqueueNotification(ctx, event, ports.NotificationChannels{InApp: true, Email: true}); err != nil || created {
		t.Fatalf("duplicate enqueue = %v, %v", created, err)
	}
	if _, err := store.EnqueueNotification(ctx, domain.NotificationEvent{
		ID: domain.NewNotificationEventID(), UserID: user.ID, Kind: domain.NotificationCreditExpired,
		SubjectType: domain.NotificationSubjectCreditLot, SubjectID: "lot-1", CreditExpiresAt: &now,
		OccurredAt: now, CreatedAt: now, DedupeKey: "credit_expired:lot-1",
	}, ports.NotificationChannels{InApp: false, Email: false}); err != nil {
		t.Fatal(err)
	}
	// No channel rows for the preference-suppressed event.
	if page, _, err := store.ListInAppNotifications(ctx, user.ID, 10, ""); err != nil || len(page) != 1 {
		t.Fatalf("in-app = %+v, %v", page, err)
	}
	items, err := store.ClaimEmailOutbox(ctx, now, now.Add(time.Minute), "pg-worker-a", 10, 5)
	if err != nil || len(items) != 1 {
		t.Fatalf("claim = %d, %v", len(items), err)
	}
	if items, _ := store.ClaimEmailOutbox(ctx, now, now.Add(time.Minute), "pg-worker-b", 10, 5); len(items) != 0 {
		t.Fatalf("live lease claimed twice: %d", len(items))
	}
	// A concurrent/expired lease can be reclaimed with the next attempt.
	items, err = store.ClaimEmailOutbox(ctx, now.Add(2*time.Minute), now.Add(3*time.Minute), "pg-worker-b", 10, 5)
	if err != nil || len(items) != 1 || items[0].Attempts != 2 {
		t.Fatalf("reclaim = %+v, %v", items, err)
	}
	if err := store.MarkEmailSent(ctx, items[0].ID, "pg-worker-b", "provider-pg-1", "hash-pg", now.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := store.MarkEmailSent(ctx, items[0].ID, "pg-worker-a", "provider-pg-1", "hash-pg", now); !errors.Is(err, ports.ErrConflict) {
		t.Fatalf("stale worker update err = %v", err)
	}
	if found, ok, err := store.FindEmailByProviderMessageID(ctx, "provider-pg-1"); err != nil || !ok || found.RecipientHash != "hash-pg" {
		t.Fatalf("provider lookup = %+v, %v, %v", found, ok, err)
	}
	// Preferences and owner-scoped read state round-trip.
	pref := domain.NotificationPreference{UserID: user.ID, Locale: "en",
		CallOutcomesEmail: true, CallOutcomesInApp: true, CreditExpiryEmail: false, CreditExpiryInApp: true, UpdatedAt: now}
	if err := store.SaveNotificationPreference(ctx, pref); err != nil {
		t.Fatal(err)
	}
	if got, ok, err := store.GetNotificationPreference(ctx, user.ID); err != nil || !ok || !got.CallOutcomesEmail || got.Locale != "en" {
		t.Fatalf("preference = %+v, %v, %v", got, ok, err)
	}
	page, _, err := store.ListInAppNotifications(ctx, user.ID, 10, "")
	if err != nil || len(page) != 1 {
		t.Fatalf("list = %+v, %v", page, err)
	}
	if _, err := store.MarkInAppNotificationRead(ctx, domain.UserID("other-user"), page[0].ID, now); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("cross-user read err = %v", err)
	}
	read, err := store.MarkInAppNotificationRead(ctx, user.ID, page[0].ID, now)
	if err != nil || read.ReadAt == nil {
		t.Fatalf("read = %+v, %v", read, err)
	}
	again, err := store.MarkInAppNotificationRead(ctx, user.ID, page[0].ID, now.Add(time.Hour))
	if err != nil || again.ReadAt == nil || !again.ReadAt.Equal(*read.ReadAt) {
		t.Fatalf("idempotent read changed time: %+v", again)
	}
	// Source watermarks and the singleton dispatcher lease are durable and exclusive.
	if _, ok, err := store.GetSourceWatermark(ctx, "call_outcome"); err != nil || ok {
		t.Fatalf("unexpected initial watermark ok=%v err=%v", ok, err)
	}
	if err := store.InitSourceWatermark(ctx, "call_outcome", now); err != nil {
		t.Fatal(err)
	}
	if err := store.InitSourceWatermark(ctx, "call_outcome", now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	wm, ok, err := store.GetSourceWatermark(ctx, "call_outcome")
	if err != nil || !ok || !wm.At.Equal(now) {
		t.Fatalf("watermark = %+v, %v, %v", wm, ok, err)
	}
	if err := store.SetSourceWatermark(ctx, "call_outcome", now.Add(time.Minute), "request-pg-1"); err != nil {
		t.Fatal(err)
	}
	if claimed, err := store.ClaimNotificationDispatchLease(ctx, "pg-a", now, now.Add(time.Minute)); err != nil || !claimed {
		t.Fatalf("lease a = %v, %v", claimed, err)
	}
	if claimed, err := store.ClaimNotificationDispatchLease(ctx, "pg-b", now, now.Add(time.Minute)); err != nil || claimed {
		t.Fatalf("lease b = %v, %v", claimed, err)
	}
	if err := store.ReleaseNotificationDispatchLease(ctx, "pg-a"); err != nil {
		t.Fatal(err)
	}
	if claimed, err := store.ClaimNotificationDispatchLease(ctx, "pg-b", now, now.Add(time.Minute)); err != nil || !claimed {
		t.Fatalf("lease after release = %v, %v", claimed, err)
	}
}

func TestStage5ASourceFactsAndSupportAuditTrigger(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	user := pgTestUser(t, store, "pg-source-uid", "pg-source@example.test")
	conn, err := connectForTest(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	t0 := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	insertRequest := func(id, status, outcome string, at time.Time) {
		t.Helper()
		cardID := "card-" + id
		if _, err := conn.Exec(ctx, `INSERT INTO call_cards
			(id,user_id,market_id,locale,status,revision,target_mode,target_max_credit_spend,card,confirmed_at,created_at,updated_at)
			VALUES ($1,$2,'at-vienna','en','confirmed',1,'any_suitable',1,'{}',$3,$3,$3)`, cardID, string(user.ID), t0); err != nil {
			t.Fatalf("insert card: %v", err)
		}
		var outcomeVal any
		if outcome != "" {
			outcomeVal = outcome
		}
		var cancelledAt any
		cancelledBy := ""
		if status == "cancelled" {
			cancelledAt = at
			cancelledBy = "owner"
		}
		if _, err := conn.Exec(ctx, `INSERT INTO call_requests
			(id,card_id,user_id,market_id,target_mode,target_max_credit_spend,call_language,authorization_attested,authorized_at,status,outcome,completed_at,cancelled_at,cancelled_by,confirmed_at,created_at,updated_at)
			VALUES ($1,$2,$3,'at-vienna','any_suitable',1,'en',true,$4,$5,$6,$7,$8,$9,$4,$4,$4)`,
			id, cardID, string(user.ID), t0, status, outcomeVal, at, cancelledAt, cancelledBy); err != nil {
			t.Fatalf("insert request %s: %v", id, err)
		}
	}
	insertRequest("pg-req-booked", "completed", `{"kind":"booked"}`, t0.Add(time.Minute))
	insertRequest("pg-req-aborted", "completed", `{"kind":"aborted","abort_source":"consumer"}`, t0.Add(2*time.Minute))
	insertRequest("pg-req-failed", "completed", `{"kind":"failed","fail_reason":"SENTINEL_FAIL"}`, t0.Add(3*time.Minute))
	insertRequest("pg-req-cancelled", "cancelled", "", t0.Add(4*time.Minute))
	facts, err := store.ListCompletedCallOutcomeFacts(ctx, t0, "", t0.Add(time.Hour), 100)
	if err != nil || len(facts) != 3 {
		t.Fatalf("call facts = %+v, %v", facts, err)
	}
	if facts[0].RequestID != "pg-req-booked" || facts[0].Outcome != domain.NotifyOutcomeBooked ||
		facts[1].RequestID != "pg-req-aborted" || facts[1].AbortSource != "consumer" ||
		facts[2].RequestID != "pg-req-failed" || facts[2].Outcome != domain.NotifyOutcomeFailed {
		t.Fatalf("call fact order/content = %+v", facts)
	}
	facts, err = store.ListCompletedCallOutcomeFacts(ctx, t0.Add(time.Minute), "pg-req-booked", t0.Add(time.Hour), 1)
	if err != nil || len(facts) != 1 || facts[0].RequestID != "pg-req-aborted" {
		t.Fatalf("cursor call facts = %+v, %v", facts, err)
	}

	// Credit facts come from the actual ledger expiry and reminder availability, never
	// from speculative state.
	cat, err := cataloguefixture.New()
	if err != nil {
		t.Fatal(err)
	}
	now := t0.Add(-time.Hour)
	creditSvc := &credits.Service{Store: store, Catalogue: cat, Requests: store, Now: func() time.Time { return now }}
	expiring, err := creditSvc.GrantAdmin(ctx, credits.AdminGrantInput{
		UserID: user.ID, Credits: 2, MarketID: "at-vienna", MarketTimezone: "Europe/Vienna",
		ExpiresAt: t0.Add(24 * time.Hour), Actor: "pg-op", Reason: "synthetic source grant", IdempotencyKey: "pg-source-1",
	})
	if err != nil {
		t.Fatalf("grant expiring: %v", err)
	}
	reminders, err := store.ListCreditReminderFacts(ctx, t0, 48*time.Hour, 100)
	if err != nil || len(reminders) != 1 || reminders[0].LotID != string(expiring.ID) || reminders[0].Available != 2 {
		t.Fatalf("reminders = %+v, %v", reminders, err)
	}
	// A reserve lowers availability and a reserved-out lot no longer reminds.
	if _, err := conn.Exec(ctx, `INSERT INTO credit_ledger_entries
		(id,user_id,lot_id,kind,credits,actor,reason,idempotency_key,created_at)
		VALUES ('pg-reserve-ledger',$1,$2,'reserve',2,'test','synthetic','pg-source-reserve',$3)`,
		string(user.ID), string(expiring.ID), now); err != nil {
		t.Fatalf("insert reserve: %v", err)
	}
	if reminders, err := store.ListCreditReminderFacts(ctx, t0, 48*time.Hour, 100); err != nil || len(reminders) != 0 {
		t.Fatalf("zero-available reminders = %+v, %v", reminders, err)
	}
	// Return availability so the actual ledger expiry can be materialized by the existing
	// credit service primitive.
	if _, err := conn.Exec(ctx, `INSERT INTO credit_ledger_entries
		(id,user_id,lot_id,kind,credits,actor,reason,idempotency_key,created_at)
		VALUES ('pg-release-ledger',$1,$2,'release',2,'test','synthetic','pg-source-release',$3)`,
		string(user.ID), string(expiring.ID), now); err != nil {
		t.Fatalf("insert release: %v", err)
	}
	// Move the lot's expiry into the past and materialize the real ledger expiry.
	if _, err := conn.Exec(ctx, `UPDATE credit_lots SET expires_at=$1 WHERE id=$2`, t0.Add(-time.Minute), string(expiring.ID)); err != nil {
		t.Fatal(err)
	}
	creditSvc.Now = func() time.Time { return t0 }
	if err := creditSvc.ExpireDueAs(ctx, user.ID, "test", "synthetic expiry"); err != nil {
		t.Fatalf("expire due: %v", err)
	}
	expFacts, err := store.ListCreditExpiryFacts(ctx, t0.Add(-time.Hour), "", t0.Add(time.Hour), 100)
	if err != nil || len(expFacts) != 1 || expFacts[0].LotID != string(expiring.ID) {
		t.Fatalf("expiry facts = %+v, %v", expFacts, err)
	}

	// Support state and append-only audit.
	if _, err := store.ResolveSupportSubjectOwner(ctx, domain.SupportSubjectCreditLot, string(expiring.ID)); err != nil {
		t.Fatalf("resolve subject owner: %v", err)
	}
	admin := pgTestUser(t, store, "pg-support-admin", "pg-support-admin@example.test")
	agent := pgTestUser(t, store, "pg-support-agent", "pg-support-agent@example.test")
	if err := store.UpsertSupportOperator(ctx, domain.SupportOperator{UserID: admin.ID, Role: domain.SupportRolePrivacyAdmin,
		Status: domain.SupportStatusActive, CreatedAt: t0, CreatedBy: "owner"}); err != nil {
		t.Fatal(err)
	}
	grant := domain.SupportGrant{ID: domain.NewSupportGrantID(), OperatorUserID: agent.ID,
		SubjectType: domain.SupportSubjectCreditLot, SubjectID: string(expiring.ID), Scope: domain.SupportScopeCredits,
		TicketRef: "ticket-pg", Reason: "synthetic support test", CreatedByUserID: admin.ID, CreatedAt: t0, ExpiresAt: t0.Add(time.Hour)}
	if err := store.CreateSupportGrant(ctx, grant); err != nil {
		t.Fatal(err)
	}
	if found, ok, err := store.FindActiveSupportGrant(ctx, agent.ID, domain.SupportSubjectCreditLot, string(expiring.ID), []string{domain.SupportScopeCredits}, t0.Add(time.Minute)); err != nil || !ok || found.ID != grant.ID {
		t.Fatalf("active grant = %+v, %v, %v", found, ok, err)
	}
	if _, ok, _ := store.FindActiveSupportGrant(ctx, agent.ID, domain.SupportSubjectCreditLot, string(expiring.ID), []string{domain.SupportScopeTranscript}, t0.Add(time.Minute)); ok {
		t.Fatal("wrong scope matched")
	}
	audit := domain.OperatorAuditEvent{ID: domain.NewOperatorAuditID(), OccurredAt: t0, ActorKind: "staff",
		ActorUserID: agent.ID, ActorRole: domain.SupportRoleSupportAgent, Action: "support.credit_lot.read",
		SubjectType: domain.SupportSubjectCreditLot, SubjectID: string(expiring.ID), GrantID: grant.ID,
		Outcome: "allowed", ReasonCode: "granted", Metadata: map[string]any{"ledger_count": 2}}
	if err := store.AppendOperatorAudit(ctx, audit); err != nil {
		t.Fatal(err)
	}
	if rows, _, err := store.ListOperatorAudit(ctx, 10, ""); err != nil || len(rows) != 1 || rows[0].ActorUserID != agent.ID {
		t.Fatalf("audit list = %+v, %v", rows, err)
	}
	if _, err := conn.Exec(ctx, `UPDATE operator_audit_events SET outcome='changed' WHERE id=$1`, audit.ID); err == nil {
		t.Fatal("audit UPDATE was not rejected")
	}
	if _, err := conn.Exec(ctx, `DELETE FROM operator_audit_events WHERE id=$1`, audit.ID); err == nil {
		t.Fatal("audit DELETE was not rejected")
	}
	// A read of the audit list must still see exactly the original row.
	rows, _, err := store.ListOperatorAudit(ctx, 10, "")
	if err != nil || len(rows) != 1 || rows[0].Outcome != "allowed" {
		t.Fatalf("audit after rejected writes = %+v, %v", rows, err)
	}
}

func TestStage5AOutboxTerminalizesExpiredSendingAtMaxAttempts(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	user := pgTestUser(t, store, "pg-max-uid", "pg-max@example.test")
	now := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	if _, err := store.EnqueueNotification(ctx, domain.NotificationEvent{
		ID: domain.NewNotificationEventID(), UserID: user.ID, Kind: domain.NotificationCallOutcome,
		SubjectType: domain.NotificationSubjectCallRequest, SubjectID: "request-pg-max",
		Outcome: domain.NotifyOutcomeBooked, OccurredAt: now, CreatedAt: now,
		DedupeKey: "call_outcome:request-pg-max",
	}, ports.NotificationChannels{Email: true}); err != nil {
		t.Fatal(err)
	}
	for attempt := 1; attempt <= 5; attempt++ {
		items, err := store.ClaimEmailOutbox(ctx, now, now.Add(time.Minute), "pg-crash-worker", 10, 5)
		if err != nil || len(items) != 1 || items[0].Attempts != attempt {
			t.Fatalf("claim %d = %+v, %v", attempt, items, err)
		}
		// Crash: never mark the claimed row and let the lease expire.
		now = now.Add(2 * time.Minute)
	}
	items, err := store.ClaimEmailOutbox(ctx, now, now.Add(time.Minute), "pg-crash-worker", 10, 5)
	if err != nil || len(items) != 0 {
		t.Fatalf("claim after max attempts = %+v, %v", items, err)
	}
	counts, err := store.EmailOutboxCounts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if counts[domain.EmailFailed] != 1 || counts[domain.EmailSending] != 0 {
		t.Fatalf("counts after max attempts = %+v", counts)
	}
}
