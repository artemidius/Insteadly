package transcript

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/metrics"
	"github.com/artemidius/insteadly/internal/core/ports"
)

// --- in-memory store implementing the transcript port for service tests -------------

type memStore struct {
	mu        sync.Mutex
	requests  map[domain.CallRequestID]domain.CallRequest
	attempts  map[domain.CallID]domain.CallAttempt
	segments  map[string]domain.TranscriptSegment
	appendErr error
}

func newMemStore(reqs []domain.CallRequest, attempts []domain.CallAttempt) *memStore {
	m := &memStore{requests: map[domain.CallRequestID]domain.CallRequest{},
		attempts: map[domain.CallID]domain.CallAttempt{}, segments: map[string]domain.TranscriptSegment{}}
	for _, r := range reqs {
		m.requests[r.ID] = r
	}
	for _, a := range attempts {
		m.attempts[a.ID] = a
	}
	return m
}

func (m *memStore) AppendTranscriptSegment(ctx context.Context, in ports.TranscriptAppend) (domain.TranscriptSegment, error) {
	if err := ctx.Err(); err != nil {
		return domain.TranscriptSegment{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.appendErr != nil {
		return domain.TranscriptSegment{}, m.appendErr
	}
	req, ok := m.requests[in.RequestID]
	if !ok || req.UserID != in.UserID {
		return domain.TranscriptSegment{}, ports.ErrNotFound
	}
	attempt, ok := m.attempts[in.CallID]
	if !ok || attempt.RequestID != in.RequestID || attempt.UserID != in.UserID {
		return domain.TranscriptSegment{}, ports.ErrNotFound
	}
	var last int64
	for _, seg := range m.segments {
		if seg.RequestID == in.RequestID && seg.Seq > last {
			last = seg.Seq
		}
	}
	seg := domain.TranscriptSegment{
		ID: domain.NewTranscriptSegmentID(), RequestID: in.RequestID, CallID: in.CallID,
		UserID: in.UserID, Seq: last + 1, Speaker: in.Speaker, OriginalText: in.OriginalText,
		OriginalLanguage: in.OriginalLanguage, TargetLanguage: in.TargetLanguage,
		TranslationState: in.TranslationState, OccurredAt: in.OccurredAt,
		RetentionExpiresAt: in.RetentionExpiresAt, CreatedAt: in.Now,
	}
	m.segments[seg.ID] = seg
	return seg, nil
}

func (m *memStore) ListTranscriptSegments(ctx context.Context, userID domain.UserID, requestID domain.CallRequestID, now time.Time) ([]domain.TranscriptSegment, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]domain.TranscriptSegment, 0)
	for _, seg := range m.segments {
		if seg.UserID != userID || seg.RequestID != requestID {
			continue
		}
		if seg.RetentionExpiresAt != nil && !seg.RetentionExpiresAt.After(now) {
			continue
		}
		out = append(out, seg)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Seq < out[j].Seq })
	return out, nil
}

