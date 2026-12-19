package calls

import (
	"context"
	"testing"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
)

func TestShouldConsumeCreditExactPredicate(t *testing.T) {
	connected := time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC)
	attempt := domain.CallAttempt{ConnectedAt: &connected}
	cases := []struct {
		name      string
		attempt   domain.CallAttempt
		outcome   *domain.Outcome
		runnerErr bool
		want      bool
	}{
		{"not connected", domain.CallAttempt{}, &domain.Outcome{Kind: domain.OutcomeBooked}, false, false},
		{"runner error", attempt, &domain.Outcome{Kind: domain.OutcomeBooked}, true, false},
		{"nil outcome", attempt, nil, false, false},
		{"booked", attempt, &domain.Outcome{Kind: domain.OutcomeBooked}, false, true},
		{"callback", attempt, &domain.Outcome{Kind: domain.OutcomeCallbackNeeded}, false, true},
		{"consumer abort", attempt, &domain.Outcome{Kind: domain.OutcomeAborted, AbortSource: domain.AbortConsumer}, false, true},
		{"far end abort", attempt, &domain.Outcome{Kind: domain.OutcomeAborted, AbortSource: domain.AbortFarEnd}, false, true},
		{"agent abort", attempt, &domain.Outcome{Kind: domain.OutcomeAborted, AbortSource: domain.AbortAgent}, false, true},
		{"empty abort", attempt, &domain.Outcome{Kind: domain.OutcomeAborted}, false, false},
		{"system abort", attempt, &domain.Outcome{Kind: domain.OutcomeAborted, AbortSource: domain.AbortSystem}, false, false},
		{"operator abort", attempt, &domain.Outcome{Kind: domain.OutcomeAborted, AbortSource: domain.AbortOperator}, false, false},
		{"runner shutdown abort", attempt, &domain.Outcome{Kind: domain.OutcomeAborted, AbortSource: domain.AbortRunnerShutdown}, false, false},
		{"kill switch abort", attempt, &domain.Outcome{Kind: domain.OutcomeAborted, AbortSource: domain.AbortKillSwitch}, false, false},
		{"connected other failure", attempt, &domain.Outcome{Kind: domain.OutcomeFailed, FailReason: "other"}, false, true},
		{"connected rejected failure", attempt, &domain.Outcome{Kind: domain.OutcomeFailed, FailReason: "rejected"}, false, true},
		{"connected ivr dead end", attempt, &domain.Outcome{Kind: domain.OutcomeFailed, FailReason: "ivr_dead_end"}, false, true},
		{"connected error failure", attempt, &domain.Outcome{Kind: domain.OutcomeFailed, FailReason: "error"}, false, false},
		{"connected timeout failure", attempt, &domain.Outcome{Kind: domain.OutcomeFailed, FailReason: "timeout"}, false, false},
		{"connected abandoned", attempt, &domain.Outcome{Kind: domain.OutcomeFailed, FailReason: "attempt_abandoned"}, false, false},
	}
	for _, tc := range cases {
		if got := ShouldConsumeCredit(tc.attempt, tc.outcome, tc.runnerErr); got != tc.want {
			t.Errorf("%s: consumed=%v want %v", tc.name, got, tc.want)
		}
	}
}

func testPractice(tz string) domain.Practice {
	return domain.Practice{Name: "Synthetic Practice", OpeningHours: domain.OpeningHours{
		Timezone: tz,
		Days: []domain.OpeningDay{
			{Day: 1, Ranges: []domain.OpeningRange{{Open: "09:00", Close: "12:00"}, {Open: "13:00", Close: "16:00"}}},
			{Day: 2, Ranges: []domain.OpeningRange{{Open: "09:00", Close: "12:00"}}},
		},
	}}
}

func TestNextAllowedIntersectsPracticeHoursAndPreferences(t *testing.T) {
	practice := testPractice("Europe/Vienna")
	loc, err := time.LoadLocation("Europe/Vienna")
	if err != nil {
		t.Fatal(err)
	}
	// Sunday morning: the earliest intersection is Monday 09:00 local.
	from := time.Date(2026, 1, 4, 10, 0, 0, 0, loc)
	brief := &domain.CallBrief{MarketTimezone: "Europe/Vienna",
		PreferredDays:        []string{"mon"},
		PreferredTimeWindows: []domain.TimeWindow{{Start: "10:00", End: "11:00"}},
	}
	next, ok := NextAllowed(from, practice, brief, 28)
	if !ok {
		t.Fatal("no allowed window")
	}
	localNext := next.In(loc)
	if localNext.Weekday() != time.Monday || localNext.Hour() != 10 || localNext.Minute() != 0 {
		t.Fatalf("next = %v, want Monday 10:00 local", localNext)
	}
	if !AllowedNow(next, practice, brief) {
		t.Fatal("returned instant is not allowed")
	}
	// Tuesday has practice hours but no matching preferred day.
	if AllowedNow(time.Date(2026, 1, 6, 10, 0, 0, 0, loc), practice, brief) {
		t.Fatal("preferred day was ignored")
	}
	// 12:30 is the practice's quiet/lunch gap; 13:30 is allowed for a matching window.
	gap := time.Date(2026, 1, 5, 12, 30, 0, 0, loc)
	if AllowedNow(gap, practice, &domain.CallBrief{MarketTimezone: "Europe/Vienna"}) {
		t.Fatal("opening-hours gap was treated as open")
	}
}

