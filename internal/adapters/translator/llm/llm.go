// Package llm implements the provider-gated real Translator over the existing
// OpenAI-compatible provider configuration (OpenAI or DeepSeek). It translates exactly
// one utterance per request, never streams, never sends tools, never sends owner,
// request or history metadata and never logs text or provider bodies. Construction is
// gated by the separate translator health-data approval flag in the composition root.
package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/artemidius/insteadly/internal/core/ports"
)

const (
	chatCompletionsPath = "/chat/completions"
	maxResponseBytes    = 64 * 1024
	maxRequestTextRunes = 4000
)

// Config reuses existing provider credentials/model; no new provider secret or base URL
// surface is introduced. Timeout bounds one provider request.
type Config struct {
	Provider   string // "openai" | "deepseek"
	APIKey     string
	BaseURL    string
	Model      string
	Timeout    time.Duration
	HTTPClient *http.Client
}

// Adapter implements ports.Translator.
type Adapter struct {
	cfg        Config
	baseURL    string
	httpClient *http.Client
}

var _ ports.Translator = (*Adapter)(nil)

// New validates configuration and performs no network I/O.
func New(cfg Config) (*Adapter, error) {
	if strings.TrimSpace(cfg.APIKey) == "" {
		return nil, errors.New("translator: api key is required")
	}
	if cfg.Provider != "openai" && cfg.Provider != "deepseek" {
		return nil, errors.New("translator: provider must be openai or deepseek")
	}
	if strings.TrimSpace(cfg.BaseURL) == "" || strings.TrimSpace(cfg.Model) == "" {
		return nil, errors.New("translator: base url and model are required")
	}
	base, err := normalizeBaseURL(cfg.BaseURL)
	if err != nil {
		return nil, err
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 20 * time.Second
	}
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = &http.Client{
			Timeout: cfg.Timeout,
			Transport: &http.Transport{
				Proxy:                 http.ProxyFromEnvironment,
				TLSHandshakeTimeout:   10 * time.Second,
				ResponseHeaderTimeout: cfg.Timeout,
				ExpectContinueTimeout: time.Second,
			},
		}
	}
	return &Adapter{cfg: cfg, baseURL: base, httpClient: cfg.HTTPClient}, nil
}

func normalizeBaseURL(raw string) (string, error) {
	u, err := url.Parse(strings.TrimRight(strings.TrimSpace(raw), "/"))
	if err != nil {
		return "", errors.New("translator: invalid base url")
	}
	if u.Host == "" {
		return "", errors.New("translator: base url must be an absolute URL")
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return "", errors.New("translator: base url must be http(s)")
	}
	if u.Scheme == "http" && !isLoopbackHost(u.Hostname()) {
		return "", errors.New("translator: non-loopback http base url would expose the api key")
	}
	return strings.TrimRight(u.String(), "/"), nil
}

func isLoopbackHost(host string) bool {
	return host == "localhost" || host == "127.0.0.1" || host == "::1"
}

const systemPrompt = "You translate exactly one utterance between two languages. " +
	"Preserve meaning, names, numbers and formatting. Return only the translation, with no explanation, label, quotes or notes."

// Translate sends one utterance and the language pair. The user content is the utterance
// only: no owner, patient, phone, request, transcript history, prompt or tool metadata.
func (a *Adapter) Translate(ctx context.Context, in ports.TranslateInput) (ports.TranslateResult, error) {
	if err := ctx.Err(); err != nil {
		return ports.TranslateResult{}, err
	}
	text := strings.TrimSpace(in.Text)
	if text == "" || len([]rune(text)) > maxRequestTextRunes {
		return ports.TranslateResult{}, ports.ErrTranslatorInvalidResponse
	}
	source := strings.TrimSpace(in.SourceLanguage)
	target := strings.TrimSpace(in.TargetLanguage)
	if source == "" || target == "" {
		return ports.TranslateResult{}, ports.ErrTranslatorInvalidResponse
	}
	body, err := json.Marshal(map[string]any{
		"model":       a.cfg.Model,
		"temperature": 0,
		"max_tokens":  1024,
		"stream":      false,
		"messages": []map[string]string{
			{"role": "system", "content": systemPrompt + " Source language: " + source + ". Target language: " + target + "."},
			{"role": "user", "content": text},
		},
	})
	if err != nil {
		return ports.TranslateResult{}, ports.ErrTranslatorUnavailable
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.baseURL+chatCompletionsPath, bytes.NewReader(body))
	if err != nil {
		return ports.TranslateResult{}, ports.ErrTranslatorUnavailable
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+a.cfg.APIKey)
	resp, err := a.httpClient.Do(req)
	if err != nil {
		return ports.TranslateResult{}, ports.ErrTranslatorUnavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return ports.TranslateResult{}, ports.ErrTranslatorUnavailable
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return ports.TranslateResult{}, ports.ErrTranslatorUnavailable
	}
	if len(raw) > maxResponseBytes {
		return ports.TranslateResult{}, ports.ErrTranslatorInvalidResponse
	}
	var envelope struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil || len(envelope.Choices) != 1 {
		return ports.TranslateResult{}, ports.ErrTranslatorInvalidResponse
	}
	translated := strings.TrimSpace(envelope.Choices[0].Message.Content)
	if translated == "" || len([]rune(translated)) > maxRequestTextRunes*2 {
		return ports.TranslateResult{}, ports.ErrTranslatorInvalidResponse
	}
	return ports.TranslateResult{Text: translated}, nil
}
