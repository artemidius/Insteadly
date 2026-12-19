package local

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

type transcriptSeed struct {
	dir       string
	store     *Store
	user      domain.User
	request   domain.CallRequest
	call1     domain.CallID
	call2     domain.CallID
	candidate string
}

func seedTranscriptCallRequest(t *testing.T) transcriptSeed {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	store, err := New(dir)
	if err != nil {
		t.Fatalf("local.New: %v", err)
	}
	now := time.Date(2026, 12, 19, 9, 0, 0, 0, time.UTC)
	store.SetClock(func() time.Time { return now })
	user, _, err := store.UpsertFirebaseUser(ctx, domain.FirebaseUserInput{
		FirebaseUID: "transcript-uid", Email: "transcript@example.test", EmailVerified: true,
		PhoneNumber: "+99900000000", PhoneVerified: true, PhoneVerifiedAt: &now,
	})
	if err != nil {
		t.Fatalf("UpsertFirebaseUser: %v", err)
	}
	practiceID := domain.PracticeID("practice-1")
	card := domain.CallCard{
		ID: domain.NewCallCardID(), UserID: user.ID, MarketID: "at-vienna", Locale: "en",
		Status: domain.CallCardDraft, Revision: 1,
		Target:      domain.CallCardTarget{Mode: domain.TargetSpecificPractice, PracticeID: &practiceID, MaxCreditSpend: 1},
		Preferences: domain.CallCardPreferences{CallLanguage: "de"},
	}
	if _, err := store.CreateCallCard(ctx, card); err != nil {
		t.Fatalf("CreateCallCard: %v", err)
	}
	docs := []domain.LegalAcceptance{
		{DocumentID: "call-consent", Version: "fixture-call-consent-1"},
		{DocumentID: "health-data-consent", Version: "fixture-health-data-consent-1"},
		{DocumentID: "call-transcript-consent", Version: "fixture-call-transcript-consent-1"},
	}
	var candidateID string
	request, _, err := store.ConfirmCallCard(ctx, user.ID, card.ID, 1, docs, now, now, func(c domain.CallCard) (domain.CallRequest, error) {
		req := domain.CallRequest{
			ID: domain.NewCallRequestID(), UserID: user.ID, CardID: c.ID, MarketID: c.MarketID,
			Locale: c.Locale, Target: c.Target, CallLanguage: "de", Status: "confirmed",
			ConfirmedAt: now, CreatedAt: now, UpdatedAt: now,
		}
		candidateID = domain.NewCallRequestCandidateID()
		req.Candidates = []domain.CallRequestCandidate{{
			ID: candidateID, RequestID: req.ID, PracticeID: practiceID,
			PracticeSnapshot: domain.Practice{ID: practiceID, MarketID: c.MarketID, Name: "Synthetic Practice One"},
			Status:           "selected", Position: 1, CreatedAt: now,
		}}
		return req, nil
	})
	if err != nil {
		t.Fatalf("ConfirmCallCard: %v", err)
	}
	calls := store.CallStore()
	call1 := domain.NewCallID()
	if _, err := calls.CreateAttempt(ctx, domain.CallAttempt{
		ID: call1, RequestID: request.ID, UserID: user.ID, CandidateID: candidateID,
		PracticeID: practiceID, AttemptNumber: 1, Status: domain.AttemptPreparing,
	}); err != nil {
		t.Fatalf("CreateAttempt 1: %v", err)
	}
	if _, err := calls.UpdateAttempt(ctx, call1, func(a *domain.CallAttempt) error {
		a.Status = domain.AttemptCancelled
		return nil
	}); err != nil {
		t.Fatalf("cancel attempt 1: %v", err)
	}
	call2 := domain.NewCallID()
	if _, err := calls.CreateAttempt(ctx, domain.CallAttempt{
		ID: call2, RequestID: request.ID, UserID: user.ID, CandidateID: candidateID,
		PracticeID: practiceID, AttemptNumber: 2, Status: domain.AttemptPreparing,
	}); err != nil {
		t.Fatalf("CreateAttempt 2: %v", err)
	}
	return transcriptSeed{dir: dir, store: store, user: user, request: request, call1: call1, call2: call2, candidate: candidateID}
}

func appendSegment(t *testing.T, store *Store, seed transcriptSeed, call domain.CallID, text string, state domain.TranslationState, retention *time.Time, now time.Time) domain.TranscriptSegment {
	t.Helper()
	seg, err := store.TranscriptStore().AppendTranscriptSegment(context.Background(), ports.TranscriptAppend{
		RequestID: seed.request.ID, CallID: call, UserID: seed.user.ID,
		Speaker: domain.SpeakerAssistant, OriginalText: text, OriginalLanguage: "de",
		TargetLanguage: "en", TranslationState: state, OccurredAt: now,
		RetentionExpiresAt: retention, Now: now,
	})
	if err != nil {
		t.Fatalf("AppendTranscriptSegment: %v", err)
	}
	return seg
}

