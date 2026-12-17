package giggy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

const (
	resultsBuffer   = 64  // partial transcript events
	audioQueueSize  = 100 // ~2 s of canonical audio at normal framing
	finalDrainLimit = 15 * time.Second
)

// wsEvent is the shape of a Giggy live STT WebSocket message. Field names are pinned to
// the locked Node reference client (giggy.ai/examples/live-stt.zip); unknown types and
// fields are ignored. Transcript text arrives in alternatives[0].transcript; a top-level
// text is accepted as a fallback.
type wsEvent struct {
	Type           string          `json:"type"`
	GenerationUUID string          `json:"generation_uuid"`
	Generation     *wsGeneration   `json:"generation"`
	Attempt        int             `json:"attempt"`
	Sequence       *int            `json:"sequence"`
	IsFinal        bool            `json:"is_final"`
	Replace        bool            `json:"replace"`
	Alternatives   []wsAlternative `json:"alternatives"`
	Text           string          `json:"text"`
	SampleRateHz   int             `json:"sampleRateHz"`
	Code           json.RawMessage `json:"code"`
	Error          *wsErrorPayload `json:"error"`
}

type wsGeneration struct {
	GenerationUUID string `json:"generation_uuid"`
}

type wsAlternative struct {
	Transcript string `json:"transcript"`
}

type wsErrorPayload struct {
	Code json.RawMessage `json:"code"`
}

// generationID returns the admitted generation UUID from either event shape.
func (ev wsEvent) generationID() string {
	if ev.GenerationUUID != "" {
		return ev.GenerationUUID
	}
	if ev.Generation != nil {
		return ev.Generation.GenerationUUID
	}
	return ""
}

// transcriptText returns the cumulative transcript snapshot.
func (ev wsEvent) transcriptText() string {
	if len(ev.Alternatives) > 0 {
		return ev.Alternatives[0].Transcript
	}
	return ev.Text
}

func (ev wsEvent) errorCode() string {
	if ev.Error != nil {
		if code := normalizeCode(ev.Error.Code); code != "" {
			return code
		}
	}
	return normalizeCode(ev.Code)
}

// startMessage is the first client frame. Options.endpointing=external keeps turn
// control in the core; Giggy rejects unknown fields, so Hints never ride here.
type startMessage struct {
	Type           string       `json:"type"`
	Format         string       `json:"format"`
	Encoding       string       `json:"encoding"`
	SampleRateHz   int          `json:"sampleRateHz"`
	InterimResults bool         `json:"interimResults"`
	Language       string       `json:"language,omitempty"`
	Options        startOptions `json:"options"`
}

type startOptions struct {
	Endpointing string `json:"endpointing"`
}

// transcriptionStream implements ports.TranscriptionStream for one realtime session.
type transcriptionStream struct {
	adapter *Adapter
	conn    *websocket.Conn
	log     *slog.Logger

	generationUUID string
	readyAttempt   int

	results chan ports.TranscriptionEvent
	audioQ  chan []byte

	// endCh signals the writer goroutine to drain queued audio and send stop.
	endCh      chan struct{}
	writerDone chan struct{}
	readerDone chan struct{}

	ctx    context.Context
	cancel context.CancelFunc

	mu         sync.Mutex
	closeErr   error
	feedClosed bool

	closeOnce   sync.Once
	closeResult error

	dropped atomic.Int64
}

var _ ports.TranscriptionStream = (*transcriptionStream)(nil)

