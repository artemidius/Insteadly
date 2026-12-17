package giggy

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

const (
	maxBatchInputBytes    = 64 << 20 // 64 MiB ≈ 34 minutes of canonical PCM
	maxBatchResponseBytes = 16 << 20 // 16 MiB JSON response
	// Fast and Batch share the 202 -> poll -> signed result.url -> keyless text fetch flow,
	// confirmed against the OpenAPI; Fast is faster and lower-latency.
	batchMode        = "fast"
	initialPollDelay = 500 * time.Millisecond
	maxPollDelay     = 5 * time.Second
)

// batchAccepted is the 202 response from POST ?mode=fast.
type batchAccepted struct {
	Generation struct {
		GenerationUUID string `json:"generation_uuid"`
	} `json:"generation"`
}

// generationEnvelope is GET /v1/generations/{uuid}. A failed generation is still HTTP 200
// with status "failed" and a null result.
type generationEnvelope struct {
	APIVersion string `json:"api_version"`
	Generation struct {
		GenerationUUID string            `json:"generation_uuid"`
		Status         string            `json:"status"`
		ErrorCode      string            `json:"error_code"`
		Result         *generationResult `json:"result"`
	} `json:"generation"`
}

type generationResult struct {
	URL string `json:"url"`
}

// batchTranscript is the signed final transcript artifact. Empty Text means no speech.
type batchTranscript struct {
	Text            string   `json:"text"`
	Languages       []string `json:"languages"`
	AudioDurationMS int64    `json:"audio_duration_ms"`
	Model           string   `json:"model"`
	ModelRevision   string   `json:"model_revision"`
	SourceCommit    string   `json:"source_commit"`
}

// transcribeFile posts one raw-WAV body in Giggy's deliberate batch mode, polls the
// generation to completion, then fetches the signed transcript artifact without the API
// key. A timeout is never permission to resubmit.
func (a *Adapter) transcribeFile(ctx context.Context, r io.Reader, opts ports.BatchOptions) (domain.Transcript, error) {
	if err := ctx.Err(); err != nil {
		return domain.Transcript{}, err
	}
	pcm, err := readCapped(r, maxBatchInputBytes)
	if err != nil {
		return domain.Transcript{}, err
	}
	if len(pcm) == 0 {
		return domain.Transcript{}, errors.New("giggy stt: empty audio input")
	}
	if len(pcm)%2 != 0 {
		return domain.Transcript{}, errors.New("giggy stt: odd byte count (not PCM16)")
	}
	lang, err := normalizeLanguage(opts.Language)
	if err != nil {
		return domain.Transcript{}, err
	}

	wav := make([]byte, wavHeaderBytes+len(pcm))
	copy(wav, wavHeader(len(pcm)))
	copy(wav[wavHeaderBytes:], pcm)

	target, err := url.Parse(a.batchURL())
	if err != nil {
		return domain.Transcript{}, errors.New("giggy stt: invalid batch url")
	}
	q := target.Query()
	q.Set("mode", batchMode)
	if lang != "" {
		q.Set("language", lang)
	}
	target.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target.String(), bytes.NewReader(wav))
	if err != nil {
		return domain.Transcript{}, err
	}
	req.Header.Set("xi-api-key", a.cfg.APIKey)
	req.Header.Set("Content-Type", "audio/wav")

	resp, err := a.httpClient.Do(req)
	if err != nil {
		return domain.Transcript{}, fmt.Errorf("giggy stt: batch request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted {
		return domain.Transcript{}, decodeAPIError(resp)
	}

	respBody, err := readCapped(resp.Body, maxBatchResponseBytes)
	if err != nil {
		return domain.Transcript{}, fmt.Errorf("giggy stt: read batch response: %w", err)
	}
	var accepted batchAccepted
	if err := decodeSingleJSON(respBody, &accepted); err != nil {
		return domain.Transcript{}, fmt.Errorf("giggy stt: decode batch response: %w", err)
	}
	uuid := accepted.Generation.GenerationUUID
	if uuid == "" {
		return domain.Transcript{}, &ProtocolError{Code: "missing generation uuid"}
	}

	gen, err := a.pollGeneration(ctx, uuid)
	if err != nil {
		return domain.Transcript{}, err
	}
	if gen.Generation.Result == nil || gen.Generation.Result.URL == "" {
		return domain.Transcript{}, &ProtocolError{Code: "missing result url"}
	}
	tr, err := a.fetchTranscript(ctx, gen.Generation.Result.URL)
	if err != nil {
		return domain.Transcript{}, err
	}
	return mapTranscript(tr), nil
}

