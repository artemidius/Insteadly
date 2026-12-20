// Package resend sends the fixed server notification template through Resend's HTTP
// API. It implements ports.EmailSender and owns no retry loop: the durable outbox owns
// scheduling and backoff. The API key, recipient, subject and body are never logged or
// returned in an error.
package resend

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/artemidius/insteadly/internal/core/ports"
)

// DefaultBaseURL is the only production endpoint. Tests may inject a loopback URL; no
// environment variable selects another endpoint.
const DefaultBaseURL = "https://api.resend.com"

const (
	maxRequestBytes  = 256 << 10
	maxResponseBytes = 64 << 10
)

// Config is the adapter constructor input. BaseURL and HTTPClient exist for tests only.
type Config struct {
	APIKey     string
	From       string
	BaseURL    string
	HTTPClient *http.Client
	Logger     *slog.Logger
}

// Sender is a Resend transactional-email adapter.
type Sender struct {
	apiKey  string
	from    string
	baseURL string
	client  *http.Client
	logger  *slog.Logger
}

var _ ports.EmailSender = (*Sender)(nil)

// New validates the non-secret shape and builds the adapter. Errors never include the
// key or sender value.
func New(cfg Config) (*Sender, error) {
	key := strings.TrimSpace(cfg.APIKey)
	if key == "" {
		return nil, errors.New("resend: api key is required")
	}
	if hasWhitespaceOrControl(key) {
		return nil, errors.New("resend: api key must not contain whitespace or control characters")
	}
	from := strings.TrimSpace(cfg.From)
	if from == "" {
		return nil, errors.New("resend: sender is required")
	}
	baseURL := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}
	client := &http.Client{}
	if cfg.HTTPClient != nil {
		cloned := *cfg.HTTPClient
		client = &cloned
	}
	// A redirect must not forward the bearer token to another host.
	client.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return &Sender{apiKey: key, from: from, baseURL: baseURL, client: client, logger: logger}, nil
}

// message is the fixed Resend send payload. Only the server template fields are sent;
// there is no provider-side template or free-form metadata.
type message struct {
	From    string            `json:"from"`
	To      []string          `json:"to"`
	Subject string            `json:"subject"`
	Text    string            `json:"text"`
	HTML    string            `json:"html,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
}

type response struct {
	ID string `json:"id"`
}

// Send posts one message. The caller's context bounds the request; the adapter never
// sleeps or retries internally.
func (s *Sender) Send(ctx context.Context, msg ports.EmailMessage) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", contextDeliveryError(err)
	}
	headers, headersOK := allowedHeaders(msg.Headers)
	if !headersOK {
		return "", deliveryError("invalid_request", true)
	}
	body, err := json.Marshal(message{
		From: s.from, To: []string{msg.Recipient}, Subject: msg.Subject, Text: msg.Text, HTML: msg.HTML,
		Headers: headers,
	})
	if err != nil || len(body) > maxRequestBytes || !utf8.Valid(body) {
		return "", deliveryError("invalid_request", true)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.baseURL+"/emails", bytes.NewReader(body))
	if err != nil {
		return "", deliveryError("invalid_request", true)
	}
	req.Header.Set("Authorization", "Bearer "+s.apiKey)
	req.Header.Set("Content-Type", "application/json")
	if msg.IdempotencyKey != "" {
		req.Header.Set("Idempotency-Key", msg.IdempotencyKey)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return "", contextDeliveryError(ctx.Err())
		}
		return "", deliveryError("network", false)
	}
	defer resp.Body.Close()

	data, readErr := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if readErr != nil {
		if ctx.Err() != nil {
			return "", contextDeliveryError(ctx.Err())
		}
		return "", deliveryError("network", false)
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		if len(data) > maxResponseBytes {
			return "", deliveryError("invalid_response", false)
		}
		var parsed response
		if err := json.Unmarshal(data, &parsed); err != nil || strings.TrimSpace(parsed.ID) == "" {
			return "", deliveryError("invalid_response", false)
		}
		s.logger.Info("resend email accepted", "class", "sent")
		return parsed.ID, nil
	}
	class, permanent := classifyStatus(resp.StatusCode)
	s.logger.Warn("resend email failed", "status", resp.StatusCode, "class", class, "permanent", permanent)
	return "", deliveryError(class, permanent)
}

// allowedHeaders restricts provider headers to the fixed one-click unsubscribe pair and
// rejects line breaks so a template or token cannot inject another header.
func allowedHeaders(input map[string]string) (map[string]string, bool) {
	if len(input) == 0 {
		return nil, true
	}
	out := make(map[string]string, len(input))
	for name, value := range input {
		if name != "List-Unsubscribe" && name != "List-Unsubscribe-Post" {
			return nil, false
		}
		if strings.ContainsAny(name, "\r\n") || strings.ContainsAny(value, "\r\n") ||
			strings.IndexFunc(value, unicode.IsControl) >= 0 {
			return nil, false
		}
		out[name] = value
	}
	return out, true
}

func classifyStatus(status int) (string, bool) {
	switch {
	case status == http.StatusBadRequest || status == http.StatusUnprocessableEntity:
		return "invalid_request", true
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return "auth_failed", true
	case status == http.StatusRequestTimeout:
		return "timeout", false
	case status == http.StatusTooManyRequests:
		return "rate_limited", false
	case status >= 500:
		return "provider_unavailable", false
	default:
		// Other 4xx and unfollowed 3xx responses are terminal for the queued row: retrying
		// the same request cannot succeed.
		return "provider_rejected", true
	}
}

func contextDeliveryError(err error) error {
	if errors.Is(err, context.DeadlineExceeded) {
		return deliveryError("timeout", false)
	}
	return deliveryError("network", false)
}

func deliveryError(class string, permanent bool) error {
	return &ports.EmailDeliveryError{Class: class, Permanent: permanent}
}

func hasWhitespaceOrControl(value string) bool {
	for _, r := range value {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return true
		}
	}
	return false
}