func (a *Adapter) transcribeStream(ctx context.Context, opts ports.StreamOptions) (ports.TranscriptionStream, error) {
	lang, err := normalizeLanguage(opts.Language)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	dctx, dcancel := context.WithTimeout(ctx, handshakeTimeout)
	defer dcancel()

	conn, resp, err := websocket.Dial(dctx, a.realtimeURL(), &websocket.DialOptions{
		HTTPClient: a.httpClient,
		HTTPHeader: a.authHeader(),
	})
	if err != nil {
		if resp != nil && resp.StatusCode != 101 {
			return nil, decodeAPIError(resp)
		}
		return nil, fmt.Errorf("giggy stt: dial: %w", err)
	}
	conn.SetReadLimit(maxSTTWebSocketMsg)

	generationUUID, readyAttempt, err := a.handshake(dctx, conn, lang)
	if err != nil {
		_ = conn.CloseNow()
		return nil, err
	}

	sessCtx, cancel := context.WithCancel(context.Background())
	s := &transcriptionStream{
		adapter:        a,
		conn:           conn,
		log:            a.log,
		generationUUID: generationUUID,
		readyAttempt:   readyAttempt,
		results:        make(chan ports.TranscriptionEvent, resultsBuffer),
		audioQ:         make(chan []byte, audioQueueSize),
		endCh:          make(chan struct{}),
		writerDone:     make(chan struct{}),
		readerDone:     make(chan struct{}),
		ctx:            sessCtx,
		cancel:         cancel,
	}
	go s.writer()
	go s.reader()
	return s, nil
}

// handshake sends start, requires generation_created, then reads until ready. Benign frames
// such as generation_updated(status:"queued"/"processing") are tolerated in between; any
// frame that carries a generation UUID must match the admitted one.
func (a *Adapter) handshake(ctx context.Context, conn *websocket.Conn, lang string) (string, int, error) {
	start := startMessage{
		Type:           "start",
		Format:         "raw",
		Encoding:       "LINEAR16",
		SampleRateHz:   16000,
		InterimResults: true,
		Language:       lang,
		Options:        startOptions{Endpointing: "external"},
	}
	if err := writeWS(ctx, conn, start); err != nil {
		return "", 0, fmt.Errorf("giggy stt: start: %w", err)
	}

	var ev wsEvent
	if err := readWS(ctx, conn, &ev); err != nil {
		return "", 0, fmt.Errorf("giggy stt: handshake: %w", err)
	}
	if ev.Type != "generation_created" {
		return "", 0, &ProtocolError{Code: "expected generation_created"}
	}
	id := ev.generationID()
	if id == "" {
		return "", 0, &ProtocolError{Code: "missing generation uuid"}
	}

	for {
		if err := readWS(ctx, conn, &ev); err != nil {
			return "", 0, fmt.Errorf("giggy stt: handshake: %w", err)
		}
		switch ev.Type {
		case "ready":
			if ev.GenerationUUID != "" && ev.GenerationUUID != id {
				return "", 0, &ProtocolError{Code: "generation uuid mismatch"}
			}
			if ev.SampleRateHz != 0 && ev.SampleRateHz != 16000 {
				return "", 0, &ProtocolError{Code: "unexpected sample rate"}
			}
			return id, ev.Attempt, nil
		case "transcription", "final", "error", "credits_low", "credits_exhausted":
			return "", 0, &ProtocolError{Code: "expected ready"}
		default:
			if gid := ev.generationID(); gid != "" && gid != id {
				return "", 0, &ProtocolError{Code: "generation uuid mismatch"}
			}
			a.log.Debug("giggy stt: skipping handshake event", "event_type", ev.Type)
		}
	}
}

func readWS(ctx context.Context, conn *websocket.Conn, v any) error {
	return wsjson.Read(ctx, conn, v)
}

func writeWS(ctx context.Context, conn *websocket.Conn, v any) error {
	wctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	return wsjson.Write(wctx, conn, v)
}

// writer sends raw headerless audio frames in queue order. On endCh it drains remaining
// audio then sends stop exactly once.
func (s *transcriptionStream) writer() {
	defer close(s.writerDone)
	for {
		select {
		case <-s.endCh:
			s.drainAndStop()
			return
		case data := <-s.audioQ:
			if !s.sendAudio(data) {
				return
			}
		case <-s.ctx.Done():
			return
		}
	}
}

