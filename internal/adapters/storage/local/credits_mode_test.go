package local

import (
	"context"
	"errors"
	"testing"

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
