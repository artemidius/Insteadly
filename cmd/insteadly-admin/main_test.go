package main

import (
	"bytes"
	"context"
	"testing"

	"github.com/artemidius/insteadly/internal/adapters/storage/local"
	"github.com/artemidius/insteadly/internal/core/domain"
)

func setupAdminCLI(t *testing.T) (*local.Store, domain.UserID, domain.UserID) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("INSTEADLY_STORAGE_LOCAL_DIR", dir)
	store, err := local.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	owner, _, err := store.UpsertFirebaseUser(context.Background(), domain.FirebaseUserInput{
		FirebaseUID: "cli-owner", Email: "owner@example.test", EmailVerified: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	other, _, err := store.UpsertFirebaseUser(context.Background(), domain.FirebaseUserInput{
		FirebaseUID: "cli-other", Email: "other@example.test", EmailVerified: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	return store, owner.ID, other.ID
}

func TestAdminCLIBootstrapAndSubsequentGrantAudit(t *testing.T) {
	store, owner, other := setupAdminCLI(t)
	var out, errBuf bytes.Buffer
	if err := run([]string{"grant", "-email", "owner@example.test", "-actor", "owner",
		"-reason", "first admin", "-bootstrap"}, &out, &errBuf); err != nil {
		t.Fatalf("bootstrap: %v", err)
	}
	if !bytes.Contains(out.Bytes(), []byte("role=admin")) {
		t.Fatalf("bootstrap output = %q", out.String())
	}
	updated, err := store.GetUser(context.Background(), owner)
	if err != nil || updated.Role != domain.UserRoleAdmin {
		t.Fatalf("owner role = %+v, %v", updated, err)
	}
	out.Reset()
	if err := run([]string{"grant", "-user", string(other), "-actor", "owner",
		"-reason", "second admin", "-bootstrap"}, &out, &errBuf); err == nil {
		t.Fatal("bootstrap succeeded while an eligible admin existed")
	}
	if err := run([]string{"grant", "-user", string(other), "-actor", "missing-actor",
		"-reason", "second admin"}, &out, &errBuf); err == nil {
		t.Fatal("non-bootstrap grant without an active admin actor succeeded")
	}
	if err := run([]string{"grant", "-user", string(other), "-actor", string(owner),
		"-reason", "second admin"}, &out, &errBuf); err != nil {
		t.Fatalf("subsequent grant: %v", err)
	}
	updated, err = store.GetUser(context.Background(), other)
	if err != nil || updated.Role != domain.UserRoleAdmin {
		t.Fatalf("other role = %+v, %v", updated, err)
	}
	if err := run([]string{"grant", "-email", "missing@example.test", "-actor", string(owner),
		"-reason", "no account"}, &out, &errBuf); err == nil {
		t.Fatal("grant to a missing account succeeded")
	}
	events, _, err := store.ListOperatorAudit(context.Background(), 20, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 {
		t.Fatalf("audit rows = %d, want 2 (failed attempts add none)", len(events))
	}
	for _, event := range events {
		if event.ActorKind != "operator" || event.SubjectType != "user" || event.Outcome != "allowed" {
			t.Errorf("audit event = %+v", event)
		}
	}
}