func TestNextAllowedHandlesDSTBoundary(t *testing.T) {
	// Europe/Vienna switches to summer time on 2026-03-29. The following Monday at
	// 09:00 is still a real local time and the result carries the +02:00 offset.
	practice := testPractice("Europe/Vienna")
	from := time.Date(2026, 3, 29, 0, 0, 0, 0, time.UTC)
	next, ok := NextAllowed(from, practice, &domain.CallBrief{MarketTimezone: "Europe/Vienna"}, 4)
	if !ok {
		t.Fatal("no allowed window after DST transition")
	}
	loc, err := time.LoadLocation("Europe/Vienna")
	if err != nil {
		t.Fatal(err)
	}
	localNext := next.In(loc)
	_, offset := localNext.Zone()
	if offset != 2*60*60 {
		t.Fatalf("offset = %d, want +7200 after DST", offset)
	}
	if localNext.Hour() != 9 {
		t.Fatalf("hour = %d, want 9 local", localNext.Hour())
	}
}

func TestAppointmentFromAttemptCopiesOnlyValidatedToolFacts(t *testing.T) {
	started := time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC)
	connected := started.Add(time.Minute)
	start := started.Add(24 * time.Hour)
	end := start.Add(30 * time.Minute)
	attempt := domain.CallAttempt{
		ID: "call-1", RequestID: "request-1", UserID: "user-1", CandidateID: "candidate-1",
		PracticeID: "practice-1", StartedAt: &started, ConnectedAt: &connected,
		DialPractice: domain.Practice{Name: "Synthetic Practice", OpeningHours: domain.OpeningHours{Timezone: "Europe/Vienna"}},
	}
	req := domain.CallRequest{ID: "request-1", UserID: "user-1"}
	out := domain.Outcome{Kind: domain.OutcomeBooked, BookedSlot: &domain.BookedSlot{
		DateTime: start, EndsAt: &end, Doctor: "Dr Synthetic", Practice: "synthetic practice", ConfirmationCode: " CODE-1 ",
	}}
	appointment, ok := appointmentFromAttempt(req, attempt, &out)
	if !ok || appointment == nil {
		t.Fatal("valid tool-confirmed booking was rejected")
	}
	if appointment.DoctorID != nil || appointment.DoctorName != "Dr Synthetic" ||
		!appointment.StartsAt.Equal(start) || !appointment.EndsAt.Equal(end) ||
		appointment.ConfirmationReference != "CODE-1" || appointment.Timezone != "Europe/Vienna" ||
		appointment.SourceCallID == nil || *appointment.SourceCallID != attempt.ID ||
		appointment.CandidateID == nil || *appointment.CandidateID != "candidate-1" {
		t.Fatalf("appointment = %+v", appointment)
	}
	badPractice := *out.BookedSlot
	badPractice.Practice = "Another Practice"
	if _, ok := appointmentFromAttempt(req, attempt, &domain.Outcome{Kind: domain.OutcomeBooked, BookedSlot: &badPractice}); ok {
		t.Fatal("practice mismatch was accepted")
	}
	badEndValue := start
	badEnd := *out.BookedSlot
	badEnd.EndsAt = &badEndValue
	if _, ok := appointmentFromAttempt(req, attempt, &domain.Outcome{Kind: domain.OutcomeBooked, BookedSlot: &badEnd}); ok {
		t.Fatal("end-before-start was accepted")
	}
	badTime := *out.BookedSlot
	badTime.DateTime = started.Add(-time.Hour)
	badEndValue = started.Add(-30 * time.Minute)
	badTime.EndsAt = &badEndValue
	if _, ok := appointmentFromAttempt(req, attempt, &domain.Outcome{Kind: domain.OutcomeBooked, BookedSlot: &badTime}); ok {
		t.Fatal("past booking start was accepted")
	}
	if _, ok := appointmentFromAttempt(req, attempt, &domain.Outcome{Kind: domain.OutcomeBooked}); ok {
		t.Fatal("missing slot was accepted")
	}
}

func TestAbortSourceFromTrustedCauses(t *testing.T) {
	cases := []struct {
		err  error
		want domain.AbortSource
	}{
		{domain.ErrAbortConsumer, domain.AbortConsumer},
		{domain.ErrAbortOperator, domain.AbortOperator},
		{domain.ErrAbortRunnerShutdown, domain.AbortRunnerShutdown},
		{domain.ErrAbortKillSwitch, domain.AbortKillSwitch},
		{context.Canceled, domain.AbortSystem},
		{nil, domain.AbortSystem},
	}
	for _, tc := range cases {
		if got := domain.AbortSourceFromCause(tc.err); got != tc.want {
			t.Errorf("AbortSourceFromCause(%v) = %q, want %q", tc.err, got, tc.want)
		}
	}
}