// pollGeneration polls until completed/failed. The first poll is immediate; later polls
// use bounded backoff and honor Retry-After on 429.
func (a *Adapter) pollGeneration(ctx context.Context, uuid string) (*generationEnvelope, error) {
	delay := initialPollDelay
	for {
		gen, err := a.getGeneration(ctx, uuid)
		if err != nil {
			var apiErr *APIError
			if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusTooManyRequests {
				wait := apiErr.RetryDelay()
				if wait <= 0 {
					wait = delay
				}
				if err := sleepContext(ctx, wait); err != nil {
					return nil, err
				}
				delay = nextPollDelay(delay)
				continue
			}
			return nil, err
		}
		if gen.Generation.GenerationUUID != "" && gen.Generation.GenerationUUID != uuid {
			return nil, &ProtocolError{Code: "generation uuid mismatch"}
		}
		switch gen.Generation.Status {
		case "completed":
			return gen, nil
		case "failed":
			code := gen.Generation.ErrorCode
			if code == "" {
				code = "generation failed"
			}
			return nil, &ProtocolError{Code: code}
		case "queued", "processing":
			if err := sleepContext(ctx, delay); err != nil {
				return nil, err
			}
			delay = nextPollDelay(delay)
		default:
			return nil, &ProtocolError{Code: "unknown generation status"}
		}
	}
}

func (a *Adapter) getGeneration(ctx context.Context, uuid string) (*generationEnvelope, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.baseURL+"/v1/generations/"+url.PathEscape(uuid), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("xi-api-key", a.cfg.APIKey)
	resp, err := a.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("giggy stt: generation request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, decodeAPIError(resp)
	}
	body, err := readCapped(resp.Body, maxBatchResponseBytes)
	if err != nil {
		return nil, fmt.Errorf("giggy stt: read generation response: %w", err)
	}
	var gen generationEnvelope
	if err := decodeSingleJSON(body, &gen); err != nil {
		return nil, fmt.Errorf("giggy stt: decode generation response: %w", err)
	}
	return &gen, nil
}

// fetchTranscript reads the signed artifact URL without the API key.
func (a *Adapter) fetchTranscript(ctx context.Context, artifactURL string) (batchTranscript, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, artifactURL, nil)
	if err != nil {
		return batchTranscript{}, fmt.Errorf("giggy stt: transcript request: %w", err)
	}
	resp, err := a.httpClient.Do(req)
	if err != nil {
		return batchTranscript{}, fmt.Errorf("giggy stt: transcript request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return batchTranscript{}, decodeAPIError(resp)
	}
	body, err := readCapped(resp.Body, maxBatchResponseBytes)
	if err != nil {
		return batchTranscript{}, fmt.Errorf("giggy stt: read transcript: %w", err)
	}
	var tr batchTranscript
	if err := decodeSingleJSON(body, &tr); err != nil {
		return batchTranscript{}, fmt.Errorf("giggy stt: decode transcript: %w", err)
	}
	return tr, nil
}

// mapTranscript maps Giggy's final transcript to the domain shape. Giggy has no
// segments, timestamps, or diarization, so Segments is always non-nil and empty.
func mapTranscript(resp batchTranscript) domain.Transcript {
	return domain.Transcript{Text: resp.Text, Segments: []domain.TranscriptSegment{}}
}

func nextPollDelay(d time.Duration) time.Duration {
	d *= 2
	if d > maxPollDelay {
		return maxPollDelay
	}
	return d
}

func sleepContext(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// decodeSingleJSON decodes exactly one top-level JSON value, rejecting trailing data but
// ignoring unknown fields (forward compatibility).
func decodeSingleJSON(data []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	if err := dec.Decode(v); err != nil {
		return err
	}
	var extra json.RawMessage
	if err := dec.Decode(&extra); err != io.EOF {
		return errors.New("trailing JSON data")
	}
	return nil
}

// readCapped reads up to cap+1 bytes to detect overflow without unbounded memory.
func readCapped(r io.Reader, cap int) ([]byte, error) {
	var buf bytes.Buffer
	n, err := io.Copy(&buf, io.LimitReader(r, int64(cap)+1))
	if err != nil {
		return nil, fmt.Errorf("giggy stt: read audio: %w", err)
	}
	if n > int64(cap) {
		return nil, fmt.Errorf("giggy stt: audio exceeds %d bytes", cap)
	}
	return buf.Bytes(), nil
}