func (m *memStore) GetTranscriptCallContext(ctx context.Context, callID domain.CallID) (ports.TranscriptCallContext, error) {
	if err := ctx.Err(); err != nil {
		return ports.TranscriptCallContext{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	attempt, ok := m.attempts[callID]
	if !ok {
		return ports.TranscriptCallContext{}, ports.ErrNotFound
	}
	req, ok := m.requests[attempt.RequestID]
	if !ok || req.UserID != attempt.UserID {
		return ports.TranscriptCallContext{}, ports.ErrNotFound
	}
	return ports.TranscriptCallContext{Attempt: attempt, Request: req}, nil
}

func (m *memStore) GetTranscriptRequest(ctx context.Context, userID domain.UserID, requestID domain.CallRequestID) (domain.CallRequest, error) {
	if err := ctx.Err(); err != nil {
		return domain.CallRequest{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	req, ok := m.requests[requestID]
	if !ok || req.UserID != userID {
		return domain.CallRequest{}, ports.ErrNotFound
	}
	return req, nil
}

func (m *memStore) ListTranscriptCalls(ctx context.Context, userID domain.UserID, requestID domain.CallRequestID) ([]ports.TranscriptCall, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]ports.TranscriptCall, 0)
	for _, a := range m.attempts {
		if a.UserID != userID || a.RequestID != requestID {
			continue
		}
		out = append(out, ports.TranscriptCall{CallID: a.ID, CandidateID: a.CandidateID, Status: a.Status,
			StartedAt: a.StartedAt, FinishedAt: a.FinishedAt, TranscriptIncomplete: a.TranscriptIncomplete})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CallID < out[j].CallID })
	return out, nil
}

func (m *memStore) ClaimPendingTranslations(ctx context.Context, now, leaseUntil time.Time, owner string, limit int) ([]domain.TranscriptSegment, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	var pending []domain.TranscriptSegment
	for _, seg := range m.segments {
		if seg.TranslationState != domain.TranslationPending {
			continue
		}
		if seg.TranslationLeaseUntil != nil && seg.TranslationLeaseUntil.After(now) {
			continue
		}
		pending = append(pending, seg)
	}
	sort.Slice(pending, func(i, j int) bool { return pending[i].Seq < pending[j].Seq })
	if limit > 0 && len(pending) > limit {
		pending = pending[:limit]
	}
	for i := range pending {
		seg := pending[i]
		seg.TranslationAttempts++
		seg.TranslationLeaseOwner = owner
		until := leaseUntil
		seg.TranslationLeaseUntil = &until
		m.segments[seg.ID] = seg
		pending[i] = seg
	}
	return pending, nil
}

func (m *memStore) CompleteTranslation(ctx context.Context, segmentID string, userID domain.UserID, leaseOwner string,
	translatedText, translatedLanguage string, now time.Time) (domain.TranscriptSegment, error) {
	if err := ctx.Err(); err != nil {
		return domain.TranscriptSegment{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	seg, ok := m.segments[segmentID]
	if !ok || seg.UserID != userID {
		return domain.TranscriptSegment{}, ports.ErrNotFound
	}
	if seg.TranslationState != domain.TranslationPending || seg.TranslationLeaseOwner != leaseOwner {
		return domain.TranscriptSegment{}, ports.ErrConflict
	}
	seg.TranslationState = domain.TranslationReady
	seg.TranslatedText = &translatedText
	seg.TranslatedLanguage = &translatedLanguage
	at := now
	seg.TranslatedAt = &at
	seg.TranslationLeaseOwner = ""
	seg.TranslationLeaseUntil = nil
	m.segments[segmentID] = seg
	return seg, nil
}

func (m *memStore) FailTranslation(ctx context.Context, segmentID string, userID domain.UserID, leaseOwner string,
	now time.Time, maxAttempts int, backoff time.Duration) (domain.TranscriptSegment, error) {
	if err := ctx.Err(); err != nil {
		return domain.TranscriptSegment{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	seg, ok := m.segments[segmentID]
	if !ok || seg.UserID != userID {
		return domain.TranscriptSegment{}, ports.ErrNotFound
	}
	if seg.TranslationState != domain.TranslationPending || seg.TranslationLeaseOwner != leaseOwner {
		return domain.TranscriptSegment{}, ports.ErrConflict
	}
	seg.TranslationLeaseOwner = ""
	seg.TranslationLeaseUntil = nil
	if seg.TranslationAttempts >= maxAttempts {
		seg.TranslationState = domain.TranslationFailed
		seg.TranslatedText = nil
		seg.TranslatedLanguage = nil
	} else {
		seg.TranslationState = domain.TranslationPending
		if backoff > 0 {
			until := now.Add(backoff)
			seg.TranslationLeaseUntil = &until
		}
	}
	m.segments[segmentID] = seg
	return seg, nil
}

func (m *memStore) MarkTranscriptIncomplete(ctx context.Context, callID domain.CallID, now time.Time) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	a, ok := m.attempts[callID]
	if !ok {
		return ports.ErrNotFound
	}
	a.TranscriptIncomplete = true
	m.attempts[callID] = a
	return nil
}

func (m *memStore) segmentCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.segments)
}

func (m *memStore) segmentsFor(requestID domain.CallRequestID) []domain.TranscriptSegment {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]domain.TranscriptSegment, 0)
	for _, seg := range m.segments {
		if seg.RequestID == requestID {
			out = append(out, seg)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Seq < out[j].Seq })
	return out
}

// blockingAppendStore blocks the writer after the original segment is durably appended
// but before persist can publish it. The worker is started while the writer is blocked,
// so the test can prove the original publication gate prevents a translation event from
// overtaking the segment event.
type blockingAppendStore struct {
	*memStore
	entered chan struct{}
	release chan struct{}
	once    sync.Once
}

func (b *blockingAppendStore) AppendTranscriptSegment(ctx context.Context, in ports.TranscriptAppend) (domain.TranscriptSegment, error) {
	seg, err := b.memStore.AppendTranscriptSegment(ctx, in)
	if err == nil {
		b.once.Do(func() {
			close(b.entered)
			<-b.release
		})
	}
	return seg, err
}