func (s *transcriptionStream) drainAndStop() {
	for {
		select {
		case data := <-s.audioQ:
			if !s.sendAudio(data) {
				return
			}
		default:
			if err := writeWS(s.ctx, s.conn, map[string]any{"type": "stop"}); err != nil {
				s.setCloseErr(fmt.Errorf("giggy stt: write stop: %w", err))
			}
			return
		}
	}
}

// sendAudio writes one headerless LINEAR16 16 kHz chunk as a binary frame.
func (s *transcriptionStream) sendAudio(data []byte) bool {
	wctx, cancel := context.WithTimeout(s.ctx, writeTimeout)
	defer cancel()
	if err := s.conn.Write(wctx, websocket.MessageBinary, data); err != nil {
		s.setCloseErr(fmt.Errorf("giggy stt: write audio: %w", err))
		return false
	}
	return true
}

// reader consumes events, emits cumulative partials and exactly one final, and is the
// only goroutine that closes Results().
func (s *transcriptionStream) reader() {
	defer func() {
		close(s.results)
		close(s.readerDone)
	}()

	inputComplete := false
	lastSequence := -1

	for {
		var ev wsEvent
		err := readWS(s.ctx, s.conn, &ev)
		if err != nil {
			if s.ctx.Err() != nil {
				// Session cancelled (Close/CloseNow); nothing more to read.
				return
			}
			s.setCloseErr(&ProtocolError{Code: "final transcript missing"})
			return
		}

		switch ev.Type {
		case "generation_created":
			id := ev.generationID()
			if id != "" && id != s.generationUUID {
				s.fail(&ProtocolError{Code: "generation uuid mismatch"})
				return
			}
		case "input_complete":
			if ev.GenerationUUID != "" && ev.GenerationUUID != s.generationUUID {
				s.fail(&ProtocolError{Code: "generation uuid mismatch"})
				return
			}
			inputComplete = true
		case "transcription":
			if err := s.validateTranscription(ev, lastSequence); err != nil {
				s.fail(err)
				return
			}
			lastSequence = *ev.Sequence
			if !ev.IsFinal {
				s.emit(ports.TranscriptionEvent{Text: ev.transcriptText(), Final: false, At: time.Now()})
				continue
			}
			if !inputComplete {
				s.fail(&ProtocolError{Code: "final before input_complete"})
				return
			}
			s.emitFinal(ev.transcriptText())
			_ = s.conn.CloseNow()
			return
		case "final":
			if ev.GenerationUUID != "" && ev.GenerationUUID != s.generationUUID {
				s.fail(&ProtocolError{Code: "generation uuid mismatch"})
				return
			}
			if !inputComplete {
				s.fail(&ProtocolError{Code: "final before input_complete"})
				return
			}
			s.emitFinal(ev.transcriptText())
			_ = s.conn.CloseNow()
			return
		case "error":
			code := ev.errorCode()
			if code == "" {
				code = "provider_error"
			}
			s.fail(&ProtocolError{Code: code})
			return
		case "credits_low", "credits_exhausted":
			s.fail(&ProtocolError{Code: ev.Type})
			return
		default:
			s.log.Debug("giggy stt: unknown event", "event_type", ev.Type)
		}
	}
}

// validateTranscription enforces the identity, attempt, snapshot, and sequence fences of
// a cumulative transcription event.
func (s *transcriptionStream) validateTranscription(ev wsEvent, lastSequence int) error {
	if ev.GenerationUUID != s.generationUUID {
		return &ProtocolError{Code: "generation uuid mismatch"}
	}
	if ev.Attempt != s.readyAttempt {
		return &ProtocolError{Code: "attempt mismatch"}
	}
	if ev.Sequence == nil {
		return &ProtocolError{Code: "missing sequence"}
	}
	if *ev.Sequence <= lastSequence {
		return &ProtocolError{Code: "sequence regression"}
	}
	if !ev.Replace {
		return &ProtocolError{Code: "non-replacing transcription"}
	}
	return nil
}

// fail stores a terminal protocol error and closes the socket so the reader exits.
func (s *transcriptionStream) fail(err error) {
	s.setCloseErr(err)
	_ = s.conn.CloseNow()
}

