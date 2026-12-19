package app_test

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/artemidius/insteadly/internal/adapters/catalogue/fixture"
	directoryfixture "github.com/artemidius/insteadly/internal/adapters/directory/fixture"
	legalfake "github.com/artemidius/insteadly/internal/adapters/legal/fake"
	"github.com/artemidius/insteadly/internal/adapters/storage/local"
	translatorfake "github.com/artemidius/insteadly/internal/adapters/translator/fake"
	"github.com/artemidius/insteadly/internal/core/agent"
	"github.com/artemidius/insteadly/internal/core/callcard"
	"github.com/artemidius/insteadly/internal/core/calls"
	"github.com/artemidius/insteadly/internal/core/credits"
	"github.com/artemidius/insteadly/internal/core/directory"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
	"github.com/artemidius/insteadly/internal/core/runner"
	"github.com/artemidius/insteadly/internal/core/transcript"
)

// --- deterministic in-process loopback speech/dialogue/telephony fakes --------------

type transcriptSTT struct{ final string }

var _ ports.SpeechToText = (*transcriptSTT)(nil)

func (s *transcriptSTT) TranscribeStream(ctx context.Context, _ ports.StreamOptions) (ports.TranscriptionStream, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return &transcriptSTTStream{results: make(chan ports.TranscriptionEvent, 4), final: s.final}, nil
}

func (s *transcriptSTT) TranscribeFile(context.Context, io.Reader, ports.BatchOptions) (domain.Transcript, error) {
	return domain.Transcript{}, ports.ErrNotImplemented
}

type transcriptSTTStream struct {
	results chan ports.TranscriptionEvent
	final   string
	once    sync.Once
}

func (s *transcriptSTTStream) Feed(ctx context.Context, _ domain.AudioChunk) error { return ctx.Err() }
func (s *transcriptSTTStream) Results() <-chan ports.TranscriptionEvent            { return s.results }
func (s *transcriptSTTStream) Close(ctx context.Context) error {
	s.once.Do(func() {
		s.results <- ports.TranscriptionEvent{Text: s.final, Final: true}
		close(s.results)
	})
	return ctx.Err()
}

type transcriptTTS struct{}

var _ ports.TextToSpeech = (*transcriptTTS)(nil)

func (t *transcriptTTS) Speak(ctx context.Context, _ ports.SpeakOptions) (ports.SpeechStream, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return &transcriptSpeechStream{audio: make(chan domain.AudioChunk, 8)}, nil
}

type transcriptSpeechStream struct {
	audio chan domain.AudioChunk
	once  sync.Once
}

func (s *transcriptSpeechStream) FeedText(ctx context.Context, _ string) error { return ctx.Err() }
func (s *transcriptSpeechStream) Audio() <-chan domain.AudioChunk              { return s.audio }
func (s *transcriptSpeechStream) Close(ctx context.Context) error {
	s.once.Do(func() {
		s.audio <- domain.AudioChunk{Data: speechPCMFrame(0)}
		close(s.audio)
	})
	return ctx.Err()
}
func (s *transcriptSpeechStream) Abort(ctx context.Context) error {
	s.once.Do(func() { close(s.audio) })
	return ctx.Err()
}

type transcriptTurn struct {
	chunks chan string
	result ports.TurnResult
}

func newTranscriptTurn(text string, result ports.TurnResult) *transcriptTurn {
	chunks := make(chan string, 1)
	if text != "" {
		chunks <- text
	}
	close(chunks)
	return &transcriptTurn{chunks: chunks, result: result}
}

func (t *transcriptTurn) TextChunks() <-chan string { return t.chunks }
func (t *transcriptTurn) Wait(ctx context.Context) (ports.TurnResult, error) {
	return t.result, ctx.Err()
}

type transcriptDialogue struct{}

var _ ports.Dialogue = (*transcriptDialogue)(nil)

func (d *transcriptDialogue) NewSession(ctx context.Context, _ ports.SessionRequest) (ports.DialogueSession, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return &transcriptDialogueSession{}, nil
}

type transcriptDialogueSession struct{}

func (s *transcriptDialogueSession) SendUserTurn(ctx context.Context, _ string) (ports.AssistantTurn, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	outcome := domain.Outcome{Kind: domain.OutcomeFailed, FailReason: "other", Detail: "synthetic completion"}
	return newTranscriptTurn("Einen Moment bitte.", ports.TurnResult{Outcome: &outcome}), nil
}
func (s *transcriptDialogueSession) SubmitToolResults(ctx context.Context, _ []ports.ToolResult) (ports.AssistantTurn, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return newTranscriptTurn("ok", ports.TurnResult{}), nil
}
func (s *transcriptDialogueSession) Interrupt(context.Context, string) error { return nil }
func (s *transcriptDialogueSession) SendControl(ctx context.Context, _ string) (ports.AssistantTurn, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return newTranscriptTurn("ok", ports.TurnResult{}), nil
}
func (s *transcriptDialogueSession) Close(context.Context) error { return nil }