func TestLocalTranscriptSequenceOwnerRetentionAndRestart(t *testing.T) {
	ctx := context.Background()
	seed := seedTranscriptCallRequest(t)
	store := seed.store
	now := time.Date(2026, 12, 19, 9, 0, 0, 0, time.UTC)
	expires := now.Add(time.Hour)
	first := appendSegment(t, store, seed, seed.call1, "Guten Tag.", domain.TranslationUnavailable, &expires, now)
	second := appendSegment(t, store, seed, seed.call2, "Einen Termin bitte.", domain.TranslationUnavailable, &expires, now.Add(time.Second))
	third := appendSegment(t, store, seed, seed.call1, "Ich verbinde.", domain.TranslationUnavailable, &expires, now.Add(2*time.Second))
	if first.Seq != 1 || second.Seq != 2 || third.Seq != 3 {
		t.Fatalf("sequences = %d,%d,%d", first.Seq, second.Seq, third.Seq)
	}
	if second.CallID != seed.call2 || third.CallID != seed.call1 {
		t.Fatalf("call ids = %s %s", second.CallID, third.CallID)
	}
	list, err := store.TranscriptStore().ListTranscriptSegments(ctx, seed.user.ID, seed.request.ID, now)
	if err != nil || len(list) != 3 || list[0].Seq != 1 || list[2].Seq != 3 {
		t.Fatalf("list = %+v, %v", list, err)
	}
	// Cross-owner append and read are rejected; a legacy/unknown call is not a context.
	if _, err := store.TranscriptStore().AppendTranscriptSegment(ctx, ports.TranscriptAppend{
		RequestID: seed.request.ID, CallID: seed.call1, UserID: "other-user",
		Speaker: domain.SpeakerAssistant, OriginalText: "x", OriginalLanguage: "de",
		TargetLanguage: "en", TranslationState: domain.TranslationUnavailable, Now: now,
	}); !errors.Is(err, ports.ErrNotFound) {
		t.Errorf("cross-owner append err = %v", err)
	}
	if _, err := store.TranscriptStore().GetTranscriptRequest(ctx, "other-user", seed.request.ID); !errors.Is(err, ports.ErrNotFound) {
		t.Errorf("cross-owner request err = %v", err)
	}
	if _, err := store.TranscriptStore().GetTranscriptCallContext(ctx, "legacy-order-id"); !errors.Is(err, ports.ErrNotFound) {
		t.Errorf("legacy call context err = %v", err)
	}
	// Expired rows are hidden; other instants still see them.
	if expired, err := store.TranscriptStore().ListTranscriptSegments(ctx, seed.user.ID, seed.request.ID, now.Add(2*time.Hour)); err != nil || len(expired) != 0 {
		t.Fatalf("expired list = %+v, %v", expired, err)
	}
	if visible, err := store.TranscriptStore().ListTranscriptSegments(ctx, seed.user.ID, seed.request.ID, now.Add(30*time.Minute)); err != nil || len(visible) != 3 {
		t.Fatalf("unexpired list = %+v, %v", visible, err)
	}
	// A new store instance on the same directory reads the persisted state.
	reopened, err := New(seed.dir)
	if err != nil {
		t.Fatal(err)
	}
	reopenedList, err := reopened.TranscriptStore().ListTranscriptSegments(ctx, seed.user.ID, seed.request.ID, now)
	if err != nil || len(reopenedList) != 3 {
		t.Fatalf("reopened list = %+v, %v", reopenedList, err)
	}
	// The text-free incomplete marker is per call.
	if err := store.TranscriptStore().MarkTranscriptIncomplete(ctx, seed.call1, now); err != nil {
		t.Fatal(err)
	}
	calls, err := store.TranscriptStore().ListTranscriptCalls(ctx, seed.user.ID, seed.request.ID)
	if err != nil || len(calls) != 2 {
		t.Fatalf("calls = %+v, %v", calls, err)
	}
	flagged := 0
	for _, c := range calls {
		if c.TranscriptIncomplete {
			flagged++
			if c.CallID != seed.call1 {
				t.Errorf("incomplete flag on wrong call %s", c.CallID)
			}
		}
	}
	if flagged != 1 {
		t.Fatalf("incomplete flags = %d", flagged)
	}
}