// emit enqueues a partial event, dropping the oldest partial (never a final) if the
// consumer is slow.
func (s *transcriptionStream) emit(ev ports.TranscriptionEvent) {
	select {
	case s.results <- ev:
	default:
		select {
		case <-s.results:
		default:
		}
		select {
		case s.results <- ev:
		default:
		}
	}
}

// emitFinal delivers the final event without dropping it and without blocking forever.
func (s *transcriptionStream) emitFinal(text string) {
	ev := ports.TranscriptionEvent{Text: text, Final: true, At: time.Now()}
	for {
		select {
		case s.results <- ev:
			return
		default:
			select {
			case <-s.results: // drop an old partial to make room
			default:
				// Empty but send raced with a consumer; retry.
			}
		}
	}
}

func (s *transcriptionStream) setCloseErr(err error) {
	s.mu.Lock()
	if s.closeErr == nil {
		s.closeErr = err
	}
	s.mu.Unlock()
}

// Feed accepts canonical PCM16 audio. It rejects empty/odd chunks and returns ErrStreamClosed
// (or a stored failure) after Close or a terminal provider failure. The accept-and-enqueue
// decision is atomic with Close so a Feed racing Close either enqueues before stop is sent
// or returns an error — never enqueues-after-stop.
func (s *transcriptionStream) Feed(ctx context.Context, chunk domain.AudioChunk) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(chunk.Data) == 0 {
		return errors.New("giggy stt: empty audio chunk")
	}
	if len(chunk.Data)%2 != 0 {
		return errors.New("giggy stt: odd-length audio chunk (not PCM16)")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closeErr != nil {
		return s.closeErr
	}
	if s.feedClosed {
		return ErrStreamClosed
	}

	data := bytesClone(chunk.Data)
	// Bounded queue with drop-oldest backpressure (non-blocking).
	select {
	case s.audioQ <- data:
		return nil
	default:
	}
	select {
	case <-s.audioQ:
		s.dropped.Add(1)
	default:
	}
	s.audioQ <- data
	return nil
}

// Results returns the transcript event channel. It is closed by the reader goroutine.
func (s *transcriptionStream) Results() <-chan ports.TranscriptionEvent { return s.results }

// Close ends input and waits for the final transcript. It is idempotent; repeated and
// concurrent calls share one close operation and its stored result.
func (s *transcriptionStream) Close(ctx context.Context) error {
	s.closeOnce.Do(func() {
		s.mu.Lock()
		s.feedClosed = true
		s.mu.Unlock()
		close(s.endCh)

		// Let already-queued audio drain and stop be sent.
		select {
		case <-s.writerDone:
		case <-ctx.Done():
			_ = s.conn.CloseNow()
		}

		var err error
		s.mu.Lock()
		if s.closeErr != nil {
			err = s.closeErr // early write/provider failure
		}
		s.mu.Unlock()

		if err == nil {
			// Wait for the reader to deliver the final transcript (bounded drain).
			timer := time.NewTimer(finalDrainLimit)
			defer timer.Stop()
			select {
			case <-s.readerDone:
			case <-ctx.Done():
				err = ctx.Err()
				_ = s.conn.CloseNow()
			case <-timer.C:
				err = context.DeadlineExceeded
				_ = s.conn.CloseNow()
			}
		} else {
			_ = s.conn.CloseNow()
		}

		// Ensure the reader has fully exited (it will on conn close).
		<-s.readerDone
		s.cancel()

		if dropped := s.dropped.Load(); dropped > 0 {
			s.log.Warn("giggy stt: dropped audio chunks; transcript may be incomplete", "dropped_chunks", dropped)
		}

		if err == nil {
			s.mu.Lock()
			err = s.closeErr
			s.mu.Unlock()
		}
		s.closeResult = err
	})
	return s.closeResult
}

func bytesClone(b []byte) []byte {
	out := make([]byte, len(b))
	copy(out, b)
	return out
}
