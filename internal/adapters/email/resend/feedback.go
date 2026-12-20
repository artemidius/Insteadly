package resend

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	webhookTolerance = 5 * time.Minute
	// FeedbackBounce is the internal kind for a provider bounce event.
	FeedbackBounce = "bounce"
	// FeedbackComplaint is the internal kind for a provider complaint event.
	FeedbackComplaint = "complaint"
)

// Feedback is the safe projection of one signed Resend feedback event. It carries no
// recipient, subject, body or provider payload.
type Feedback struct {
	Kind    string
	EmailID string
	Unknown bool
}

// VerifyFeedback verifies a Resend/Svix webhook signature and extracts the safe event
// projection. Unknown event types are returned as Unknown=true so the caller acknowledges
// them without side effects. Malformed or unsigned input returns an error and nothing is
// changed. The secret, signature, payload and message id are never logged or returned.
func VerifyFeedback(secret string, headers http.Header, body []byte, now time.Time) (Feedback, error) {
	secret = strings.TrimSpace(secret)
	if secret == "" {
		return Feedback{}, errors.New("resend feedback: webhook secret is required")
	}
	if !strings.HasPrefix(secret, "whsec_") {
		return Feedback{}, errors.New("resend feedback: unsupported signing secret")
	}
	key, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(secret, "whsec_"))
	if err != nil || len(key) == 0 {
		return Feedback{}, errors.New("resend feedback: invalid signing secret")
	}
	if len(body) == 0 || len(body) > 64<<10 {
		return Feedback{}, errors.New("resend feedback: invalid payload")
	}
	id := firstHeader(headers, "svix-id", "webhook-id")
	timestampRaw := firstHeader(headers, "svix-timestamp", "webhook-timestamp")
	signature := firstHeader(headers, "svix-signature", "webhook-signature")
	if id == "" || timestampRaw == "" || signature == "" {
		return Feedback{}, errors.New("resend feedback: missing signature headers")
	}
	timestamp, err := strconv.ParseInt(strings.TrimSpace(timestampRaw), 10, 64)
	if err != nil {
		return Feedback{}, errors.New("resend feedback: invalid timestamp")
	}
	delta := now.Unix() - timestamp
	if delta < 0 {
		delta = -delta
	}
	if time.Duration(delta)*time.Second > webhookTolerance {
		return Feedback{}, errors.New("resend feedback: timestamp outside tolerance")
	}
	signed := id + "." + strings.TrimSpace(timestampRaw) + "." + string(body)
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(signed))
	expected := mac.Sum(nil)
	verified := false
	for _, part := range strings.Fields(signature) {
		version, value, ok := strings.Cut(part, ",")
		if !ok || version != "v1" {
			continue
		}
		got, err := base64.StdEncoding.DecodeString(value)
		if err == nil && hmac.Equal(got, expected) {
			verified = true
			break
		}
	}
	if !verified {
		return Feedback{}, errors.New("resend feedback: invalid signature")
	}
	var envelope struct {
		Type string          `json:"type"`
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return Feedback{}, errors.New("resend feedback: malformed payload")
	}
	switch envelope.Type {
	case "email.bounced", "email.complained":
	default:
		return Feedback{Unknown: true}, nil
	}
	var data struct {
		EmailID string `json:"email_id"`
	}
	if err := json.Unmarshal(envelope.Data, &data); err != nil || strings.TrimSpace(data.EmailID) == "" {
		return Feedback{}, errors.New("resend feedback: malformed event data")
	}
	kind := FeedbackBounce
	if envelope.Type == "email.complained" {
		kind = FeedbackComplaint
	}
	return Feedback{Kind: kind, EmailID: strings.TrimSpace(data.EmailID)}, nil
}

func firstHeader(headers http.Header, names ...string) string {
	for _, name := range names {
		if value := strings.TrimSpace(headers.Get(name)); value != "" {
			return value
		}
	}
	return ""
}
