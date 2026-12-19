// Package transcript owns the Stage 4B owner-only live transcript: capture, owner
// scoping, per-request sequencing, translation state, retention read filtering and the
// snapshot-first live fan-out. It never stores audio, tool payloads, prompts or model
// reasoning and never logs transcript text.
package transcript

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/metrics"
	"github.com/artemidius/insteadly/internal/core/ports"
)

// Read/session errors mapped to stable HTTP codes by the API layer.
var (
	ErrUnavailable  = errors.New("transcript unavailable")
	ErrNotConsented = errors.New("transcript not consented")
	errHubClosed    = errors.New("transcript: hub closed")
)

const (
	defaultQueueDepth          = 64
	defaultPollInterval        = 500 * time.Millisecond
	defaultTranslationLease    = time.Minute
	defaultTranslationBackoff  = 5 * time.Second
	defaultTranslatorTimeout   = 20 * time.Second
	defaultMaxTranslationTries = 3
	translationBatchSize       = 16
	overflowTick               = 100 * time.Millisecond
)

// Config configures capture, retention and translation. Enabled plus a positive
// Retention is required; there is no invented default retention.
type Config struct {
	Enabled                bool
	Retention              time.Duration
	QueueDepth             int
	PollInterval           time.Duration
	TranslationLease       time.Duration
	TranslationBackoff     time.Duration
	TranslatorTimeout      time.Duration
	MaxTranslationAttempts int
	WorkerID               string
}

func (c Config) applyDefaults() Config {
	if c.QueueDepth <= 0 {
		c.QueueDepth = defaultQueueDepth
	}
	if c.PollInterval <= 0 {
		c.PollInterval = defaultPollInterval
	}
	if c.TranslationLease <= 0 {
		c.TranslationLease = defaultTranslationLease
	}
	if c.TranslationBackoff <= 0 {
		c.TranslationBackoff = defaultTranslationBackoff
	}
	if c.TranslatorTimeout <= 0 {
		c.TranslatorTimeout = defaultTranslatorTimeout
	}
	if c.MaxTranslationAttempts <= 0 {
		c.MaxTranslationAttempts = defaultMaxTranslationTries
	}
	if c.WorkerID == "" {
		c.WorkerID = "insteadly-transcript"
	}
	return c
}

// publicationGate serializes original-segment publication and translation publication
// per request. A translation event can never overtake the original segment event: the
// writer holds the gate from before append through publish, and the worker holds the same
// gate while completing/publishing. Entries are ref-counted so the map stays bounded.
type publicationGate struct {
	mu      sync.Mutex
	entries map[domain.CallRequestID]*publicationGateEntry
}

type publicationGateEntry struct {
	mu   sync.Mutex
	refs int
}

func (g *publicationGate) lock(id domain.CallRequestID) func() {
	g.mu.Lock()
	if g.entries == nil {
		g.entries = make(map[domain.CallRequestID]*publicationGateEntry)
	}
	entry := g.entries[id]
	if entry == nil {
		entry = &publicationGateEntry{}
		g.entries[id] = entry
	}
	entry.refs++
	g.mu.Unlock()
	entry.mu.Lock()
	var once sync.Once
	return func() {
		once.Do(func() {
			entry.mu.Unlock()
			g.mu.Lock()
			entry.refs--
			if entry.refs == 0 && g.entries[id] == entry {
				delete(g.entries, id)
			}
			g.mu.Unlock()
		})
	}
}

// Service is the transcript use-case layer and the engine transcript sink.
type Service struct {
	Store      ports.TranscriptStore
	Consent    ports.CallConsentSource
	Translator ports.Translator
	Events     *Hub
	Config     Config
	Clock      func() time.Time
	Metrics    *metrics.Registry
	Log        *slog.Logger

	initOnce     sync.Once
	queue        chan ports.TranscriptUtterance
	publishGates publicationGate

	overflowMu    sync.Mutex
	overflow      map[domain.CallID]struct{}
	overflowCount atomic.Int64

	startMu sync.Mutex
	started bool
	closed  bool
	cancel  context.CancelFunc
	wg      sync.WaitGroup
}

var _ ports.TranscriptSink = (*Service)(nil)

