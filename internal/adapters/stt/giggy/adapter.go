package giggy

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

const (
	defaultBaseURL     = "https://api.giggy.ai"
	transcriptPath     = "/v1/audio/transcriptions"
	handshakeTimeout   = 10 * time.Second
	writeTimeout       = 5 * time.Second
	maxSTTWebSocketMsg = 1 << 20 // 1 MiB (transcript events)
)

// Config is the adapter's own settings. internal/app maps config.Giggy into it; the
// adapter never imports internal/core/config.
type Config struct {
	APIKey     string
	BaseURL    string // https origin, no path; default https://api.giggy.ai
	HTTPClient *http.Client
	Logger     *slog.Logger
}

// Adapter implements ports.SpeechToText with Giggy transcription.
type Adapter struct {
	cfg        Config
	baseURL    string
	httpClient *http.Client
	log        *slog.Logger
}

var _ ports.SpeechToText = (*Adapter)(nil)

// New validates the adapter configuration and performs no network I/O.
func New(cfg Config) (*Adapter, error) {
	if strings.TrimSpace(cfg.APIKey) == "" {
		return nil, errors.New("giggy stt: api key is required")
	}
	if cfg.BaseURL == "" {
		cfg.BaseURL = defaultBaseURL
	}
	base, err := normalizeBaseURL(cfg.BaseURL)
	if err != nil {
		return nil, err
	}
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = newDefaultHTTPClient()
	}
	log := cfg.Logger
	if log == nil {
		log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return &Adapter{cfg: cfg, baseURL: base, httpClient: cfg.HTTPClient, log: log}, nil
}

// normalizeBaseURL trims trailing slashes and enforces https (or loopback http for tests).
func normalizeBaseURL(raw string) (string, error) {
	u, err := url.Parse(strings.TrimRight(strings.TrimSpace(raw), "/"))
	if err != nil {
		return "", errors.New("giggy stt: invalid base url")
	}
	if u.Host == "" {
		return "", errors.New("giggy stt: base url must be an absolute URL")
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return "", errors.New("giggy stt: base url must be http(s)")
	}
	if u.Scheme == "http" && !isLoopbackHost(u.Hostname()) {
		return "", errors.New("giggy stt: non-loopback http base url would expose the api key")
	}
	return strings.TrimRight(u.String(), "/"), nil
}

func isLoopbackHost(host string) bool {
	return host == "localhost" || host == "127.0.0.1" || host == "::1"
}

// newDefaultHTTPClient uses sane transport timeouts without a whole-client Timeout that
// would kill the long-lived WebSocket upgrade.
func newDefaultHTTPClient() *http.Client {
	return &http.Client{
		Transport: &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			TLSHandshakeTimeout:   10 * time.Second,
			ResponseHeaderTimeout: 30 * time.Second,
			ExpectContinueTimeout: time.Second,
		},
	}
}

// realtimeURL is the WebSocket endpoint with no query parameters.
func (a *Adapter) realtimeURL() string {
	u, err := url.Parse(a.baseURL)
	if err != nil {
		return a.baseURL + transcriptPath
	}
	switch u.Scheme {
	case "https":
		u.Scheme = "wss"
	case "http":
		u.Scheme = "ws"
	}
	u.Path = transcriptPath
	return u.String()
}

// batchURL is the raw-WAV REST endpoint; mode and language ride in the query.
func (a *Adapter) batchURL() string { return a.baseURL + transcriptPath }

// authHeader returns the xi-api-key header used by Giggy speech endpoints.
func (a *Adapter) authHeader() http.Header {
	return http.Header{"xi-api-key": []string{a.cfg.APIKey}}
}

// TranscribeStream opens a live streaming transcription session.
func (a *Adapter) TranscribeStream(ctx context.Context, opts ports.StreamOptions) (ports.TranscriptionStream, error) {
	return a.transcribeStream(ctx, opts)
}

// TranscribeFile transcribes a complete headerless canonical PCM16 recording.
func (a *Adapter) TranscribeFile(ctx context.Context, r io.Reader, opts ports.BatchOptions) (domain.Transcript, error) {
	return a.transcribeFile(ctx, r, opts)
}
