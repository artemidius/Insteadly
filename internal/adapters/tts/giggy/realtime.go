package giggy

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

const (
	audioBufferSize = 100 // canonical frames of backpressure
	maxTextDelta    = 64 << 10
	maxTotalText    = 8000 // Giggy's documented text buffer
	finalDrainLimit = 30 * time.Second
	audioReadChunk  = 8 << 10
	maxMP3Bytes     = 8 << 20
)

// synthesizeRequest is the REST body of one streaming synthesis.
type synthesizeRequest struct {
	Text         string `json:"text"`
	VoiceID      string `json:"voice_id"`
	Mode         string `json:"mode"`
	OutputFormat string `json:"output_format"`
}

// realtimeStream implements ports.SpeechStream for one synthesis. Text accumulates in
// memory; Close POSTs the accumulated text to the REST endpoint and streams the PCM
// response, which is converted to canonical frames by the reader goroutine.
type realtimeStream struct {
	adapter *Adapter
	voice   string
	log     *slog.Logger

	audio chan domain.AudioChunk

	endCh      chan struct{}
	readerDone chan struct{}

	ctx    context.Context
	cancel context.CancelFunc

	res *resampler
	fr  *framer

	mu         sync.Mutex
	feedClosed bool
	totalText  int
	text       strings.Builder

	// errMu guards closeErr separately from mu so fail() (called from the reader) never
	// contends with a FeedText holding mu.
	errMu    sync.Mutex
	closeErr error

	closeOnce   sync.Once
	closeResult error

	aborted   atomic.Bool
	abortOnce sync.Once
}

var _ ports.SpeechStream = (*realtimeStream)(nil)

// synthesizeURL is the streaming TTS REST endpoint. The voice travels in the JSON body,
// never in the URL.
func (a *Adapter) synthesizeURL() string { return a.baseURL + "/v1/text-to-speech" }

func (a *Adapter) speakRealtime(voice string) ports.SpeechStream {
	sessCtx, cancel := context.WithCancel(context.Background())
	s := &realtimeStream{
		adapter:    a,
		voice:      voice,
		log:        a.log,
		audio:      make(chan domain.AudioChunk, audioBufferSize),
		endCh:      make(chan struct{}),
		readerDone: make(chan struct{}),
		ctx:        sessCtx,
		cancel:     cancel,
		res:        newResampler(),
		fr:         &framer{},
	}
	go s.reader()
	return s
}

