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
		t.Error("production composition must never allow synthetic directory records")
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