// --- fakes -------------------------------------------------------------------------

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

type consentSource struct{ docs []domain.LegalDocumentVersion }

func (c consentSource) RequiredCallConsentDocuments(context.Context, string) ([]domain.LegalDocumentVersion, error) {
	return append([]domain.LegalDocumentVersion(nil), c.docs...), nil
}

var testDocs = []domain.LegalDocumentVersion{
	{ID: "call-consent", Version: "fixture-call-consent-1"},
	{ID: "health-data-consent", Version: "fixture-health-data-consent-1"},
	{ID: "call-transcript-consent", Version: "fixture-call-transcript-consent-1"},
}

func consentedRequest(id domain.CallRequestID, user domain.UserID, locale, lang string) domain.CallRequest {
	req := domain.CallRequest{
		ID: id, UserID: user, MarketID: "at-vienna", Locale: locale, CallLanguage: lang,
		Status: domain.RequestScheduled, ConfirmedAt: time.Unix(10, 0).UTC(),
	}
	for _, d := range testDocs {
		req.Consents = append(req.Consents, domain.LegalAcceptance{DocumentID: d.ID, Version: d.Version})
	}
	req.Consents = append(req.Consents, domain.LegalAcceptance{
		DocumentID: domain.AuthorizationConsentDocumentID, Version: "attested",
	})
	return req
}

func removeConsent(consents []domain.LegalAcceptance, documentID string) []domain.LegalAcceptance {
	out := make([]domain.LegalAcceptance, 0, len(consents))
	for _, consent := range consents {
		if consent.DocumentID != documentID {
			out = append(out, consent)
		}
	}
	return out
}

func callFor(id domain.CallID, req domain.CallRequest, number int) domain.CallAttempt {
	return domain.CallAttempt{
		ID: id, RequestID: req.ID, UserID: req.UserID, CandidateID: "candidate",
		AttemptNumber: number, Status: domain.AttemptInCall,
	}
}

type funcTranslator struct {
	mu    sync.Mutex
	calls []ports.TranslateInput
	fn    func(ports.TranslateInput) (ports.TranslateResult, error)
}

