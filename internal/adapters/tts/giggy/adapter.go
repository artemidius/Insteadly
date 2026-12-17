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

	"github.com/artemidius/insteadly/internal/core/ports"
)

const (
	defaultBaseURL     = "https://api.giggy.ai"
	defaultVoice       = "93d2b122-9dc4-53a6-8ad9-44ebd14e229d"
	streamInputPrefix  = "/v1/text-to-speech/"
	streamInputSuffix  = "/stream-input"
	outputFormat       = "pcm_24000"
	inactivityTimeout  = "180" // documented max; the 20 s default drops live calls during pauses
	handshakeTimeout   = 10 * time.Second
	writeTimeout       = 5 * time.Second
	maxTTSWebSocketMsg = 4 << 20 // 4 MiB (audio messages)
)

// Config is the adapter's own settings.
type Config struct {
	APIKey       string
	BaseURL      string
	DefaultVoice string
	HTTPClient   *http.Client
	Logger       *slog.Logger
}

// Adapter implements ports.TextToSpeech with Giggy synthesis.
type Adapter struct {
	cfg        Config
	baseURL    string
	httpClient *http.Client
	log        *slog.Logger
}

var _ ports.TextToSpeech = (*Adapter)(nil)

// New validates the adapter configuration and performs no network I/O.
func New(cfg Config) (*Adapter, error) {
	if strings.TrimSpace(cfg.APIKey) == "" {
		return nil, errors.New("giggy tts: api key is required")
	}
	if cfg.BaseURL == "" {
		cfg.BaseURL = defaultBaseURL
	}
	if cfg.DefaultVoice == "" {
		cfg.DefaultVoice = defaultVoice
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

func normalizeBaseURL(raw string) (string, error) {
	u, err := url.Parse(strings.TrimRight(strings.TrimSpace(raw), "/"))
	if err != nil {
		return "", errors.New("giggy tts: invalid base url")
	}
	if u.Host == "" {
		return "", errors.New("giggy tts: base url must be an absolute URL")
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return "", errors.New("giggy tts: base url must be http(s)")
	}
	if u.Scheme == "http" && !isLoopbackHost(u.Hostname()) {
		return "", errors.New("giggy tts: non-loopback http base url would expose the api key")
	}
	return strings.TrimRight(u.String(), "/"), nil
}

func isLoopbackHost(host string) bool {
	return host == "localhost" || host == "127.0.0.1" || host == "::1"
}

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

// streamInputURL builds the text-input WebSocket URL for one voice. The key never goes in
// the URL; authHeader carries it in the upgrade headers.
func (a *Adapter) streamInputURL(voice string) string {
	u, err := url.Parse(a.baseURL)
	if err != nil {
		return a.baseURL + streamInputPrefix + url.PathEscape(voice) + streamInputSuffix
	}
	switch u.Scheme {
	case "https":
		u.Scheme = "wss"
	case "http":
		u.Scheme = "ws"
	}
	u.Path = streamInputPrefix + voice + streamInputSuffix
	u.RawPath = streamInputPrefix + url.PathEscape(voice) + streamInputSuffix
	q := u.Query()
	q.Set("output_format", outputFormat)
	q.Set("inactivity_timeout", inactivityTimeout)
	u.RawQuery = q.Encode()
	return u.String()
}

func (a *Adapter) authHeader() http.Header {
	return http.Header{"xi-api-key": []string{a.cfg.APIKey}}
}

// Speak opens a synthesis session: it resolves the voice, dials the text-input WebSocket,
// and starts the writer/reader. Settings ride on the first text message.
func (a *Adapter) Speak(ctx context.Context, opts ports.SpeakOptions) (ports.SpeechStream, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	voice := opts.Voice
	if voice == "" {
		voice = a.cfg.DefaultVoice
	}
	return a.speakRealtime(ctx, voice)
}
