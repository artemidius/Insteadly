package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/artemidius/insteadly/internal/adapters/storage/local"
	"github.com/artemidius/insteadly/internal/core/domain"
)

func setupSupportCLI(t *testing.T) (*local.Store, string, domain.UserID, domain.UserID) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("INSTEADLY_STORAGE_LOCAL_DIR", dir)
	store, err := local.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	admin, _, err := store.UpsertFirebaseUser(context.Background(), domain.FirebaseUserInput{
		FirebaseUID: "cli-admin", Email: "cli-admin@example.test", EmailVerified: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	agent, _, err := store.UpsertFirebaseUser(context.Background(), domain.FirebaseUserInput{
		FirebaseUID: "cli-agent", Email: "cli-agent@example.test", EmailVerified: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	return store, dir, admin.ID, agent.ID
}

func TestSupportCLIBootstrapGrantNoSelfTTLCeilingAndAudit(t *testing.T) {
	store, _, admin, agent := setupSupportCLI(t)
	var out, errBuf bytes.Buffer
	if err := run([]string{"operator", "add", "-user", string(admin), "-role", "privacy_admin",
		"-actor", string(admin), "-reason", "synthetic bootstrap", "-bootstrap"}, &out, &errBuf); err != nil {
		t.Fatalf("bootstrap: %v", err)
	}
	if !strings.Contains(out.String(), "role=privacy_admin") {
		t.Fatalf("bootstrap output = %q", out.String())
	}
	out.Reset()
	if err := run([]string{"operator", "add", "-user", string(agent), "-role", "privacy_admin",
		"-actor", "owner", "-reason", "late bootstrap", "-bootstrap"}, &out, &errBuf); err == nil {
		t.Fatal("bootstrap succeeded after an operator already existed")
	}
	if err := run([]string{"operator", "add", "-user", string(agent), "-role", "support_agent",
		"-actor", string(admin), "-reason", "synthetic staff"}, &out, &errBuf); err != nil {
		t.Fatalf("add agent: %v", err)
	}
	if err := run([]string{"operator", "revoke", "-user", string(admin), "-actor", string(agent), "-reason", "non-admin revoke"}, &out, &errBuf); err == nil {
		t.Fatal("non-admin revoke succeeded")
	}
	if err := run([]string{"operator", "revoke", "-user", string(agent), "-actor", string(admin), "-reason", "bootstrap flag", "-bootstrap"}, &out, &errBuf); err == nil {
		t.Fatal("operator revoke accepted a bootstrap flag")
	}
	// Self-grant is denied.
	if err := run([]string{"grant", "create", "-operator", string(admin), "-subject-type", "call_request",
		"-subject", "request-1", "-scope", "metadata", "-ticket", "ticket-1", "-reason", "synthetic",
		"-expires-at", time.Now().Add(20 * time.Minute).UTC().Format(time.RFC3339), "-actor", string(admin)}, &out, &errBuf); err == nil {
		t.Fatal("self-grant succeeded")
	}
	// TTL above the 1h default ceiling is rejected.
	if err := run([]string{"grant", "create", "-operator", string(agent), "-subject-type", "call_request",
		"-subject", "request-1", "-scope", "metadata", "-ticket", "ticket-1", "-reason", "synthetic",
		"-expires-at", time.Now().Add(2 * time.Hour).UTC().Format(time.RFC3339), "-actor", string(admin)}, &out, &errBuf); err == nil {
		t.Fatal("grant above TTL ceiling succeeded")
	}
	// A valid scoped grant prints only safe identifiers.
	out.Reset()
	if err := run([]string{"grant", "create", "-operator", string(agent), "-subject-type", "call_request",
		"-subject", "request-1", "-scope", "metadata", "-ticket", "ticket-1", "-reason", "synthetic reason",
		"-expires-at", time.Now().Add(20 * time.Minute).UTC().Format(time.RFC3339), "-actor", string(admin)}, &out, &errBuf); err != nil {
		t.Fatalf("grant create: %v", err)
	}
	if !strings.Contains(out.String(), "subject=request-1") || strings.Contains(out.String(), "synthetic reason") {
		t.Fatalf("grant create output = %q", out.String())
	}
	grants, err := store.ListSupportGrants(context.Background())
	if err != nil || len(grants) != 1 {
		t.Fatalf("grants = %+v, %v", grants, err)
	}
	out.Reset()
	if err := run([]string{"grant", "list", "-actor", string(admin)}, &out, &errBuf); err != nil {
		t.Fatalf("grant list: %v", err)
	}
	if !strings.Contains(out.String(), "status=active") || strings.Contains(out.String(), "synthetic reason") {
		t.Fatalf("grant list output = %q", out.String())
	}
	if err := run([]string{"grant", "revoke", "-grant", grants[0].ID, "-actor", string(admin), "-reason", "synthetic revoke"}, &out, &errBuf); err != nil {
		t.Fatalf("grant revoke: %v", err)
	}
	revoked, _ := store.GetSupportGrant(context.Background(), grants[0].ID)
	if revoked.RevokedAt == nil {
		t.Fatal("grant was not revoked")
	}
	// All writes appended content-free audit rows.
	events, _, err := store.ListOperatorAudit(context.Background(), 100, "")
	if err != nil || len(events) < 4 {
		t.Fatalf("audit events = %d, %v", len(events), err)
	}
	for _, event := range events {
		if strings.Contains(event.ReasonCode, "synthetic") {
			t.Errorf("free-text reason stored in audit: %+v", event)
		}
	}
}

func TestSupportCLIRejectsAboveCeilingTTLConfig(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("INSTEADLY_STORAGE_LOCAL_DIR", dir)
	t.Setenv("INSTEADLY_SUPPORT_MAX_GRANT_TTL", "25h")
	var out, errBuf bytes.Buffer
	if err := run([]string{"grant", "list", "-actor", "any"}, &out, &errBuf); err == nil {
		t.Fatal("CLI accepted a grant TTL ceiling above 24h")
	}
}

func TestSupportCLIRequiresActorAndReason(t *testing.T) {
	_, _, admin, _ := setupSupportCLI(t)
	var out, errBuf bytes.Buffer
	if err := run([]string{"operator", "add", "-user", string(admin), "-role", "privacy_admin", "-bootstrap"}, &out, &errBuf); err == nil {
		t.Fatal("missing actor/reason was accepted")
	}
}

func TestSupportCLIRestrictionsAndAudit(t *testing.T) {
	store, _, admin, agent := setupSupportCLI(t)
	var out, errBuf bytes.Buffer
	if err := run([]string{"operator", "add", "-user", string(admin), "-role", "privacy_admin",
		"-actor", string(admin), "-reason", "synthetic bootstrap", "-bootstrap"}, &out, &errBuf); err != nil {
		t.Fatalf("bootstrap: %v", err)
	}
	// Non-admin and free-text reason codes are refused.
	if err := run([]string{"restrict", "-user", string(agent), "-scope", "calls", "-reason-code", "abuse",
		"-ticket", "ticket-1", "-actor", "not-an-operator", "-reason", "synthetic"}, &out, &errBuf); err == nil {
		t.Fatal("non-operator restriction succeeded")
	}
	if err := run([]string{"restrict", "-user", string(agent), "-scope", "calls", "-reason-code", "free text",
		"-ticket", "ticket-1", "-actor", string(admin), "-reason", "synthetic"}, &out, &errBuf); err == nil {
		t.Fatal("unsafe reason code accepted")
	}
	out.Reset()
	if err := run([]string{"restrict", "-user", string(agent), "-scope", "calls", "-reason-code", "abuse",
		"-ticket", "ticket-1", "-actor", string(admin), "-reason", "synthetic containment"}, &out, &errBuf); err != nil {
		t.Fatalf("restrict: %v", err)
	}
	if !strings.Contains(out.String(), "scope=calls") || strings.Contains(out.String(), "synthetic containment") {
		t.Fatalf("restrict output = %q", out.String())
	}
	restriction, ok, err := store.FindActiveAccountRestriction(context.Background(), agent, "calls", time.Now().UTC())
	if err != nil || !ok || restriction.ReasonCode != "abuse" {
		t.Fatalf("restriction = %+v, %v, %v", restriction, ok, err)
	}
	out.Reset()
	if err := run([]string{"release", "-user", string(agent), "-scope", "calls", "-actor", string(admin), "-reason", "resolved"}, &out, &errBuf); err != nil {
		t.Fatalf("release: %v", err)
	}
	if _, ok, _ := store.FindActiveAccountRestriction(context.Background(), agent, "calls", time.Now().UTC()); ok {
		t.Fatal("restriction still active after release")
	}
	out.Reset()
	if err := run([]string{"audit", "list", "-actor", string(admin), "-limit", "50"}, &out, &errBuf); err != nil {
		t.Fatalf("audit list: %v", err)
	}
	if !strings.Contains(out.String(), "action=account.restrict") || strings.Contains(out.String(), "synthetic containment") {
		t.Fatalf("audit list output = %q", out.String())
	}
}

func TestSupportCLIRequestIntakeListStatus(t *testing.T) {
	store, _, admin, agent := setupSupportCLI(t)
	var out, errBuf bytes.Buffer
	if err := run([]string{"operator", "add", "-user", string(admin), "-role", "privacy_admin",
		"-actor", string(admin), "-reason", "synthetic bootstrap", "-bootstrap"}, &out, &errBuf); err != nil {
		t.Fatalf("bootstrap: %v", err)
	}
	const sentinel = "CLI_SENTINEL_MESSAGE"
	out.Reset()
	if err := run([]string{"request", "intake", "-user", string(agent), "-category", "privacy",
		"-source", "email", "-evidence", "message-ref-1", "-idempotency-key", "cli-request-1",
		"-actor", string(admin), "-message", sentinel}, &out, &errBuf); err != nil {
		t.Fatalf("request intake: %v", err)
	}
	if !strings.Contains(out.String(), "source=email") || strings.Contains(out.String(), sentinel) {
		t.Fatalf("request intake output = %q", out.String())
	}
	requests, err := store.ListSupportRequestsForUser(context.Background(), agent, 10)
	if err != nil || len(requests) != 1 || requests[0].Message != sentinel || requests[0].SourceEvidence != "message-ref-1" {
		t.Fatalf("stored requests = %+v, %v", requests, err)
	}
	requestID := requests[0].ID
	out.Reset()
	if err := run([]string{"request", "list", "-actor", string(admin), "-limit", "50"}, &out, &errBuf); err != nil {
		t.Fatalf("request list: %v", err)
	}
	if !strings.Contains(out.String(), "request="+requestID) || strings.Contains(out.String(), sentinel) {
		t.Fatalf("request list output = %q", out.String())
	}
	if err := run([]string{"request", "list", "-actor", string(agent)}, &out, &errBuf); err == nil {
		t.Fatal("non-operator request list succeeded")
	}
	out.Reset()
	if err := run([]string{"request", "status", "-request", requestID, "-status", "under_review",
		"-reason-code", "triage", "-actor", string(admin)}, &out, &errBuf); err != nil {
		t.Fatalf("request status: %v", err)
	}
	if !strings.Contains(out.String(), "status=under_review") || strings.Contains(out.String(), sentinel) {
		t.Fatalf("request status output = %q", out.String())
	}
	if err := run([]string{"request", "status", "-request", requestID, "-status", "closed",
		"-reason-code", "free text", "-actor", string(admin)}, &out, &errBuf); err == nil {
		t.Fatal("unsafe request status reason accepted")
	}

	messagePath := filepath.Join(t.TempDir(), "message.txt")
	if err := os.WriteFile(messagePath, []byte("CLI_FILE_MESSAGE"), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := run([]string{"request", "intake", "-user", string(agent), "-category", "call",
		"-source", "post", "-evidence", "post-ref-1", "-idempotency-key", "cli-request-2",
		"-actor", string(admin), "-message-file", messagePath}, &out, &errBuf); err != nil {
		t.Fatalf("request intake from file: %v", err)
	}
	if strings.Contains(out.String(), "CLI_FILE_MESSAGE") {
		t.Fatalf("request intake output leaked file content: %q", out.String())
	}
}
