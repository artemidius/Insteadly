package main

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/artemidius/insteadly/internal/adapters/storage/local"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

func setupNotifyCLI(t *testing.T) (*local.Store, domain.UserID) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("INSTEADLY_STORAGE_LOCAL_DIR", dir)
	store, err := local.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	user, _, err := store.UpsertFirebaseUser(context.Background(), domain.FirebaseUserInput{
		FirebaseUID: "notify-cli-user", Email: "synthetic-recipient@example.test", EmailVerified: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	if _, err := store.EnqueueNotification(context.Background(), domain.NotificationEvent{
		ID: "notify-cli-event", UserID: user.ID, Kind: domain.NotificationCallOutcome,
		SubjectType: domain.NotificationSubjectCallRequest, SubjectID: "request-1",
		Outcome: domain.NotifyOutcomeBooked, OccurredAt: now, CreatedAt: now,
		DedupeKey: "call_outcome:request-1",
	}, ports.NotificationChannels{Email: true}); err != nil {
		t.Fatal(err)
	}
	return store, user.ID
}

func TestNotifyCLIStatusCancelAndAuditNoRecipient(t *testing.T) {
	store, userID := setupNotifyCLI(t)
	var out, errBuf bytes.Buffer
	if err := run([]string{"status"}, &out, &errBuf); err != nil {
		t.Fatalf("status: %v", err)
	}
	if !strings.Contains(out.String(), "state=pending count=1") || strings.Contains(out.String(), "example.test") {
		t.Fatalf("status output = %q", out.String())
	}
	out.Reset()
	if err := run([]string{"cancel", "-user", string(userID), "-actor", "operator-1", "-reason", "synthetic incident"}, &out, &errBuf); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if !strings.Contains(out.String(), "cancelled=1") || strings.Contains(out.String(), "example.test") {
		t.Fatalf("cancel output = %q", out.String())
	}
	counts, err := store.EmailOutboxCounts(context.Background())
	if err != nil || counts[domain.EmailCancelled] != 1 {
		t.Fatalf("counts = %+v, %v", counts, err)
	}
	events, _, err := store.ListOperatorAudit(context.Background(), 10, "")
	if err != nil || len(events) != 1 || events[0].Action != "notify.cancel" || events[0].ActorUserID != "operator-1" {
		t.Fatalf("audit = %+v, %v", events, err)
	}
	// Required actor/reason.
	if err := run([]string{"cancel", "-user", string(userID), "-actor", "operator-1"}, &out, &errBuf); err == nil {
		t.Fatal("cancel without reason was accepted")
	}
}
