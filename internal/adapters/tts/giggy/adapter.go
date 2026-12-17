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
	defaultBaseURL = "https://api.giggy.ai"
	defaultVoice   = "912cc55b-d819-5eda-9d89-df2ec59bb565"

	modeFast           = "fast"
	modeStreaming      = "streaming"
	fastOutputFormat   = "mp3_24000_160"
	streamOutputFormat = "pcm_24000"
)

// Config is the adapter's own settings.
type Config struct {
	APIKey       string
	BaseURL      string
	DefaultVoice string
	Mode         string // "fast" (default) | "streaming"
	HTTPClient   *http.Client
	Logger       *slog.Logger
}

// Adapter implements ports.TextToSpeech with Giggy synthesis.
type Adapter struct {
	cfg          Config
	baseURL      string
	httpClient   *http.Client
	log          *slog.Logger
	mode         string
	outputFormat string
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
	if cfg.Mode == "" {
		cfg.Mode = modeFast
	}
	var outputFormat string
	switch cfg.Mode {
	case modeFast:
		outputFormat = fastOutputFormat
	case modeStreaming:
		outputFormat = streamOutputFormat
	default:
		return nil, errors.New("giggy tts: invalid mode")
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
	return &Adapter{
		cfg: cfg, baseURL: base, httpClient: cfg.HTTPClient, log: log,
		mode: cfg.Mode, outputFormat: outputFormat,
	}, nil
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

func (a *Adapter) authHeader() http.Header {
	return http.Header{"xi-api-key": []string{a.cfg.APIKey}}
}

// Speak opens a synthesis session: it resolves the voice and starts the reader. It performs
// no network I/O; the accumulated text is POSTed when Close is called.
func (a *Adapter) Speak(ctx context.Context, opts ports.SpeakOptions) (ports.SpeechStream, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	voice := opts.Voice
	if voice == "" {
		voice = a.cfg.DefaultVoice
	}
	return a.speakRealtime(voice), nil
}