// reader waits for Close, POSTs the accumulated text, then streams and converts the
// response body. It is the only goroutine that closes Audio().
func (s *realtimeStream) reader() {
	defer func() {
		if !s.aborted.Load() {
			s.finalFlush()
		}
		close(s.audio)
		close(s.readerDone)
	}()

	select {
	case <-s.endCh:
	case <-s.ctx.Done():
		return
	}
	if s.aborted.Load() {
		return
	}

	body, err := json.Marshal(synthesizeRequest{
		Text:         s.textSnapshot(),
		VoiceID:      s.voice,
		Mode:         s.adapter.mode,
		OutputFormat: s.adapter.outputFormat,
	})
	if err != nil {
		s.fail(fmt.Errorf("giggy tts: encode request: %w", err))
		return
	}
	if s.adapter.mode == modeFast {
		s.readFast(body)
		return
	}
	req, err := http.NewRequestWithContext(s.ctx, http.MethodPost, s.adapter.synthesizeURL(), bytes.NewReader(body))
	if err != nil {
		s.fail(fmt.Errorf("giggy tts: build request: %w", err))
		return
	}
	req.Header = s.adapter.authHeader()
	req.Header.Set("Content-Type", "application/json")

	resp, err := s.adapter.httpClient.Do(req)
	if err != nil {
		if s.ctx.Err() != nil {
			return
		}
		s.fail(fmt.Errorf("giggy tts: synthesize: %w", err))
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusSeeOther {
		s.fail(&ProtocolError{Code: "unexpected redirect in streaming mode"})
		return
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		s.fail(decodeAPIError(resp))
		return
	}
	if err := s.streamBody(resp.Body); err != nil {
		if s.ctx.Err() != nil {
			return
		}
		s.fail(err)
		return
	}
}

// readFast performs the fast-mode flow: POST, stop at the 303, then fetch the signed MP3
// artifact without the API key. The key is never forwarded to the artifact host.
func (s *realtimeStream) readFast(body []byte) {
	req, err := http.NewRequestWithContext(s.ctx, http.MethodPost, s.adapter.synthesizeURL(), bytes.NewReader(body))
	if err != nil {
		s.fail(fmt.Errorf("giggy tts: build request: %w", err))
		return
	}
	req.Header = s.adapter.authHeader()
	req.Header.Set("Content-Type", "application/json")

	client := *s.adapter.httpClient
	client.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}
	resp, err := client.Do(req)
	if err != nil {
		if s.ctx.Err() != nil {
			return
		}
		s.fail(fmt.Errorf("giggy tts: synthesize: %w", err))
		return
	}
	if resp.StatusCode != http.StatusSeeOther {
		defer resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			s.fail(&ProtocolError{Code: "unexpected 200 in fast mode"})
			return
		}
		s.fail(decodeAPIError(resp))
		return
	}
	location := resp.Header.Get("Location")
	_ = resp.Body.Close()
	if !validRedirectLocation(location) {
		s.fail(&ProtocolError{Code: "missing redirect location"})
		return
	}

	getReq, err := http.NewRequestWithContext(s.ctx, http.MethodGet, location, nil)
	if err != nil {
		s.fail(&ProtocolError{Code: "missing redirect location"})
		return
	}
	artifact, err := s.adapter.httpClient.Do(getReq)
	if err != nil {
		if s.ctx.Err() != nil {
			return
		}
		s.fail(fmt.Errorf("giggy tts: fetch audio: %w", err))
		return
	}
	defer artifact.Body.Close()
	if artifact.StatusCode < 200 || artifact.StatusCode >= 300 {
		s.fail(decodeAPIError(artifact))
		return
	}
	if err := s.decodeMP3ToFrames(artifact.Body); err != nil {
		if s.ctx.Err() != nil {
			return
		}
		s.fail(err)
		return
	}
}

