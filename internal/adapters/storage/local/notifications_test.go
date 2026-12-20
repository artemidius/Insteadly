package local

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

func newLocalTestStore(t *testing.T) *Store {
	t.Helper()
	store, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func writeCallRequests(t *testing.T, store *Store, requests map[string]domain.CallRequest) {
	t.Helper()
	store.callcardMu.Lock()
	defer store.callcardMu.Unlock()
	state, err := store.readCallCardLocked()
	if err != nil {
		t.Fatal(err)
	}
	for id, req := range requests {
		state.Requests[id] = localCallRequest{UserID: string(req.UserID), Request: req}
	}
	if err := store.writeCallCardLocked(state); err != nil {
		t.Fatal(err)
	}
}

func writeCreditState(t *testing.T, store *Store, mutate func(*creditState)) {
	t.Helper()
	store.creditsMu.Lock()
	defer store.creditsMu.Unlock()
	state := emptyCreditState()
	mutate(state)
	if err := store.saveCreditState(state); err != nil {
		t.Fatal(err)
	}
}

func TestLocalNotificationSourceCallOutcomeFactsAndFilters(t *testing.T) {
	ctx := context.Background()
	store := newLocalTestStore(t)
	t0 := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	ptr := func(at time.Time) *time.Time { return &at }
	writeCallRequests(t, store, map[string]domain.CallRequest{
		"r-callback": {ID: "r-callback", UserID: "u1", Status: domain.RequestCompleted, CompletedAt: ptr(t0.Add(time.Minute)),
			Outcome: &domain.Outcome{Kind: domain.OutcomeCallbackNeeded}},
		"r-booked": {ID: "r-booked", UserID: "u1", Status: domain.RequestCompleted, CompletedAt: ptr(t0.Add(2 * time.Minute)),
			Outcome: &domain.Outcome{Kind: domain.OutcomeBooked}},
		"r-aborted": {ID: "r-aborted", UserID: "u2", Status: domain.RequestCompleted, CompletedAt: ptr(t0.Add(3 * time.Minute)),
			Outcome: &domain.Outcome{Kind: domain.OutcomeAborted, AbortSource: domain.AbortConsumer}},
		"r-cancelled": {ID: "r-cancelled", UserID: "u1", Status: domain.RequestCancelled,
			CancelledAt: ptr(t0.Add(4 * time.Minute))},
		"r-scheduled": {ID: "r-scheduled", UserID: "u1", Status: domain.RequestScheduled},
		"r-failed": {ID: "r-failed", UserID: "u3", Status: domain.RequestCompleted, CompletedAt: ptr(t0.Add(5 * time.Minute)),
			Outcome: &domain.Outcome{Kind: domain.OutcomeFailed}},
	})
	facts, err := store.ListCompletedCallOutcomeFacts(ctx, t0, "", t0.Add(time.Hour), 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(facts) != 4 {
		t.Fatalf("facts = %d, want 4: %+v", len(facts), facts)
	}
	if facts[0].RequestID != "r-callback" || facts[1].RequestID != "r-booked" ||
		facts[2].RequestID != "r-aborted" || facts[3].RequestID != "r-failed" {
		t.Fatalf("fact order/filter = %+v", facts)
	}
	if facts[2].Outcome != domain.NotifyOutcomeAborted || facts[2].AbortSource != "consumer" {
		t.Fatalf("abort fact = %+v", facts[2])
	}
	// Cursor is exclusive and deterministic; limit bounds the page.
	facts, err = store.ListCompletedCallOutcomeFacts(ctx, t0.Add(time.Minute), "r-callback", t0.Add(time.Hour), 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(facts) != 1 || facts[0].RequestID != "r-booked" {
		t.Fatalf("cursor facts = %+v", facts)
	}
	// Facts after the scan instant are not returned yet.
	facts, err = store.ListCompletedCallOutcomeFacts(ctx, t0, "", t0.Add(2*time.Minute), 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(facts) != 2 {
		t.Fatalf("until-bounded facts = %d, want 2", len(facts))
	}
}

func TestLocalNotificationSourceCreditFactsAndReminders(t *testing.T) {
	ctx := context.Background()
	store := newLocalTestStore(t)
	now := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	writeCreditState(t, store, func(state *creditState) {
		state.Lots["lot-available"] = domain.CreditLot{ID: "lot-available", UserID: "u1", Source: domain.CreditLotAdminGrant,
			CreditsGranted: 3, ExpiresAt: now.Add(24 * time.Hour)}
		state.Ledger["l1"] = domain.CreditLedgerEntry{ID: "l1", UserID: "u1", LotID: "lot-available", Kind: domain.CreditGrant, Credits: 3, CreatedAt: now.Add(-time.Hour)}
		state.Ledger["l2"] = domain.CreditLedgerEntry{ID: "l2", UserID: "u1", LotID: "lot-available", Kind: domain.CreditReserve, Credits: 1, CreatedAt: now.Add(-time.Minute)}
		state.Lots["lot-zero"] = domain.CreditLot{ID: "lot-zero", UserID: "u2", Source: domain.CreditLotAdminGrant,
			CreditsGranted: 1, ExpiresAt: now.Add(24 * time.Hour)}
		state.Ledger["l3"] = domain.CreditLedgerEntry{ID: "l3", UserID: "u2", LotID: "lot-zero", Kind: domain.CreditGrant, Credits: 1, CreatedAt: now.Add(-time.Hour)}
		state.Ledger["l4"] = domain.CreditLedgerEntry{ID: "l4", UserID: "u2", LotID: "lot-zero", Kind: domain.CreditReserve, Credits: 1, CreatedAt: now.Add(-time.Minute)}
		purchaseID := domain.PurchaseID("purchase-refunded")
		state.Purchases[purchaseID] = domain.Purchase{ID: purchaseID, UserID: "u3", Status: domain.PurchaseRefunded}
		state.Lots["lot-refunded"] = domain.CreditLot{ID: "lot-refunded", UserID: "u3", PurchaseID: &purchaseID, Source: domain.CreditLotPurchase,
			CreditsGranted: 5, ExpiresAt: now.Add(12 * time.Hour)}
		state.Ledger["l5"] = domain.CreditLedgerEntry{ID: "l5", UserID: "u3", LotID: "lot-refunded", Kind: domain.CreditGrant, Credits: 5, CreatedAt: now.Add(-time.Hour)}
		state.Lots["lot-far"] = domain.CreditLot{ID: "lot-far", UserID: "u4", Source: domain.CreditLotAdminGrant,
			CreditsGranted: 2, ExpiresAt: now.Add(96 * time.Hour)}
		state.Ledger["l6"] = domain.CreditLedgerEntry{ID: "l6", UserID: "u4", LotID: "lot-far", Kind: domain.CreditGrant, Credits: 2, CreatedAt: now.Add(-time.Hour)}
		state.Lots["lot-expired"] = domain.CreditLot{ID: "lot-expired", UserID: "u5", Source: domain.CreditLotAdminGrant,
			CreditsGranted: 2, ExpiresAt: now.Add(-time.Hour)}
		state.Ledger["l7"] = domain.CreditLedgerEntry{ID: "l7", UserID: "u5", LotID: "lot-expired", Kind: domain.CreditGrant, Credits: 2, CreatedAt: now.Add(-2 * time.Hour)}
		state.Ledger["l8"] = domain.CreditLedgerEntry{ID: "l8", UserID: "u5", LotID: "lot-expired", Kind: domain.CreditExpire, Credits: 2, CreatedAt: now.Add(-time.Minute)}
	})
	reminders, err := store.ListCreditReminderFacts(ctx, now, 48*time.Hour, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(reminders) != 1 || reminders[0].LotID != "lot-available" || reminders[0].Available != 2 {
		t.Fatalf("reminders = %+v", reminders)
	}
	facts, err := store.ListCreditExpiryFacts(ctx, now.Add(-time.Hour), "", now, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(facts) != 1 || facts[0].LotID != "lot-expired" || facts[0].LedgerEntryID != "l8" || facts[0].Credits != 2 {
		t.Fatalf("expiry facts = %+v", facts)
	}
	if facts[0].ExpiresAt.Equal(now) {
		t.Fatal("expiry fact lost the lot expiry")
	}
}

func TestLocalNotificationStoreEnqueueClaimsLeasesAndNoRecipient(t *testing.T) {
	ctx := context.Background()
	store := newLocalTestStore(t)
	now := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	event := domain.NotificationEvent{
		ID: domain.NewNotificationEventID(), UserID: "u1", Kind: domain.NotificationCallOutcome,
		SubjectType: domain.NotificationSubjectCallRequest, SubjectID: "request-1",
		Outcome: domain.NotifyOutcomeBooked, OccurredAt: now, CreatedAt: now, DedupeKey: "call_outcome:request-1",
	}
	created, err := store.EnqueueNotification(ctx, event, ports.NotificationChannels{InApp: true, Email: true})
	if err != nil || !created {
		t.Fatalf("enqueue created=%v err=%v", created, err)
	}
	if created, err := store.EnqueueNotification(ctx, event, ports.NotificationChannels{InApp: true, Email: true}); err != nil || created {
		t.Fatalf("duplicate enqueue created=%v err=%v", created, err)
	}
	items, err := store.ClaimEmailOutbox(ctx, now, now.Add(time.Minute), "worker-a", 10, 5)
	if err != nil || len(items) != 1 {
		t.Fatalf("first claim = %d, %v", len(items), err)
	}
	if items[0].Attempts != 1 || items[0].State != domain.EmailSending || items[0].LeaseOwner != "worker-a" {
		t.Fatalf("claimed item = %+v", items[0])
	}
	if items, _ := store.ClaimEmailOutbox(ctx, now, now.Add(time.Minute), "worker-b", 10, 5); len(items) != 0 {
		t.Fatalf("leased item claimed twice: %+v", items)
	}
	// A stale lease is reclaimable and advances attempts while preserving the id.
	items, err = store.ClaimEmailOutbox(ctx, now.Add(2*time.Minute), now.Add(3*time.Minute), "worker-b", 10, 5)
	if err != nil || len(items) != 1 || items[0].ID == "" || items[0].Attempts != 2 || items[0].LeaseOwner != "worker-b" {
		t.Fatalf("reclaim = %+v, %v", items, err)
	}
	hash := "keyed-hash-not-an-address"
	if err := store.MarkEmailSent(ctx, items[0].ID, "worker-b", "provider-1", hash, now.Add(2*time.Minute)); err != nil {
		t.Fatalf("mark sent: %v", err)
	}
	if err := store.MarkEmailSent(ctx, items[0].ID, "worker-b", "provider-1", hash, now); err == nil {
		t.Fatal("stale worker marked a sent row again")
	}
	found, ok, err := store.FindEmailByProviderMessageID(ctx, "provider-1")
	if err != nil || !ok || found.RecipientHash != hash {
		t.Fatalf("find by provider = %+v, ok=%v, err=%v", found, ok, err)
	}
	counts, _ := store.EmailOutboxCounts(ctx)
	if counts[domain.EmailSent] != 1 {
		t.Fatalf("counts = %+v", counts)
	}
	// The state file must never contain a recipient address.
	data, err := os.ReadFile(store.notificationPath())
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"@example.test", "user@", "Synthetic"} {
		if strings.Contains(string(data), forbidden) {
			t.Errorf("notification state contains %q", forbidden)
		}
	}
	// Preferences, in-app read scoping and pagination survive JSON reload.
	pref := domain.NotificationPreference{UserID: "u1", Locale: "en", CallOutcomesInApp: true, CreditExpiryInApp: true, UpdatedAt: now}
	if err := store.SaveNotificationPreference(ctx, pref); err != nil {
		t.Fatal(err)
	}
	gotPref, ok, err := store.GetNotificationPreference(ctx, "u1")
	if err != nil || !ok || gotPref.UserID != "u1" || !gotPref.CallOutcomesInApp {
		t.Fatalf("pref = %+v, ok=%v, err=%v", gotPref, ok, err)
	}
	page, _, err := store.ListInAppNotifications(ctx, "u1", 10, "")
	if err != nil || len(page) != 1 || page[0].UserID != "u1" {
		t.Fatalf("in-app page = %+v, err=%v", page, err)
	}
	if _, err := store.MarkInAppNotificationRead(ctx, "u2", page[0].ID, now); err == nil {
		t.Fatal("cross-user read was allowed")
	}
	read, err := store.MarkInAppNotificationRead(ctx, "u1", page[0].ID, now)
	if err != nil || read.ReadAt == nil {
		t.Fatalf("read = %+v, err=%v", read, err)
	}
	readAgain, err := store.MarkInAppNotificationRead(ctx, "u1", page[0].ID, now.Add(time.Hour))
	if err != nil || readAgain.ReadAt == nil || !readAgain.ReadAt.Equal(*read.ReadAt) {
		t.Fatalf("idempotent read changed timestamp: %+v", readAgain)
	}
}

func TestLocalSupportStateAndAppendOnlyAudit(t *testing.T) {
	ctx := context.Background()
	store := newLocalTestStore(t)
	now := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	op := domain.SupportOperator{UserID: "privacy-admin", Role: domain.SupportRolePrivacyAdmin, Status: domain.SupportStatusActive, CreatedAt: now, CreatedBy: "owner"}
	if err := store.UpsertSupportOperator(ctx, op); err != nil {
		t.Fatal(err)
	}
	got, err := store.GetSupportOperator(ctx, "privacy-admin")
	if err != nil || got.Role != domain.SupportRolePrivacyAdmin {
		t.Fatalf("operator = %+v, %v", got, err)
	}
	grant := domain.SupportGrant{ID: "grant-1", OperatorUserID: "agent", SubjectType: domain.SupportSubjectCallRequest,
		SubjectID: "request-1", Scope: domain.SupportScopeMetadata, TicketRef: "ticket-1", Reason: "synthetic",
		CreatedByUserID: "privacy-admin", CreatedAt: now, ExpiresAt: now.Add(time.Hour)}
	if err := store.CreateSupportGrant(ctx, grant); err != nil {
		t.Fatal(err)
	}
	active, found, err := store.FindActiveSupportGrant(ctx, "agent", domain.SupportSubjectCallRequest, "request-1", []string{domain.SupportScopeMetadata}, now.Add(time.Minute))
	if err != nil || !found || active.ID != "grant-1" {
		t.Fatalf("active grant = %+v, found=%v, err=%v", active, found, err)
	}
	if _, found, _ := store.FindActiveSupportGrant(ctx, "agent", domain.SupportSubjectCallRequest, "request-1", []string{domain.SupportScopeTranscript}, now.Add(time.Minute)); found {
		t.Fatal("wrong scope was granted")
	}
	if _, found, _ := store.FindActiveSupportGrant(ctx, "agent", domain.SupportSubjectCallRequest, "request-1", []string{domain.SupportScopeMetadata}, now.Add(2*time.Hour)); found {
		t.Fatal("expired grant was active")
	}
	if err := store.RevokeSupportGrant(ctx, "grant-1", "privacy-admin", now); err != nil {
		t.Fatal(err)
	}
	if _, found, _ := store.FindActiveSupportGrant(ctx, "agent", domain.SupportSubjectCallRequest, "request-1", []string{domain.SupportScopeMetadata}, now.Add(time.Minute)); found {
		t.Fatal("revoked grant was active")
	}
	// Audit is an append-only JSON-lines file: records survive and nothing is removed.
	for _, id := range []string{"audit-1", "audit-2"} {
		if err := store.AppendOperatorAudit(ctx, domain.OperatorAuditEvent{
			ID: id, OccurredAt: now, ActorKind: "staff", ActorUserID: "privacy-admin",
			ActorRole: "privacy_admin", Action: "support.call_request.read", SubjectType: "call_request",
			SubjectID: "request-1", Outcome: "allowed", ReasonCode: "granted",
			Metadata: map[string]any{"segment_count": 1},
		}); err != nil {
			t.Fatal(err)
		}
	}
	events, next, err := store.ListOperatorAudit(ctx, 1, "")
	if err != nil || len(events) != 1 || next == "" {
		t.Fatalf("first audit page = %+v, next=%q, err=%v", events, next, err)
	}
	events2, _, err := store.ListOperatorAudit(ctx, 10, next)
	if err != nil || len(events2) != 1 {
		t.Fatalf("second audit page = %+v, err=%v", events2, err)
	}
	raw, err := os.ReadFile(store.supportAuditPath())
	if err != nil {
		t.Fatal(err)
	}
	var lines []domain.OperatorAuditEvent
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		var event domain.OperatorAuditEvent
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			t.Fatal(err)
		}
		lines = append(lines, event)
	}
	if len(lines) != 2 || lines[0].ActorUserID != "privacy-admin" {
		t.Fatalf("audit file lines = %+v", lines)
	}
}

func TestLocalOutboxTerminalizesExpiredSendingAtMaxAttempts(t *testing.T) {
	ctx := context.Background()
	store := newLocalTestStore(t)
	now := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	if _, err := store.EnqueueNotification(ctx, domain.NotificationEvent{
		ID: domain.NewNotificationEventID(), UserID: "u-max", Kind: domain.NotificationCallOutcome,
		SubjectType: domain.NotificationSubjectCallRequest, SubjectID: "request-max",
		Outcome: domain.NotifyOutcomeBooked, OccurredAt: now, CreatedAt: now,
		DedupeKey: "call_outcome:request-max",
	}, ports.NotificationChannels{Email: true}); err != nil {
		t.Fatal(err)
	}
	for attempt := 1; attempt <= 5; attempt++ {
		items, err := store.ClaimEmailOutbox(ctx, now, now.Add(time.Minute), "crash-worker", 10, 5)
		if err != nil || len(items) != 1 || items[0].Attempts != attempt {
			t.Fatalf("claim %d = %+v, %v", attempt, items, err)
		}
		// Crash: never mark the claimed row and let the lease expire.
		now = now.Add(2 * time.Minute)
	}
	items, err := store.ClaimEmailOutbox(ctx, now, now.Add(time.Minute), "crash-worker", 10, 5)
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

func TestLocalNotificationSourceWithdrawalConfirmationFacts(t *testing.T) {
	ctx := context.Background()
	store := newLocalTestStore(t)
	t0 := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	closed := t0.Add(2 * time.Minute)
	writeCreditState(t, store, func(state *creditState) {
		state.Withdrawals["w-received"] = domain.WithdrawalRequest{
			ID: "w-received", UserID: "u1", Status: domain.WithdrawalReceived, CreatedAt: t0.Add(time.Minute),
		}
		state.Withdrawals["w-rejected"] = domain.WithdrawalRequest{
			ID: "w-rejected", UserID: "u1", Status: domain.WithdrawalRejected, CreatedAt: t0, ClosedAt: &closed,
		}
		state.Withdrawals["w-active"] = domain.WithdrawalRequest{
			ID: "w-active", UserID: "u1", Status: domain.WithdrawalApproved, CreatedAt: t0.Add(3 * time.Minute),
		}
	})
	received, err := store.ListWithdrawalReceivedFacts(ctx, t0, "", t0.Add(time.Hour), 100)
	if err != nil || len(received) != 3 {
		t.Fatalf("received facts = %+v, err=%v", received, err)
	}
	if received[0].RequestID != "w-rejected" || received[1].RequestID != "w-received" || received[2].RequestID != "w-active" {
		t.Fatalf("received order = %+v", received)
	}
	status, err := store.ListWithdrawalStatusFacts(ctx, t0, "", t0.Add(time.Hour), 100)
	if err != nil || len(status) != 1 || status[0].RequestID != "w-rejected" ||
		status[0].Status != domain.WithdrawalRejected {
		t.Fatalf("status facts = %+v, err=%v", status, err)
	}
}

func TestLocalSyncSourceEnablementAdoptsExistingCursorAndResetsOnlyOnReenable(t *testing.T) {
	ctx := context.Background()
	store := newLocalTestStore(t)
	t0 := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := store.SetSourceWatermark(ctx, "call_outcome", t0, "cursor-1"); err != nil {
		t.Fatal(err)
	}
	// First deploy over an existing notifications store: the pre-existing cursor is
	// adopted, not reset to the deployment time.
	if err := store.SyncSourceEnablement(ctx, "enable:call_outcome", "call_outcome", true, t0.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	wm, ok, err := store.GetSourceWatermark(ctx, "call_outcome")
	if err != nil || !ok || !wm.At.Equal(t0) || wm.ID != "cursor-1" {
		t.Fatalf("adopted cursor = %+v, %v, %v", wm, ok, err)
	}
	if marker, ok, err := store.GetSourceWatermark(ctx, "enable:call_outcome"); err != nil || !ok || marker.ID != "enabled" {
		t.Fatalf("enablement marker = %+v, %v, %v", marker, ok, err)
	}
	// Disable then re-enable: this is a new approved window and must reset the cursor.
	if err := store.SyncSourceEnablement(ctx, "enable:call_outcome", "call_outcome", false, t0.Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	reenabled := t0.Add(3 * time.Hour)
	if err := store.SyncSourceEnablement(ctx, "enable:call_outcome", "call_outcome", true, reenabled); err != nil {
		t.Fatal(err)
	}
	if wm, ok, err := store.GetSourceWatermark(ctx, "call_outcome"); err != nil || !ok || !wm.At.Equal(reenabled) || wm.ID != "" {
		t.Fatalf("re-enabled cursor = %+v, %v, %v", wm, ok, err)
	}
}
