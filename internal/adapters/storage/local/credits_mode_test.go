package local

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

func TestLocalLegacyPurchasesWithoutModeAreTestRecords(t *testing.T) {
	store, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	state := emptyCreditState()
	state.Purchases["legacy-purchase"] = domain.Purchase{ID: "legacy-purchase", UserID: "owner", Status: domain.PurchaseCheckoutPending}
	if err := store.saveCreditState(state); err != nil {
		t.Fatal(err)
	}
	purchase, err := store.GetPurchaseByID(context.Background(), "legacy-purchase")
	if err != nil {
		t.Fatal(err)
	}
	if purchase.Mode != domain.PaymentModeTest {
		t.Fatalf("legacy purchase mode = %q, want test", purchase.Mode)
	}
	// A new insert must carry an explicit mode.
	err = store.WithUserLock(context.Background(), "owner", func(tx ports.CreditTx) error {
		return tx.InsertPurchase(domain.Purchase{ID: "new-purchase", UserID: "owner", Mode: ""})
	})
	if !errors.Is(err, ports.ErrInvalidInput) {
		t.Fatalf("mode-less insert err = %v, want ErrInvalidInput", err)
	}
}

func TestLocalProviderRefundRecordsAreSorted(t *testing.T) {
	store, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	earlier := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	later := earlier.Add(time.Minute)
	records := []domain.ProviderRefundRecord{
		{ID: "refund-late", RequestID: "req", PurchaseID: "pur", UserID: "owner", Provider: "stripe",
			ProviderRefundID: "re_late", AmountMinor: 399, Currency: "EUR", Status: "pending",
			CreatedAt: later, UpdatedAt: later},
		{ID: "refund-early", RequestID: "req", PurchaseID: "pur", UserID: "owner", Provider: "stripe",
			ProviderRefundID: "re_early", AmountMinor: 399, Currency: "EUR", Status: "pending",
			CreatedAt: earlier, UpdatedAt: earlier},
	}
	for _, record := range records {
		record := record
		if err := store.WithUserLock(ctx, "owner", func(tx ports.CreditTx) error {
			return tx.InsertProviderRefundRecord(record)
		}); err != nil {
			t.Fatal(err)
		}
	}
	var txRecords []domain.ProviderRefundRecord
	if err := store.WithUserLock(ctx, "owner", func(tx ports.CreditTx) error {
		var err error
		txRecords, err = tx.ListProviderRefundRecords("owner")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	outer, err := store.ListProviderRefundRecords(ctx, "owner")
	if err != nil {
		t.Fatal(err)
	}
	for name, got := range map[string][]domain.ProviderRefundRecord{"tx": txRecords, "store": outer} {
		if len(got) != 2 || got[0].ProviderRefundID != "re_early" || got[1].ProviderRefundID != "re_late" {
			t.Fatalf("%s provider refunds = %+v, want oldest first", name, got)
		}
	}
}