// validRedirectLocation accepts only an absolute http(s) URL with a host.
func validRedirectLocation(raw string) bool {
	if raw == "" {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	return (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

// decodeMP3ToFrames reads the bounded MP3 body and feeds its decoded mono samples through
// the canonical resampler and framer.
func (s *realtimeStream) decodeMP3ToFrames(body io.Reader) error {
	data, err := io.ReadAll(io.LimitReader(body, maxMP3Bytes+1))
	if err != nil {
		return fmt.Errorf("giggy tts: read audio: %w", err)
	}
	if len(data) > maxMP3Bytes {
		return &ProtocolError{Code: "audio too large"}
	}
	return decodeMP3(data, func(samples []float64) {
		out := s.res.feed(samples)
		s.emitFrames(s.fr.push(int16LE(out)))
	})
}

// streamBody decodes the raw little-endian int16 PCM body progressively. The body length
// is unknown (chunked), so reads continue to io.EOF. A trailing odd byte is carried across
// reads so a network chunk boundary never splits a sample; an odd total body is a protocol
// error.
func (s *realtimeStream) streamBody(body io.Reader) error {
	buf := make([]byte, audioReadChunk)
	var carry []byte
	for {
		n, rerr := body.Read(buf)
		if n > 0 {
			chunk := buf[:n]
			if len(carry) > 0 {
				chunk = append(carry, chunk...)
				carry = nil
			}
			if len(chunk)%2 != 0 {
				carry = []byte{chunk[len(chunk)-1]}
				chunk = chunk[:len(chunk)-1]
			}
			if len(chunk) > 0 {
				samples, err := decodeInt16LE(chunk)
				if err != nil {
					return &ProtocolError{Code: "malformed audio"}
				}
				out := s.res.feed(samples)
				s.emitFrames(s.fr.push(int16LE(out)))
			}
		}
		switch {
		case rerr == io.EOF:
			if len(carry) > 0 {
				return &ProtocolError{Code: "malformed audio"}
			}
			return nil
		case rerr != nil:
			return fmt.Errorf("giggy tts: read audio: %w", rerr)
		}
	}
}

func (s *realtimeStream) textSnapshot() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.text.String()
}

// finalFlush finishes the resampler tail and emits a single padded residual frame if any.
func (s *realtimeStream) finalFlush() {
	out := s.res.finish()
	frames := s.fr.push(int16LE(out))
	if pad := s.fr.flush(); pad != nil {
		frames = append(frames, pad)
	}
	s.emitFrames(frames)
}

// emitFrames applies backpressure (never drops synthesized audio).
func (s *realtimeStream) emitFrames(frames [][]byte) {
	for _, f := range frames {
		select {
		case s.audio <- domain.AudioChunk{Data: f}:
		case <-s.ctx.Done():
			return
		}
	}
}

func (s *realtimeStream) fail(err error) {
	s.errMu.Lock()
	if s.closeErr == nil {
		s.closeErr = err
	}
	s.errMu.Unlock()
	s.cancel()
}

// readCloseErr returns the stored terminal error, or nil.
func (s *realtimeStream) readCloseErr() error {
	s.errMu.Lock()
	defer s.errMu.Unlock()
	return s.closeErr
}

// FeedText appends one verbatim text delta (including surrounding spaces). It rejects
// invalid UTF-8 and enforces per-delta and per-session caps. The accept-and-append decision
// is atomic with Close: a FeedText racing Close either appends before the request body is
// built or returns ErrStreamClosed, and after a terminal failure it returns the stored
// error.
func (s *realtimeStream) FeedText(ctx context.Context, text string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if text == "" {
		return nil
	}
	if !utf8.ValidString(text) {
		return errors.New("giggy tts: invalid UTF-8 text")
	}
	if len(text) > maxTextDelta {
		return errors.New("giggy tts: text delta exceeds 64 KiB")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.readCloseErr(); err != nil {
		return err
	}
	if s.feedClosed {
		return ErrStreamClosed
	}
	if s.totalText+len(text) > maxTotalText {
		return errors.New("giggy tts: total text exceeds 8000 characters")
	}
	s.totalText += len(text)
	s.text.WriteString(text)
	return nil
}

// Audio returns the canonical PCM16 chunk channel, closed by the reader goroutine.
func (s *realtimeStream) Audio() <-chan domain.AudioChunk { return s.audio }

// Abort cancels the synthesis without flushing, aborts any in-flight request and waits
// (bounded by ctx) for Audio to close. It is safe before, during, or after Close and never
// blocks the caller past ctx.
func (s *realtimeStream) Abort(ctx context.Context) error {
	s.abortOnce.Do(func() {
		s.aborted.Store(true)
		s.mu.Lock()
		s.feedClosed = true
		s.mu.Unlock()
		s.cancel()
	})
	select {
	case <-s.readerDone:
	case <-ctx.Done():
	}
	return nil
}

// Close ends input, POSTs the accumulated text, and drains audio through EOF. It is
// idempotent; concurrent callers share one close operation and its result.
func (s *realtimeStream) Close(ctx context.Context) error {
	s.closeOnce.Do(func() {
		s.mu.Lock()
		s.feedClosed = true
		s.mu.Unlock()
		close(s.endCh)

		var err error
		timer := time.NewTimer(finalDrainLimit)
		defer timer.Stop()
		select {
		case <-s.readerDone:
		case <-ctx.Done():
			err = ctx.Err()
			s.cancel()
			<-s.readerDone
		case <-timer.C:
			err = context.DeadlineExceeded
			s.cancel()
			<-s.readerDone
		}
		s.cancel()

		if err == nil {
			err = s.readCloseErr()
		}
		s.closeResult = err
	})
	return s.closeResult
}
