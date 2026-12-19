package main

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	cataloguefixture "github.com/artemidius/insteadly/internal/adapters/catalogue/fixture"
	"github.com/artemidius/insteadly/internal/adapters/storage/local"
	"github.com/artemidius/insteadly/internal/core/config"
	"github.com/artemidius/insteadly/internal/core/credits"
	"github.com/artemidius/insteadly/internal/core/domain"
)

func cliEnv(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("INSTEADLY_STORAGE_PROVIDER", "local")
	t.Setenv("INSTEADLY_STORAGE_LOCAL_DIR", dir)
	t.Setenv("INSTEADLY_AUTH_MODE", "off")
	t.Setenv("INSTEADLY_ENVIRONMENT", "development")
	t.Setenv("INSTEADLY_CALL_PACKS_MODE", "disabled")
	return dir
}

func runCLI(t *testing.T, args ...string) string {
	t.Helper()
	var stdout, stderr bytes.Buffer
	if err := run(args, &stdout, &stderr); err != nil {
		t.Fatalf("run %v: %v (stderr: %s)", args, err, stderr.String())
	}
	return stdout.String()
}

func TestCLIGrantInspectAdjustExpire(t *testing.T) {
	dir := cliEnv(t)
	user := "11111111111111111111111111111111"
	expiry := time.Now().UTC().Add(2 * time.Hour).Format(time.RFC3339)
	out := runCLI(t, "grant",
		"-user", user, "-credits", "3", "-market", "at-vienna", "-timezone", "Europe/Vienna",
		"-expires-at", expiry, "-actor", "op", "-reason", "pilot", "-idempotency-key", "cli-grant-1")
	if !strings.Contains(out, "granted lot") {
		t.Fatalf("grant output = %q", out)
	}
	store, err := local.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	cat, err := cataloguefixture.New()
	if err != nil {
		t.Fatal(err)
	}
	svc := &credits.Service{Store: store, Catalogue: cat}
	balance, err := svc.Balance(context.Background(), domain.UserID(user))
	if err != nil || len(balance.Lots) != 1 || balance.Available != 3 {
		t.Fatalf("balance = %+v, err=%v", balance, err)
	}
	lotID := string(balance.Lots[0].Lot.ID)
	out = runCLI(t, "adjust", "-user", user, "-lot", lotID, "-credits", "2",
		"-actor", "op", "-reason", "support", "-idempotency-key", "cli-adjust-1")
	if !strings.Contains(out, "credits=2") {
		t.Fatalf("adjust output = %q", out)
	}
	out = runCLI(t, "inspect", "-user", user)
	if !strings.Contains(out, user) || !strings.Contains(out, lotID) {
		t.Fatalf("inspect output missing user/lot: %s", out)
	}
	out = runCLI(t, "expire", "-user", user, "-actor", "op", "-reason", "sweep")
	if !strings.Contains(out, "expired due lots") {
		t.Fatalf("expire output = %q", out)
	}
	// Idempotent repeated grant returns the same lot and does not add credits.
	out = runCLI(t, "grant",
		"-user", user, "-credits", "3", "-market", "at-vienna", "-timezone", "Europe/Vienna",
		"-expires-at", expiry, "-actor", "op", "-reason", "pilot", "-idempotency-key", "cli-grant-1")
	if !strings.Contains(out, "granted lot") {
		t.Fatalf("idempotent grant output = %q", out)
	}
	balance, _ = svc.Balance(context.Background(), domain.UserID(user))
	if balance.Available != 5 {
		t.Fatalf("idempotent grant balance = %+v", balance)
	}
}

func TestCLIRequiresAuditFlags(t *testing.T) {
	cliEnv(t)
	var stdout, stderr bytes.Buffer
	if err := run([]string{"grant", "-user", "u", "-credits", "1", "-market", "m", "-expires-at", time.Now().Add(time.Hour).Format(time.RFC3339)}, &stdout, &stderr); err == nil {
		t.Fatal("grant without actor/reason/idempotency succeeded")
	}
	stdout.Reset()
	if err := run([]string{"inspect"}, &stdout, &stderr); err == nil {
		t.Fatal("inspect without user succeeded")
	}
	if err := run([]string{"reconcile"}, &stdout, &stderr); err == nil {
		t.Fatal("reconcile without test mode succeeded")
	}
	// No HTTP admin surface is exposed by the CLI: unknown subcommands fail.
	if err := run([]string{"admin-grant"}, &stdout, &stderr); err == nil {
		t.Fatal("unknown subcommand succeeded")
	}
	_ = filepath.Join
}

func TestCLIReportIsReadOnlyAndPIIFree(t *testing.T) {
	cliEnv(t)
	user := "22222222222222222222222222222222"
	expiry := time.Now().UTC().Add(2 * time.Hour).Format(time.RFC3339)
	runCLI(t, "grant",
		"-user", user, "-credits", "4", "-market", "at-vienna", "-timezone", "Europe/Vienna",
		"-expires-at", expiry, "-actor", "synthetic-operator", "-reason", "synthetic reason",
		"-idempotency-key", "report-grant-1")
	out := runCLI(t, "report", "-horizon", "24h")
	for _, want := range []string{"lots_total=1", "lots_approaching_expiry=1", "ledger_grant_count=1 credits=4", "reconciliation_mismatches=0"} {
		if !strings.Contains(out, want) {
			t.Errorf("report missing %q: %s", want, out)
		}
	}
	for _, secret := range []string{user, "synthetic-operator", "synthetic reason"} {
		if strings.Contains(out, secret) {
			t.Errorf("report leaked %q: %s", secret, out)
		}
	}
}

func TestCLIOpenCatalogueUsesSelectedMode(t *testing.T) {
	shipping, err := openCatalogue("", config.Config{})
	if err != nil {
		t.Fatal(err)
	}
	shippingSnapshot, err := shipping.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, market := range shippingSnapshot.Markets {
		if market.ID == "at-vienna" && market.Enabled {
			t.Fatal("default CLI catalogue must remain shipping/fail-closed")
		}
	}
	paymentTest, err := openCatalogue("payment_test", config.Config{})
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := paymentTest.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(snapshot.Version, "-payment-test") {
		t.Errorf("CLI payment-test version = %q", snapshot.Version)
	}
	if len(snapshot.Markets) != 1 || !snapshot.Markets[0].Enabled || len(snapshot.Markets[0].CallLanguages) != 1 || snapshot.Markets[0].CallLanguages[0] != "de" {
		t.Errorf("CLI payment-test market = %+v", snapshot.Markets)
	}
	if _, err := openCatalogue("bogus", config.Config{}); err == nil {
		t.Fatal("unknown CLI catalogue mode accepted")
	}
}