func (s *Service) ensure() {
	if s == nil {
		return
	}
	s.Config = s.Config.applyDefaults()
	if s.Clock == nil {
		s.Clock = time.Now
	}
	if s.Log == nil {
		s.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	if s.Events == nil {
		s.Events = NewHub(0)
	}
	s.queue = make(chan ports.TranscriptUtterance, s.Config.QueueDepth)
	s.overflow = make(map[domain.CallID]struct{})
}

func (s *Service) now() time.Time {
	if s != nil && s.Clock != nil {
		return s.Clock().UTC()
	}
	return time.Now().UTC()
}

func (s *Service) active() bool {
	return s != nil && s.Config.Enabled && s.Config.Retention > 0 && s.Store != nil
}

// EmitTranscript implements ports.TranscriptSink. It only enqueues to a bounded
// in-memory queue and returns promptly; a full queue records a text-free overflow
// marker for that call instead of blocking the voice loop.
func (s *Service) EmitTranscript(u ports.TranscriptUtterance) {
	if s == nil {
		return
	}
	s.initOnce.Do(s.ensure)
	if !s.active() || u.CallID == "" || strings.TrimSpace(u.Text) == "" {
		return
	}
	select {
	case s.queue <- u:
	default:
		s.recordOverflow(u.CallID)
	}
}

func (s *Service) recordOverflow(callID domain.CallID) {
	if callID == "" {
		return
	}
	s.overflowCount.Add(1)
	s.overflowMu.Lock()
	if s.overflow == nil {
		s.overflow = make(map[domain.CallID]struct{})
	}
	s.overflow[callID] = struct{}{}
	s.overflowMu.Unlock()
}

// start launches the bounded queue writer and the async translation worker. It is
// idempotent and a no-op when capture is disabled.
func (s *Service) Start(ctx context.Context) {
	if s == nil {
		return
	}
	s.initOnce.Do(s.ensure)
	if !s.active() {
		return
	}
	s.startMu.Lock()
	defer s.startMu.Unlock()
	if s.started || s.closed {
		return
	}
	s.started = true
	loopCtx, cancel := context.WithCancel(ctx)
	s.cancel = cancel
	s.wg.Add(2)
	go func() {
		defer s.wg.Done()
		s.writeLoop(loopCtx)
	}()
	go func() {
		defer s.wg.Done()
		s.translationLoop(loopCtx)
	}()
}

// Close stops the queue writer and translation worker. Pending durable rows remain for
// the next process; in-flight in-memory queue entries are dropped at shutdown.
func (s *Service) Close(ctx context.Context) error {
	if s == nil {
		return nil
	}
	s.startMu.Lock()
	if s.closed {
		s.startMu.Unlock()
		return nil
	}
	s.closed = true
	cancel := s.cancel
	s.startMu.Unlock()
	if cancel != nil {
		cancel()
	}
	done := make(chan struct{})
	go func() {
		s.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Service) writeLoop(ctx context.Context) {
	ticker := time.NewTicker(overflowTick)
	defer ticker.Stop()
	for {
		select {
		case u := <-s.queue:
			s.persist(ctx, u)
		case <-ticker.C:
			s.markOverflow(ctx)
		case <-ctx.Done():
			return
		}
	}
}

func (s *Service) markOverflow(ctx context.Context) {
	s.overflowMu.Lock()
	if len(s.overflow) == 0 {
		s.overflowMu.Unlock()
		return
	}
	ids := make([]domain.CallID, 0, len(s.overflow))
	for id := range s.overflow {
		ids = append(ids, id)
		delete(s.overflow, id)
	}
	s.overflowMu.Unlock()
	for _, id := range ids {
		if err := s.Store.MarkTranscriptIncomplete(ctx, id, s.now()); err != nil {
			s.Log.Warn("transcript: incomplete marker failed", "call_id", string(id))
		}
	}
}

func (s *Service) persist(ctx context.Context, u ports.TranscriptUtterance) {
	if !s.active() {
		return
	}
	callCtx, err := s.Store.GetTranscriptCallContext(ctx, u.CallID)
	if err != nil {
		// Not a call-request attempt (for example a legacy order id) or unknown: drop.
		return
	}
	req := callCtx.Request
	if req.UserID == "" || req.ID != callCtx.Attempt.RequestID || req.UserID != callCtx.Attempt.UserID {
		return
	}
	if !s.consented(ctx, req) {
		return
	}
	at := u.At.UTC()
	if at.IsZero() {
		at = s.now()
	}
	expires := s.now().Add(s.Config.Retention)
	state := s.translationState(req.CallLanguage, req.Locale)
	// Hold the per-request publication gate across append + publish so the translation
	// worker cannot complete/publish this request's translations before the original
	// segment event has been emitted (no poll-timing reliance).
	unlockPublish := s.publishGates.lock(req.ID)
	defer unlockPublish()
	seg, err := s.Store.AppendTranscriptSegment(ctx, ports.TranscriptAppend{
		RequestID:          req.ID,
		CallID:             callCtx.Attempt.ID,
		UserID:             req.UserID,
		Speaker:            u.Speaker,
		OriginalText:       u.Text,
		OriginalLanguage:   req.CallLanguage,
		TargetLanguage:     req.Locale,
		TranslationState:   state,
		OccurredAt:         at,
		RetentionExpiresAt: &expires,
		Now:                s.now(),
	})
	if err != nil {
		s.Log.Warn("transcript: append failed", "call_id", string(u.CallID), "speaker", string(u.Speaker))
		return
	}
	s.publishSegment(seg)
}

func (s *Service) publishSegment(seg domain.TranscriptSegment) {
	if seg.UserID == "" {
		return
	}
	s.Events.Publish(Event{
		RequestID: seg.RequestID, UserID: seg.UserID, Kind: EventSegment,
		Segment: segmentView(seg), At: s.now(),
	})
}

func (s *Service) publishTranslation(seg domain.TranscriptSegment, at time.Time) {
	if seg.UserID == "" {
		return
	}
	s.Events.Publish(Event{
		RequestID: seg.RequestID, UserID: seg.UserID, Kind: EventTranslation,
		Translation: translationView(seg, at), At: at,
	})
}

func (s *Service) translationState(source, target string) domain.TranslationState {
	src, dst := primaryLanguage(source), primaryLanguage(target)
	if src == "" || dst == "" {
		return domain.TranslationUnavailable
	}
	if src == dst {
		return domain.TranslationNotNeeded
	}
	if s.Translator != nil {
		return domain.TranslationPending
	}
	return domain.TranslationUnavailable
}

func primaryLanguage(code string) string {
	code = strings.ToLower(strings.TrimSpace(code))
	if i := strings.IndexAny(code, "-_"); i >= 0 {
		code = code[:i]
	}
	return code
}

// consented requires the recorded authorization attestation and every currently
// required reviewed call/transcript consent version in the request snapshot.
func (s *Service) consented(ctx context.Context, req domain.CallRequest) bool {
	if s.Consent == nil {
		return false
	}
	docs, err := s.Consent.RequiredCallConsentDocuments(ctx, req.Locale)
	if err != nil || len(docs) == 0 {
		return false
	}
	accepted := make(map[string]string, len(req.Consents))
	authorized := false
	for _, c := range req.Consents {
		accepted[c.DocumentID] = c.Version
		if c.DocumentID == domain.AuthorizationConsentDocumentID && strings.TrimSpace(c.Version) != "" {
			authorized = true
		}
	}
	if !authorized {
		return false
	}
	for _, doc := range docs {
		if accepted[doc.ID] != doc.Version {
			return false
		}
	}
	return true
}

// Read returns the owner snapshot. Cross-user/unknown is ports.ErrNotFound; disabled is
// ErrUnavailable; missing consent is ErrNotConsented.
func (s *Service) Read(ctx context.Context, userID domain.UserID, requestID domain.CallRequestID) (Snapshot, error) {
	if s == nil || !s.Config.Enabled || s.Config.Retention <= 0 || s.Store == nil {
		return Snapshot{}, ErrUnavailable
	}
	s.initOnce.Do(s.ensure)
	req, err := s.Store.GetTranscriptRequest(ctx, userID, requestID)
	if err != nil {
		return Snapshot{}, err
	}
	if !s.consented(ctx, req) {
		return Snapshot{}, ErrNotConsented
	}
	calls, err := s.Store.ListTranscriptCalls(ctx, userID, requestID)
	if err != nil {
		return Snapshot{}, err
	}
	segments, err := s.Store.ListTranscriptSegments(ctx, userID, requestID, s.now())
	if err != nil {
		return Snapshot{}, err
	}
	snap := Snapshot{
		RequestID:    req.ID,
		CallLanguage: req.CallLanguage,
		Locale:       req.Locale,
		GeneratedAt:  s.now(),
		Calls:        make([]CallView, 0, len(calls)),
		Segments:     make([]SegmentView, 0, len(segments)),
	}
	for _, c := range calls {
		snap.Calls = append(snap.Calls, callView(c))
	}
	for _, seg := range segments {
		view := segmentView(seg)
		snap.Segments = append(snap.Segments, view)
		if seg.Seq > snap.NextSeq {
			snap.NextSeq = seg.Seq
		}
	}
	return snap, nil
}

// Subscribe registers for live transcript events. The caller must Read first and every
// connect/reconnect must re-snapshot; the event stream is advisory.
func (s *Service) Subscribe(ctx context.Context) (<-chan Event, func(), error) {
	if s == nil || !s.Config.Enabled || s.Config.Retention <= 0 {
		return nil, nil, ErrUnavailable
	}
	s.initOnce.Do(s.ensure)
	return s.Events.Subscribe(ctx)
}