func TestLocalTranscriptTranslationLeaseRetryAndConcurrency(t *testing.T) {
	ctx := context.Background()
	seed := seedTranscriptCallRequest(t)
	store := seed.store
	now := time.Date(2026, 12, 19, 9, 0, 0, 0, time.UTC)
	seg := appendSegment(t, store, seed, seed.call1, "Guten Tag.", domain.TranslationPending, nil, now)
	claimed, err := store.TranscriptStore().ClaimPendingTranslations(ctx, now, now.Add(time.Minute), "worker-a", 10)
	if err != nil || len(claimed) != 1 || claimed[0].TranslationAttempts != 1 {
		t.Fatalf("claim = %+v, %v", claimed, err)
	}
	// A second worker cannot take a leased row.
	if second, err := store.TranscriptStore().ClaimPendingTranslations(ctx, now, now.Add(time.Minute), "worker-b", 10); err != nil || len(second) != 0 {
		t.Fatalf("second claim = %+v, %v", second, err)
	}
	if _, err := store.TranscriptStore().CompleteTranslation(ctx, seg.ID, seed.user.ID, "worker-b", "Hello.", "en", now); !errors.Is(err, ports.ErrConflict) {
		t.Fatalf("wrong-lease complete err = %v", err)
	}
	ready, err := store.TranscriptStore().CompleteTranslation(ctx, seg.ID, seed.user.ID, "worker-a", "Hello.", "en", now)
	if err != nil {
		t.Fatalf("CompleteTranslation: %v", err)
	}
	if ready.TranslationState != domain.TranslationReady || ready.TranslatedText == nil || *ready.TranslatedText != "Hello." ||
		ready.TranslatedLanguage == nil || *ready.TranslatedLanguage != "en" || ready.TranslatedAt == nil ||
		ready.OriginalText != "Guten Tag." {
		t.Fatalf("ready segment = %+v", ready)
	}
	if _, err := store.TranscriptStore().CompleteTranslation(ctx, seg.ID, seed.user.ID, "worker-a", "x", "en", now); !errors.Is(err, ports.ErrConflict) {
		t.Fatalf("repeat complete err = %v", err)
	}

	// Failed attempt retries with a lease/backoff, then becomes failed at the bound.
	seg2 := appendSegment(t, store, seed, seed.call1, "Zweiter Satz.", domain.TranslationPending, nil, now)
	if _, err := store.TranscriptStore().ClaimPendingTranslations(ctx, now, now.Add(time.Minute), "worker-a", 10); err != nil {
		t.Fatal(err)
	}
	retry, err := store.TranscriptStore().FailTranslation(ctx, seg2.ID, seed.user.ID, "worker-a", now, 2, time.Minute)
	if err != nil {
		t.Fatalf("first FailTranslation: %v", err)
	}
	if retry.TranslationState != domain.TranslationPending || retry.TranslationLeaseUntil == nil ||
		!retry.TranslationLeaseUntil.Equal(now.Add(time.Minute)) {
		t.Fatalf("retry segment = %+v", retry)
	}
	if none, err := store.TranscriptStore().ClaimPendingTranslations(ctx, now, now.Add(time.Minute), "worker-b", 10); err != nil || len(none) != 0 {
		t.Fatalf("claim inside backoff = %+v, %v", none, err)
	}
	later := now.Add(2 * time.Minute)
	if claimed2, err := store.TranscriptStore().ClaimPendingTranslations(ctx, later, later.Add(time.Minute), "worker-b", 10); err != nil || len(claimed2) != 1 {
		t.Fatalf("claim after backoff = %+v, %v", claimed2, err)
	}
	failed, err := store.TranscriptStore().FailTranslation(ctx, seg2.ID, seed.user.ID, "worker-b", later, 2, time.Minute)
	if err != nil {
		t.Fatalf("second FailTranslation: %v", err)
	}
	if failed.TranslationState != domain.TranslationFailed || failed.TranslatedText != nil {
		t.Fatalf("failed segment = %+v", failed)
	}

	// Concurrent claims never hand the same pending row to two workers.
	var wg sync.WaitGroup
	for i := 0; i < 5; i++ {
		appendSegment(t, store, seed, seed.call1, "Satz.", domain.TranslationPending, nil, later)
	}
	seen := map[string]int{}
	var mu sync.Mutex
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			claimed, err := store.TranscriptStore().ClaimPendingTranslations(ctx, later, later.Add(time.Minute), "worker-"+string(rune('a'+i)), 1)
			if err != nil {
				t.Errorf("concurrent claim: %v", err)
				return
			}
			mu.Lock()
			for _, c := range claimed {
				seen[c.ID]++
			}
			mu.Unlock()
		}(i)
	}
	wg.Wait()
	if len(seen) != 5 {
		t.Fatalf("concurrently claimed %d distinct rows, want 5", len(seen))
	}
	for id, n := range seen {
		if n != 1 {
			t.Errorf("row %s claimed %d times", id, n)
		}
	}
}