func (f *funcTranslator) Translate(ctx context.Context, in ports.TranslateInput) (ports.TranslateResult, error) {
	if err := ctx.Err(); err != nil {
		return ports.TranslateResult{}, err
	}
	f.mu.Lock()
	f.calls = append(f.calls, in)
	fn := f.fn
	f.mu.Unlock()
	return fn(in)
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timeout waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

type testClock struct {
	mu  sync.Mutex
	now time.Time
}

func newTestClock(now time.Time) *testClock { return &testClock{now: now} }

func (c *testClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *testClock) Set(now time.Time) {
	c.mu.Lock()
	c.now = now
	c.mu.Unlock()
}

func newService(store *memStore, clock *testClock, tr ports.Translator, opts ...func(*Config)) *Service {
	svc := &Service{
		Store: store, Consent: consentSource{docs: testDocs}, Translator: tr,
		Clock: clock.Now,
		Config: Config{Enabled: true, Retention: time.Hour, QueueDepth: 16,
			PollInterval: time.Hour, TranslationBackoff: time.Second, MaxTranslationAttempts: 3},
	}
	for _, opt := range opts {
		opt(&svc.Config)
	}
	return svc
}

// --- tests -------------------------------------------------------------------------

func TestCaptureWritesOwnerSequencedSegmentsAcrossAttempts(t *testing.T) {
	now := time.Date(2026, 12, 19, 9, 0, 0, 0, time.UTC)
	clock := newTestClock(now)
	owner := domain.UserID("owner")
	req := consentedRequest("request-1", owner, "en", "de")
	call1 := callFor("call-1", req, 1)
	call2 := callFor("call-2", req, 2)
	store := newMemStore([]domain.CallRequest{req}, []domain.CallAttempt{call1, call2})
	svc := newService(store, clock, nil)
	ctx := context.Background()
	svc.Start(ctx)
	defer func() { _ = svc.Close(ctx) }()

	events, unsubscribe, err := svc.Subscribe(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer unsubscribe()

	svc.EmitTranscript(ports.TranscriptUtterance{CallID: call1.ID, Speaker: domain.SpeakerAssistant, Text: "Guten Tag.", At: now})
	svc.EmitTranscript(ports.TranscriptUtterance{CallID: call2.ID, Speaker: domain.SpeakerPractice, Text: "Einen Termin bitte.", At: now.Add(time.Second)})
	svc.EmitTranscript(ports.TranscriptUtterance{CallID: call1.ID, Speaker: domain.SpeakerAssistant, Text: "Ich verbinde.", At: now.Add(2 * time.Second)})

	waitFor(t, "three segments", func() bool { return store.segmentCount() == 3 })
	segments := store.segmentsFor(req.ID)
	if len(segments) != 3 {
		t.Fatalf("segments = %d", len(segments))
	}
	for i, seg := range segments {
		if seg.Seq != int64(i+1) {
			t.Errorf("segment %d seq = %d", i, seg.Seq)
		}
		if seg.UserID != owner || seg.RequestID != req.ID {
			t.Errorf("segment scope = %+v", seg)
		}
		if seg.OriginalLanguage != "de" || seg.TargetLanguage != "en" {
			t.Errorf("languages = %s -> %s", seg.OriginalLanguage, seg.TargetLanguage)
		}
		if seg.TranslationState != domain.TranslationUnavailable {
			t.Errorf("state = %s, want unavailable without a translator", seg.TranslationState)
		}
		if seg.RetentionExpiresAt == nil || !seg.RetentionExpiresAt.Equal(now.Add(time.Hour)) {
			t.Errorf("retention = %v", seg.RetentionExpiresAt)
		}
	}
	if segments[0].Speaker != domain.SpeakerAssistant || segments[1].Speaker != domain.SpeakerPractice {
		t.Errorf("speakers = %s %s", segments[0].Speaker, segments[1].Speaker)
	}
	if segments[1].CallID != call2.ID || segments[0].CallID != call1.ID {
		t.Errorf("call ids = %s %s", segments[0].CallID, segments[1].CallID)
	}

	seenSegments := 0
	for seenSegments < 3 {
		select {
		case ev := <-events:
			if ev.Kind == EventSegment && ev.RequestID == req.ID {
				seenSegments++
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("timed out waiting for segment events (got %d)", seenSegments)
		}
	}

	snapshot, err := svc.Read(ctx, owner, req.ID)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if len(snapshot.Segments) != 3 || snapshot.NextSeq != 3 {
		t.Errorf("snapshot = %+v", snapshot)
	}
	if _, err := svc.Read(ctx, "other-user", req.ID); !errors.Is(err, ports.ErrNotFound) {
		t.Errorf("cross-user Read err = %v", err)
	}
}

func TestFeatureConsentAndLanguageGates(t *testing.T) {
	now := time.Date(2026, 12, 19, 9, 0, 0, 0, time.UTC)
	clock := newTestClock(now)
	owner := domain.UserID("owner")

	// Missing health-data consent: the sink drops capture and reads are 403-equivalent.
	req := consentedRequest("request-no-consent", owner, "en", "de")
	req.Consents = removeConsent(req.Consents, "health-data-consent")
	call := callFor("call-no-consent", req, 1)
	store := newMemStore([]domain.CallRequest{req}, []domain.CallAttempt{call})
	svc := newService(store, clock, nil)
	ctx := context.Background()
	svc.Start(ctx)
	svc.EmitTranscript(ports.TranscriptUtterance{CallID: call.ID, Speaker: domain.SpeakerAssistant, Text: "secret"})
	time.Sleep(100 * time.Millisecond)
	if store.segmentCount() != 0 {
		t.Fatalf("unconsented capture wrote %d segments", store.segmentCount())
	}
	if _, err := svc.Read(ctx, owner, req.ID); !errors.Is(err, ErrNotConsented) {
		t.Fatalf("unconsented Read err = %v", err)
	}
	_ = svc.Close(ctx)

	// Disabled feature: no capture and reads report unavailable.
	req2 := consentedRequest("request-disabled", owner, "en", "de")
	call2 := callFor("call-disabled", req2, 1)
	store2 := newMemStore([]domain.CallRequest{req2}, []domain.CallAttempt{call2})
	disabled := newService(store2, clock, nil, func(c *Config) { c.Enabled = false })
	disabled.EmitTranscript(ports.TranscriptUtterance{CallID: call2.ID, Speaker: domain.SpeakerAssistant, Text: "secret"})
	if store2.segmentCount() != 0 {
		t.Fatalf("disabled capture wrote segments")
	}
	if _, err := disabled.Read(ctx, owner, req2.ID); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("disabled Read err = %v", err)
	}
	if _, _, err := disabled.Subscribe(ctx); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("disabled Subscribe err = %v", err)
	}

	// Same primary language is not_needed even with a translator configured.
	req3 := consentedRequest("request-same", owner, "de-AT", "de")
	call3 := callFor("call-same", req3, 1)
	store3 := newMemStore([]domain.CallRequest{req3}, []domain.CallAttempt{call3})
	tr := &funcTranslator{fn: func(ports.TranslateInput) (ports.TranslateResult, error) {
		return ports.TranslateResult{Text: "must not be called"}, nil
	}}
	same := newService(store3, clock, tr)
	same.Start(ctx)
	defer func() { _ = same.Close(ctx) }()
	same.EmitTranscript(ports.TranscriptUtterance{CallID: call3.ID, Speaker: domain.SpeakerAssistant, Text: "Guten Tag."})
	waitFor(t, "same-language segment", func() bool { return store3.segmentCount() == 1 })
	seg := store3.segmentsFor(req3.ID)[0]
	if seg.TranslationState != domain.TranslationNotNeeded {
		t.Errorf("same language state = %s", seg.TranslationState)
	}
	if _, err := same.RunTranslationOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if len(tr.calls) != 0 {
		t.Errorf("translator called %d times for same-language segment", len(tr.calls))
	}
}

func TestTranslationWorkerPendingReadyFailedRetryAndLease(t *testing.T) {
	now := time.Date(2026, 12, 19, 9, 0, 0, 0, time.UTC)
	clock := newTestClock(now)
	owner := domain.UserID("owner")
	ctx := context.Background()
	req := consentedRequest("request-worker", owner, "en", "de")
	req.Consents = append([]domain.LegalAcceptance(nil), req.Consents...)
	call := callFor("call-worker", req, 1)

	// Success: deterministic translation, correct language pair and only utterance data.
	store := newMemStore([]domain.CallRequest{req}, []domain.CallAttempt{call})
	tr := &funcTranslator{fn: func(in ports.TranslateInput) (ports.TranslateResult, error) {
		return ports.TranslateResult{Text: "Hello."}, nil
	}}
	svc := newService(store, clock, tr)
	svc.Start(ctx)
	svc.EmitTranscript(ports.TranscriptUtterance{CallID: call.ID, Speaker: domain.SpeakerAssistant, Text: "Guten Tag."})
	waitFor(t, "pending segment", func() bool { return store.segmentCount() == 1 })
	seg := store.segmentsFor(req.ID)[0]
	if seg.TranslationState != domain.TranslationPending {
		t.Fatalf("state before worker = %s", seg.TranslationState)
	}
	if n, err := svc.RunTranslationOnce(ctx); err != nil || n != 1 {
		t.Fatalf("RunTranslationOnce = %d, %v", n, err)
	}
	seg = store.segmentsFor(req.ID)[0]
	if seg.TranslationState != domain.TranslationReady || seg.TranslatedText == nil ||
		*seg.TranslatedText != "Hello." || seg.TranslatedLanguage == nil || *seg.TranslatedLanguage != "en" ||
		seg.TranslatedAt == nil || seg.OriginalText != "Guten Tag." {
		t.Fatalf("ready segment = %+v", seg)
	}
	if len(tr.calls) != 1 || tr.calls[0] != (ports.TranslateInput{Text: "Guten Tag.", SourceLanguage: "de", TargetLanguage: "en"}) {
		t.Fatalf("translator input = %+v", tr.calls)
	}
	_ = svc.Close(ctx)

	// Failure: bounded attempts then failed, with translation-state events only.
	reqFail := consentedRequest("request-fail", owner, "en", "de")
	callFail := callFor("call-fail", reqFail, 1)
	storeFail := newMemStore([]domain.CallRequest{reqFail}, []domain.CallAttempt{callFail})
	failing := &funcTranslator{fn: func(ports.TranslateInput) (ports.TranslateResult, error) {
		return ports.TranslateResult{}, errors.New("provider body must never be logged")
	}}
	svcFail := newService(storeFail, clock, failing, func(c *Config) {
		c.MaxTranslationAttempts = 2
		c.TranslationBackoff = time.Second
	})
	svcFail.Start(ctx)
	svcFail.EmitTranscript(ports.TranscriptUtterance{CallID: callFail.ID, Speaker: domain.SpeakerAssistant, Text: "Guten Tag."})
	waitFor(t, "failing pending", func() bool { return storeFail.segmentCount() == 1 })
	if n, err := svcFail.RunTranslationOnce(ctx); err != nil || n != 1 {
		t.Fatalf("first translation run = %d, %v", n, err)
	}
	seg = storeFail.segmentsFor(reqFail.ID)[0]
	if seg.TranslationState != domain.TranslationPending || seg.TranslationAttempts != 1 {
		t.Fatalf("after first failure = state %s attempts %d", seg.TranslationState, seg.TranslationAttempts)
	}
	// Lease/backoff prevents a second claim before the clock advances.
	if n, err := svcFail.RunTranslationOnce(ctx); err != nil || n != 0 {
		t.Fatalf("translation run inside backoff = %d, %v", n, err)
	}
	now = now.Add(2 * time.Second)
	clock.Set(now)
	if n, err := svcFail.RunTranslationOnce(ctx); err != nil || n != 1 {
		t.Fatalf("second translation run = %d, %v", n, err)
	}
	seg = storeFail.segmentsFor(reqFail.ID)[0]
	if seg.TranslationState != domain.TranslationFailed || seg.TranslatedText != nil {
		t.Fatalf("after retries = state %s text %v", seg.TranslationState, seg.TranslatedText)
	}
	_ = svcFail.Close(ctx)

	// A crashed worker's lease blocks another worker until it expires.
	reqLease := consentedRequest("request-lease", owner, "en", "de")
	callLease := callFor("call-lease", reqLease, 1)
	storeLease := newMemStore([]domain.CallRequest{reqLease}, []domain.CallAttempt{callLease})
	trLease := &funcTranslator{fn: func(ports.TranslateInput) (ports.TranslateResult, error) {
		return ports.TranslateResult{Text: "Hello."}, nil
	}}
	svcLease := newService(storeLease, clock, trLease)
	svcLease.Start(ctx)
	svcLease.EmitTranscript(ports.TranscriptUtterance{CallID: callLease.ID, Speaker: domain.SpeakerPractice, Text: "Guten Tag."})
	waitFor(t, "lease pending", func() bool { return storeLease.segmentCount() == 1 })
	// Another worker claimed it and crashed while still holding a future lease.
	if _, err := storeLease.ClaimPendingTranslations(ctx, now, now.Add(time.Minute), "dead-worker", 1); err != nil {
		t.Fatal(err)
	}
	if n, err := svcLease.RunTranslationOnce(ctx); err != nil || n != 0 {
		t.Fatalf("live worker took a leased row: %d, %v", n, err)
	}
	now = now.Add(2 * time.Minute)
	clock.Set(now)
	if n, err := svcLease.RunTranslationOnce(ctx); err != nil || n != 1 {
		t.Fatalf("expired lease claim = %d, %v", n, err)
	}
	if seg := storeLease.segmentsFor(reqLease.ID)[0]; seg.TranslationState != domain.TranslationReady {
		t.Fatalf("lease recovery state = %s", seg.TranslationState)
	}
	_ = svcLease.Close(ctx)
}

func TestRetentionReadFilterAndOverflowMarker(t *testing.T) {
	now := time.Date(2026, 12, 19, 9, 0, 0, 0, time.UTC)
	clock := newTestClock(now)
	owner := domain.UserID("owner")
	ctx := context.Background()
	req := consentedRequest("request-retention", owner, "en", "de")
	call := callFor("call-retention", req, 1)
	store := newMemStore([]domain.CallRequest{req}, []domain.CallAttempt{call})
	svc := newService(store, clock, nil, func(c *Config) { c.Retention = time.Minute })
	svc.Start(ctx)
	svc.EmitTranscript(ports.TranscriptUtterance{CallID: call.ID, Speaker: domain.SpeakerAssistant, Text: "Guten Tag."})
	waitFor(t, "retained segment", func() bool { return store.segmentCount() == 1 })
	snapshot, err := svc.Read(ctx, owner, req.ID)
	if err != nil || len(snapshot.Segments) != 1 {
		t.Fatalf("before expiry = %d segments, %v", len(snapshot.Segments), err)
	}
	now = now.Add(2 * time.Minute)
	clock.Set(now)
	snapshot, err = svc.Read(ctx, owner, req.ID)
	if err != nil || len(snapshot.Segments) != 0 {
		t.Fatalf("after expiry = %d segments, %v", len(snapshot.Segments), err)
	}
	_ = svc.Close(ctx)

	// Overflow: a full bounded queue records only the text-free incomplete marker.
	reqOverflow := consentedRequest("request-overflow", owner, "en", "de")
	callOverflow := callFor("call-overflow", reqOverflow, 1)
	storeOverflow := newMemStore([]domain.CallRequest{reqOverflow}, []domain.CallAttempt{callOverflow})
	overflow := newService(storeOverflow, clock, nil, func(c *Config) { c.QueueDepth = 1 })
	overflow.EmitTranscript(ports.TranscriptUtterance{CallID: callOverflow.ID, Speaker: domain.SpeakerAssistant, Text: "first"})
	overflow.EmitTranscript(ports.TranscriptUtterance{CallID: callOverflow.ID, Speaker: domain.SpeakerPractice, Text: "second"})
	if storeOverflow.segmentCount() != 0 {
		t.Fatal("queue writer ran before Start")
	}
	overflow.Start(ctx)
	waitFor(t, "overflow marker", func() bool {
		storeOverflow.mu.Lock()
		defer storeOverflow.mu.Unlock()
		return storeOverflow.attempts[callOverflow.ID].TranscriptIncomplete
	})
	_ = overflow.Close(ctx)
	if got := storeOverflow.segmentsFor(reqOverflow.ID); len(got) < 1 || len(got) > 2 {
		t.Fatalf("overflow persisted %d segments", len(got))
	}
	snap, err := overflow.Read(ctx, owner, reqOverflow.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Calls) != 1 || !snap.Calls[0].TranscriptIncomplete {
		t.Fatalf("calls projection = %+v", snap.Calls)
	}
}

func TestOriginalPublicationGatePreventsTranslationEventOvertakingSegment(t *testing.T) {
	now := time.Date(2026, 12, 19, 9, 0, 0, 0, time.UTC)
	clock := newTestClock(now)
	owner := domain.UserID("owner")
	req := consentedRequest("request-order", owner, "en", "de")
	call := callFor("call-order", req, 1)
	inner := newMemStore([]domain.CallRequest{req}, []domain.CallAttempt{call})
	store := &blockingAppendStore{memStore: inner, entered: make(chan struct{}), release: make(chan struct{})}
	translatedDone := make(chan struct{})
	translator := &funcTranslator{fn: func(ports.TranslateInput) (ports.TranslateResult, error) {
		close(translatedDone)
		return ports.TranslateResult{Text: "Hello."}, nil
	}}
	svc := newService(inner, clock, translator)
	svc.Store = store
	ctx := context.Background()
	events, unsubscribe, err := svc.Subscribe(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer unsubscribe()
	svc.Start(ctx)
	defer func() { _ = svc.Close(ctx) }()

	svc.EmitTranscript(ports.TranscriptUtterance{
		CallID: call.ID, Speaker: domain.SpeakerAssistant, Text: "Guten Tag.", At: now,
	})
	select {
	case <-store.entered:
	case <-time.After(2 * time.Second):
		t.Fatal("writer did not reach the blocked append")
	}

	workerDone := make(chan struct{})
	go func() {
		_, _ = svc.RunTranslationOnce(ctx)
		close(workerDone)
	}()
	select {
	case <-translatedDone:
	case <-time.After(2 * time.Second):
		t.Fatal("worker did not translate")
	}
	// Give the old (ungated) behavior time to complete and publish while the writer is
	// still blocked. The gated implementation must wait for the original publication.
	select {
	case <-workerDone:
	case <-time.After(150 * time.Millisecond):
	}
	close(store.release)

	next := func() Event {
		t.Helper()
		select {
		case ev := <-events:
			return ev
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for a transcript event")
			return Event{}
		}
	}
	first := next()
	if first.Kind != EventSegment || first.Segment.Seq != 1 || first.Segment.TranslationState != domain.TranslationPending {
		t.Fatalf("first event = %+v, want the original pending segment", first)
	}
	second := next()
	if second.Kind != EventTranslation || second.Translation.SegmentID != first.Segment.ID ||
		second.Translation.TranslationState != domain.TranslationReady ||
		second.Translation.TranslatedText == nil || *second.Translation.TranslatedText != "Hello." {
		t.Fatalf("second event = %+v, want the ready translation", second)
	}
	select {
	case <-workerDone:
	case <-time.After(2 * time.Second):
		t.Fatal("worker did not finish")
	}
	snapshot, err := svc.Read(ctx, owner, req.ID)
	if err != nil || len(snapshot.Segments) != 1 || snapshot.Segments[0].TranslationState != domain.TranslationReady {
		t.Fatalf("final snapshot = %+v, %v", snapshot, err)
	}
}

func TestLogsAndErrorsNeverContainTranscriptText(t *testing.T) {
	now := time.Date(2026, 12, 19, 9, 0, 0, 0, time.UTC)
	clock := newTestClock(now)
	owner := domain.UserID("owner")
	ctx := context.Background()
	secret := "Synthetic vertraulicher Befund 4711"
	req := consentedRequest("request-log", owner, "en", "de")
	call := callFor("call-log", req, 1)

	// A failing append logs only safe identifiers/counts, never the utterance.
	store := newMemStore([]domain.CallRequest{req}, []domain.CallAttempt{call})
	store.appendErr = errors.New("storage unavailable")
	var appendLogs syncBuffer
	appendSvc := newService(store, clock, nil)
	appendSvc.Log = slog.New(slog.NewTextHandler(&appendLogs, nil))
	appendSvc.Start(ctx)
	appendSvc.EmitTranscript(ports.TranscriptUtterance{CallID: call.ID, Speaker: domain.SpeakerAssistant, Text: secret})
	waitFor(t, "append failure log", func() bool { return strings.Contains(appendLogs.String(), "append failed") })
	_ = appendSvc.Close(ctx)
	if strings.Contains(appendLogs.String(), secret) {
		t.Fatalf("structured logs leaked transcript text: %s", appendLogs.String())
	}

	// A provider failure logs only the segment id, never the utterance or provider body.
	workingStore := newMemStore([]domain.CallRequest{req}, []domain.CallAttempt{call})
	var translationLogs syncBuffer
	failing := &funcTranslator{fn: func(ports.TranslateInput) (ports.TranslateResult, error) {
		return ports.TranslateResult{}, errors.New(secret)
	}}
	translationSvc := newService(workingStore, clock, failing, func(c *Config) { c.MaxTranslationAttempts = 1 })
	translationSvc.Log = slog.New(slog.NewTextHandler(&translationLogs, nil))
	translationSvc.Start(ctx)
	translationSvc.EmitTranscript(ports.TranscriptUtterance{CallID: call.ID, Speaker: domain.SpeakerPractice, Text: secret})
	waitFor(t, "pending translation", func() bool { return workingStore.segmentCount() == 1 })
	if _, err := translationSvc.RunTranslationOnce(ctx); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "translation failure log", func() bool { return strings.Contains(translationLogs.String(), "translation attempt failed") })
	_ = translationSvc.Close(ctx)
	if strings.Contains(translationLogs.String(), secret) {
		t.Fatalf("structured logs leaked transcript/provider text: %s", translationLogs.String())
	}
	// Read still works and returns only the original (failed translation is degraded).
	snapshot, err := translationSvc.Read(ctx, owner, req.ID)
	if err != nil || len(snapshot.Segments) != 1 || snapshot.Segments[0].TranslationState != domain.TranslationFailed {
		t.Fatalf("degraded read = %+v, %v", snapshot, err)
	}
}

func TestMetricsEmitTranslationPendingAge(t *testing.T) {
	now := time.Date(2026, 12, 19, 9, 0, 0, 0, time.UTC)
	clock := newTestClock(now)
	owner := domain.UserID("owner")
	ctx := context.Background()
	req := consentedRequest("request-metrics", owner, "en", "de")
	req.Consents = append([]domain.LegalAcceptance(nil), req.Consents...)
	call := callFor("call-metrics", req, 1)
	store := newMemStore([]domain.CallRequest{req}, []domain.CallAttempt{call})
	tr := &funcTranslator{fn: func(ports.TranslateInput) (ports.TranslateResult, error) {
		return ports.TranslateResult{Text: "Hello."}, nil
	}}
	svc := newService(store, clock, tr)
	registry := metrics.NewRegistry()
	svc.Metrics = registry
	svc.Start(ctx)
	svc.EmitTranscript(ports.TranscriptUtterance{CallID: call.ID, Speaker: domain.SpeakerAssistant, Text: "Guten Tag."})
	waitFor(t, "pending segment", func() bool { return store.segmentCount() == 1 })
	now = now.Add(5 * time.Minute)
	clock.Set(now)
	if n, err := svc.RunTranslationOnce(ctx); err != nil || n != 1 {
		t.Fatalf("RunTranslationOnce = %d, %v", n, err)
	}
	var buf strings.Builder
	registry.Render(&buf)
	out := buf.String()
	if !strings.Contains(out, "insteadly_translation_pending_age_seconds 300") {
		t.Fatalf("metrics missing pending age: %s", out)
	}
	if strings.Contains(out, "Guten Tag") || strings.Contains(out, "request-metrics") {
		t.Fatalf("metrics leaked transcript content: %s", out)
	}
	_ = svc.Close(ctx)
}
