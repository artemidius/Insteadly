// Package demo is the Stage 6E non-dialling mock call runner. It is retained only as a
// test fixture; production composition no longer selects it. It is constructed with only
// the call-attempt store, the transcript sink and a clock. It has no telephony, STT,
// TTS, dialogue or recorder dependency, so it cannot dial. It
// advances the real durable attempt, emits the fixed demo script and returns a booked
// outcome that the real scheduler validates and finalises.
package demo

import (
	"context"
	"strings"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

// DemoPacing is the shared short demo pacing used by the test fixtures
// and the browser fixture. It keeps the calling state and progressive transcript
// observable while staying short. A negative pacing disables sleeps entirely (Go tests).
const DemoPacing = 250 * time.Millisecond

const (
	disclosureDE   = "Guten Tag, ich bin ein KI-Assistent. Dieser Anruf ist ein Demo-Anruf mit Demo-Daten."
	requestDE      = "Ich möchte einen Termin für eine Demo-Patientin vereinbaren."
	practicePre    = "Guten Tag, hier ist die Praxis "
	practicePost   = ". Wir können Ihnen nächsten Werktag einen Termin anbieten."
	confirmedPre   = "Vielen Dank, der Termin ist bestätigt. Die Bestätigungsnummer lautet "
	confirmedPost  = "."
	demoDoctorName = "Demo Doctor"
)

// Config is the complete runner dependency set. There is deliberately no provider port.
type Config struct {
	Attempts   ports.CallAttemptBackend
	Transcript ports.TranscriptSink
	Clock      func() time.Time
	// Pacing is the sleep between durable steps; zero uses the default, negative disables.
	Pacing time.Duration
}

// Runner is the mock call runner.
type Runner struct {
	attempts   ports.CallAttemptBackend
	transcript ports.TranscriptSink
	clock      func() time.Time
	pacing     time.Duration
}

// New builds the mock runner.
func New(cfg Config) *Runner {
	pacing := cfg.Pacing
	if pacing == 0 {
		pacing = DemoPacing
	}
	clock := cfg.Clock
	if clock == nil {
		clock = time.Now
	}
	return &Runner{attempts: cfg.Attempts, transcript: cfg.Transcript, clock: clock, pacing: pacing}
}

// Pacing returns the effective runner pacing (positive for the test fixture,
// negative when a Go test disabled sleeps).
func (r *Runner) Pacing() time.Duration {
	if r == nil {
		return 0
	}
	return r.pacing
}

// Run advances the durable attempt through dialing, ringing, in_call and finished. It
// never writes appointments, credits or notifications: the real scheduler does that.
func (r *Runner) Run(ctx context.Context, id domain.OrderID) (domain.Order, error) {
	attemptID := domain.CallID(id)
	if r == nil || r.attempts == nil {
		return domain.Order{}, ports.ErrInvalidInput
	}
	for _, status := range []domain.CallAttemptStatus{domain.AttemptDialing, domain.AttemptRinging, domain.AttemptInCall} {
		if err := r.pause(ctx); err != nil {
			return domain.Order{}, err
		}
		if _, err := r.attempts.UpdateAttempt(ctx, attemptID, func(a *domain.CallAttempt) error {
			a.Status = status
			return nil
		}); err != nil {
			return domain.Order{}, err
		}
	}
	attempt, err := r.attempts.GetAttempt(ctx, attemptID)
	if err != nil {
		return domain.Order{}, err
	}
	if attempt.StartedAt == nil {
		return domain.Order{}, ports.ErrInvalidInput
	}
	code := confirmationCode(attempt.ID)
	practiceName := strings.TrimSpace(attempt.DialPractice.Name)
	slot, err := nextWeekday(r.now(), attempt)
	if err != nil {
		return domain.Order{}, err
	}
	ends := slot.Add(30 * time.Minute)
	outcome := domain.Outcome{Kind: domain.OutcomeBooked, Detail: "booked (demo call)", BookedSlot: &domain.BookedSlot{
		DateTime: slot, EndsAt: &ends, Doctor: demoDoctorName,
		Practice: practiceName, ConfirmationCode: code,
	}}
	for _, line := range []struct {
		speaker domain.TranscriptSpeaker
		text    string
	}{
		{domain.SpeakerAssistant, disclosureDE},
		{domain.SpeakerAssistant, requestDE},
		{domain.SpeakerPractice, practicePre + practiceName + practicePost},
		{domain.SpeakerAssistant, confirmedPre + code + confirmedPost},
	} {
		if r.transcript != nil {
			r.transcript.EmitTranscript(ports.TranscriptUtterance{
				CallID: attemptID, Speaker: line.speaker, Text: line.text, At: r.now(),
			})
		}
		if err := r.pause(ctx); err != nil {
			return domain.Order{}, err
		}
	}
	if _, err := r.attempts.UpdateAttempt(ctx, attemptID, func(a *domain.CallAttempt) error {
		a.Status = domain.AttemptFinished
		a.Outcome = &outcome
		return nil
	}); err != nil {
		return domain.Order{}, err
	}
	return domain.Order{ID: id, Status: domain.OrderFinished, Outcome: &outcome}, nil
}

func (r *Runner) now() time.Time {
	if r.clock != nil {
		return r.clock().UTC()
	}
	return time.Now().UTC()
}

func (r *Runner) pause(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if r.pacing < 0 {
		return nil
	}
	timer := time.NewTimer(r.pacing)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func confirmationCode(id domain.CallID) string {
	raw := strings.ToUpper(string(id))
	if len(raw) > 8 {
		raw = raw[:8]
	}
	return "DEMO-" + raw
}

func nextWeekday(now time.Time, attempt domain.CallAttempt) (time.Time, error) {
	zone := strings.TrimSpace(attempt.DialPractice.OpeningHours.Timezone)
	if zone == "" {
		zone = strings.TrimSpace(attempt.MarketTimezone)
	}
	if zone == "" {
		zone = "UTC"
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return time.Time{}, err
	}
	local := now.In(loc)
	start := time.Date(local.Year(), local.Month(), local.Day()+1, 9, 0, 0, 0, loc)
	for start.Weekday() == time.Saturday || start.Weekday() == time.Sunday {
		start = start.AddDate(0, 0, 1)
	}
	if attempt.StartedAt != nil && !start.After(attempt.StartedAt.UTC()) {
		start = start.AddDate(0, 0, 1)
		for start.Weekday() == time.Saturday || start.Weekday() == time.Sunday {
			start = start.AddDate(0, 0, 1)
		}
	}
	return start, nil
}
