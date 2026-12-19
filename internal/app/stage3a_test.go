package app

import (
	"context"
	"testing"
	"time"
)

func TestStage3AAppComposesFailClosed(t *testing.T) {
	a, err := New(testConfig(t))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = a.Close(ctx)
		_ = a.CloseStorage()
	})
	if a.Directory == nil || a.Directory.Reader == nil {
		t.Fatal("directory service/reader is not wired")
	}
	if a.Directory.AllowSynthetic {
		t.Error("shipping composition must never allow synthetic directory records; demo.mode=mock is the only env-selectable path and production refuses it")
	}
	if a.CallCards == nil || a.CallCards.Store == nil {
		t.Fatal("call-card service is not wired")
	}
	if a.CallCards.Legal != nil {
		t.Error("production composition must not contain a call-consent source")
	}
	if a.Assistant == nil {
		t.Fatal("assistant service is not wired (it must still return unavailable)")
	}
	if a.Assistant.Assistant != nil {
		t.Error("assistant provider must default off in the composition root")
	}
	if a.CallConsent != nil {
		t.Error("production composition must not expose a call-consent fixture")
	}
}

func TestStage4ACompositionCallsDisabledByDefault(t *testing.T) {
	a, err := New(testConfig(t))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = a.Close(ctx)
		_ = a.CloseStorage()
	})
	if a.Calls == nil || a.Calls.Store == nil || a.Calls.Credits == nil {
		t.Fatal("calls service/store/credits are not wired")
	}
	if a.Calls.Runner != nil || a.CallsAgent != nil || a.CallsRunner != nil {
		t.Error("calls engine must not be constructed when calls.enabled is false")
	}
	if a.Config.Calls.Enabled {
		t.Error("calls.enabled must default false")
	}
	control, err := a.Calls.Store.ReadCallControl(context.Background())
	if err != nil {
		t.Fatalf("ReadCallControl: %v", err)
	}
	if control.DialingEnabled || control.CancelActive {
		t.Fatalf("absent call control must mean dialing disabled: %+v", control)
	}
}