type transcriptTelephony struct {
	mu      sync.Mutex
	session *integrationSession
	dials   int
}

func (t *transcriptTelephony) Dial(context.Context, domain.Order) (ports.CallSession, error) {
	session := newIntegrationSession()
	session.sendProgress()
	t.mu.Lock()
	t.session = session
	t.dials++
	t.mu.Unlock()
	return readyIntegrationSession{session: session}, nil
}

func (t *transcriptTelephony) snapshot() (*integrationSession, int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.session, t.dials
}

func transcriptMarkCount(session *integrationSession) int {
	session.mu.Lock()
	defer session.mu.Unlock()
	return session.marksAcked
}

func TestStage4BFullChainLoopbackTranscriptCaptureTranslationAndNoAudio(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, err := local.New(dir)
	if err != nil {
		t.Fatalf("local.New: %v", err)
	}
	fixed := time.Date(2026, 1, 5, 9, 30, 0, 0, time.UTC)
	store.SetClock(func() time.Time { return fixed })
	phoneAt := fixed.Add(-time.Hour)
	user, _, err := store.UpsertFirebaseUser(ctx, domain.FirebaseUserInput{
		FirebaseUID: "stage4b-uid", Email: "stage4b@example.test", EmailVerified: true,
		PhoneNumber: "+99900000000", PhoneVerified: true, PhoneVerifiedAt: &phoneAt,
	})
	if err != nil {
		t.Fatalf("UpsertFirebaseUser: %v", err)
	}
	catalogue, err := fixture.New()
	if err != nil {
		t.Fatal(err)
	}
	legal := legalfake.New()
	dirStore, err := directoryfixture.New()
	if err != nil {
		t.Fatal(err)
	}
	dirService := &directory.Service{Reader: dirStore, Catalogue: catalogue, AllowSynthetic: true}
	practiceID := dirStore.Batch().Practices[0].ID
	cardSvc := &callcard.Service{Store: store, Directory: dirService, Catalogue: catalogue, Legal: legal,
		MaxCreditSpend: 1, ReviewedLocales: []string{"en"}, Now: func() time.Time { return fixed }}
	card, err := cardSvc.Create(ctx, user.ID, domain.CallCard{
		MarketID: "at-vienna", Locale: "en",
		Target:      domain.CallCardTarget{Mode: domain.TargetSpecificPractice, PracticeID: &practiceID, MaxCreditSpend: 1},
		Requester:   domain.Requester{FullName: "Synthetic Requester", Relationship: domain.RelationshipSelf},
		Patient:     domain.CallCardPatient{FullName: "Synthetic Patient"},
		Reason:      "Synthetic reason",
		Preferences: domain.CallCardPreferences{CallLanguage: "de"},
	})
	if err != nil {
		t.Fatalf("card create: %v", err)
	}
	docs, err := legal.RequiredCallConsentDocuments(ctx, "en")
	if err != nil {
		t.Fatal(err)
	}
	accepted := make([]domain.LegalAcceptance, 0, len(docs))
	for _, d := range docs {
		accepted = append(accepted, domain.LegalAcceptance{DocumentID: d.ID, Version: d.Version,
			EffectiveDate: d.EffectiveDate, Locale: "en", AcceptedAt: fixed})
	}
	request, _, err := cardSvc.Confirm(ctx, user.ID, card.ID, 1, true, true, accepted, fixed)
	if err != nil {
		t.Fatalf("card confirm: %v", err)
	}
	creditsSvc := &credits.Service{Store: store, Catalogue: catalogue, Requests: store, Now: func() time.Time { return fixed }}
	if _, err := creditsSvc.GrantAdmin(ctx, credits.AdminGrantInput{
		UserID: user.ID, Credits: 2, MarketID: "at-vienna", MarketTimezone: "Europe/Vienna",
		ExpiresAt: fixed.AddDate(0, 1, 0), Actor: "test", Reason: "synthetic test credits",
		IdempotencyKey: "stage4b-grant",
	}); err != nil {
		t.Fatalf("GrantAdmin: %v", err)
	}
	transcriptSvc := &transcript.Service{
		Store: store.TranscriptStore(), Consent: legal, Translator: translatorfake.New(),
		Events: transcript.NewHub(16), Clock: func() time.Time { return fixed },
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Config: transcript.Config{
			Enabled: true, Retention: time.Hour, QueueDepth: 16, PollInterval: 5 * time.Millisecond,
			TranslationBackoff: time.Second, MaxTranslationAttempts: 3,
		},
	}
	transcriptSvc.Start(ctx)
	t.Cleanup(func() { _ = transcriptSvc.Close(context.Background()) })

	sttFinal := "Am 15. Jänner um 9 Uhr ist möglich."
	ag, err := agent.New(agent.Config{
		STT: &transcriptSTT{final: sttFinal}, TTS: &transcriptTTS{}, Dialogue: &transcriptDialogue{},
		Orders: store.CallAttemptStore(), Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		TranscriptSink: transcriptSvc,
	})
	if err != nil {
		t.Fatalf("agent.New: %v", err)
	}
	telephony := &transcriptTelephony{}
	run, err := runner.New(runner.Config{
		Telephony: telephony, Orders: store.CallAttemptStore(), Agent: ag,
		Logger:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		CallTimeout: 10 * time.Second, CleanupTimeout: 2 * time.Second, ReadinessTimeout: 2 * time.Second,
	})
	if err != nil {
		t.Fatalf("runner.New: %v", err)
	}
	callsService := &calls.Service{
		Store: store.CallStore(), Credits: creditsSvc, Resolver: dirService, Catalogue: catalogue,
		Consent: legal, Users: store, Cards: store, Runner: run,
		Events: calls.NewStatusHub(16), Registry: calls.NewActiveRegistry(),
		Clock: func() time.Time { return fixed }, Config: calls.Config{MaxConcurrent: 1},
		Profiles: calls.DefaultProfiles(), Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	if err := store.CallStore().WriteCallControl(ctx, domain.CallControl{
		DialingEnabled: true, Actor: "test", Reason: "synthetic test", UpdatedAt: fixed,
	}); err != nil {
		t.Fatalf("write control: %v", err)
	}

	driveErr := make(chan error, 1)
	go func() {
		for i := 0; i < 2; i++ {
			if err := callsService.RunOnce(ctx); err != nil {
				driveErr <- err
				return
			}
			waitCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
			err := callsService.Wait(waitCtx)
			cancel()
			if err != nil {
				driveErr <- err
				return
			}
		}
		driveErr <- nil
	}()

	var session *integrationSession
	deadline := time.Now().Add(5 * time.Second)
	for {
		s, dials := telephony.snapshot()
		if dials > 0 && s != nil && transcriptMarkCount(s) >= 2 {
			session = s
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for greeting marks (dials=%d)", dials)
		}
		time.Sleep(5 * time.Millisecond)
	}
	session.sendFrames(utteranceFrames())
	if err := <-driveErr; err != nil {
		t.Fatalf("scheduler drive: %v", err)
	}

	var segments []domain.TranscriptSegment
	deadline = time.Now().Add(5 * time.Second)
	for {
		segments, err = store.TranscriptStore().ListTranscriptSegments(ctx, user.ID, request.ID, fixed)
		if err != nil {
			t.Fatalf("ListTranscriptSegments: %v", err)
		}
		ready := len(segments) >= 3
		for _, seg := range segments {
			if seg.TranslationState == domain.TranslationPending {
				ready = false
			}
		}
		if ready {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for translated transcript; got %d segments: %+v", len(segments), segments)
		}
		time.Sleep(10 * time.Millisecond)
	}
	assistant, practice := 0, 0
	foundDialogue := false
	for _, seg := range segments {
		switch seg.Speaker {
		case domain.SpeakerAssistant:
			assistant++
			if seg.OriginalText == "Einen Moment bitte." {
				foundDialogue = true
			}
		case domain.SpeakerPractice:
			practice++
			if seg.OriginalText != sttFinal {
				t.Errorf("practice text = %q, want the final STT text", seg.OriginalText)
			}
		}
		if seg.TranslationState != domain.TranslationReady || seg.TranslatedText == nil ||
			!strings.HasPrefix(*seg.TranslatedText, "[fake en] ") ||
			seg.OriginalLanguage != "de" || seg.TargetLanguage != "en" {
			t.Errorf("segment translation/scope = %+v", seg)
		}
	}
	if practice != 1 || assistant < 3 || !foundDialogue {
		t.Fatalf("captured assistant=%d practice=%d dialogue=%v segments=%+v", assistant, practice, foundDialogue, segments)
	}
	if _, dials := telephony.snapshot(); dials != 1 {
		t.Errorf("dials = %d, want one call attempt", dials)
	}
	detail, err := callsService.GetRequestDetail(ctx, user.ID, request.ID)
	if err != nil {
		t.Fatalf("GetRequestDetail: %v", err)
	}
	if len(detail.Attempts) != 1 || detail.Attempts[0].TranscriptIncomplete {
		t.Fatalf("attempts = %+v", detail.Attempts)
	}
	// Call-request audio stays off: no legacy Order row and no recording blob.
	orders, err := store.Orders().List(ctx)
	if err != nil {
		t.Fatalf("List orders: %v", err)
	}
	if len(orders) != 0 {
		t.Fatalf("call request wrote legacy orders: %+v", orders)
	}
	blobFiles := 0
	if err := filepath.Walk(filepath.Join(dir, "blobs"), func(_ string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if !info.IsDir() {
			blobFiles++
		}
		return nil
	}); err != nil {
		t.Fatalf("walk blobs: %v", err)
	}
	if blobFiles != 0 {
		t.Fatalf("call request wrote %d audio/blob files", blobFiles)
	}
}
