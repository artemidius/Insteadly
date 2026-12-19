package demo

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

type fakeAttempts struct {
	attempt domain.CallAttempt
	seen    []domain.CallAttemptStatus
	now     time.Time
}

func (f *fakeAttempts) GetAttempt(context.Context, domain.CallID) (domain.CallAttempt, error) {
	return f.attempt, nil
}

func (f *fakeAttempts) UpdateAttempt(_ context.Context, _ domain.CallID, fn func(*domain.CallAttempt) error) (domain.CallAttempt, error) {
	if err := fn(&f.attempt); err != nil {
		return domain.CallAttempt{}, err
	}
	if f.attempt.Status == domain.AttemptDialing && f.attempt.StartedAt == nil {
		f.attempt.StartedAt = &f.now
	}
	if f.attempt.Status == domain.AttemptInCall && f.attempt.ConnectedAt == nil {
		connected := f.now
		f.attempt.ConnectedAt = &connected
	}
	f.seen = append(f.seen, f.attempt.Status)
	return f.attempt, nil
}

type fakeSink struct{ utterances []ports.TranscriptUtterance }

func (s *fakeSink) EmitTranscript(u ports.TranscriptUtterance) {
	s.utterances = append(s.utterances, u)
}

func TestMockRunnerAdvancesAttemptEmitsScriptAndBooks(t *testing.T) {
	start := time.Date(2026, 12, 19, 13, 50, 0, 0, time.UTC) // Saturday
	attempts := &fakeAttempts{now: start, attempt: domain.CallAttempt{
		ID: "call-demo-1", Status: domain.AttemptScheduled,
		DialPractice: domain.Practice{Name: "Demo Practice One", OpeningHours: domain.OpeningHours{Timezone: "Europe/Vienna"}},
	}}
	sink := &fakeSink{}
	runner := New(Config{Attempts: attempts, Transcript: sink, Clock: func() time.Time { return start }, Pacing: -1})
	order, err := runner.Run(context.Background(), domain.OrderID("call-demo-1"))
	if err != nil {
		t.Fatal(err)
	}
	if order.Status != domain.OrderFinished || order.Outcome == nil || order.Outcome.Kind != domain.OutcomeBooked {
		t.Fatalf("order = %+v", order)
	}
	wantStatuses := []domain.CallAttemptStatus{
		domain.AttemptDialing, domain.AttemptRinging, domain.AttemptInCall, domain.AttemptFinished,
	}
	if len(attempts.seen) != len(wantStatuses) {
		t.Fatalf("status sequence = %v", attempts.seen)
	}
	for i, want := range wantStatuses {
		if attempts.seen[i] != want {
			t.Errorf("status[%d] = %s, want %s", i, attempts.seen[i], want)
		}
	}
	slot := order.Outcome.BookedSlot
	if slot == nil || slot.DateTime.Weekday() == time.Saturday || slot.DateTime.Weekday() == time.Sunday {
		t.Fatalf("booked slot is not a weekday: %+v", slot)
	}
	if !slot.DateTime.After(start) || slot.EndsAt == nil || slot.EndsAt.Sub(slot.DateTime) != 30*time.Minute {
		t.Errorf("booked slot must be a future 30-minute appointment: %+v", slot)
	}
	if slot.Practice != "Demo Practice One" || slot.Doctor != "Demo Doctor" ||
		!strings.HasPrefix(slot.ConfirmationCode, "DEMO-") {
		t.Errorf("booked slot content = %+v", slot)
	}
	if len(sink.utterances) != 4 {
		t.Fatalf("utterances = %d, want 4", len(sink.utterances))
	}
	if !strings.Contains(sink.utterances[2].Text, "Demo Practice One") {
		t.Errorf("practice utterance = %q", sink.utterances[2].Text)
	}
	if !strings.Contains(sink.utterances[3].Text, slot.ConfirmationCode) {
		t.Errorf("confirmation utterance = %q, want %s", sink.utterances[3].Text, slot.ConfirmationCode)
	}
}

func TestMockRunnerNeedsAttemptStoreOnly(t *testing.T) {
	// The runner has no telephony/STT/TTS/dialogue/recorder fields: constructing it with
	// only the attempt store and sink must be possible and cannot dial.
	if runner := New(Config{}); runner == nil {
		t.Fatal("New returned nil")
	}
}

func TestDemoPacingIsPositiveAndTheDefault(t *testing.T) {
	if DemoPacing <= 0 {
		t.Fatalf("DemoPacing = %v, want a positive observable pacing", DemoPacing)
	}
	if got := New(Config{}).Pacing(); got != DemoPacing {
		t.Fatalf("default pacing = %v, want %v", got, DemoPacing)
	}
	if got := New(Config{Pacing: -1}).Pacing(); got >= 0 {
		t.Fatalf("test pacing = %v, want negative (no sleeps)", got)
	}
}
