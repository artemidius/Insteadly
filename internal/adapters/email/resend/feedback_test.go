package resend

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"strconv"
	"testing"
	"time"
)

func signedFeedbackHeaders(secret string, id, timestamp string, body []byte) http.Header {
	key, _ := base64.StdEncoding.DecodeString(secret)
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(id + "." + timestamp + "." + string(body)))
	headers := http.Header{}
	headers.Set("svix-id", id)
	headers.Set("svix-timestamp", timestamp)
	headers.Set("svix-signature", "v1,"+base64.StdEncoding.EncodeToString(mac.Sum(nil)))
	return headers
}

func TestVerifyFeedbackSignedBounceComplaintAndUnknown(t *testing.T) {
	secret := base64.StdEncoding.EncodeToString([]byte("synthetic-feedback-signing-secret"))
	whsec := "whsec_" + secret
	now := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	body := []byte(`{"type":"email.bounced","data":{"email_id":"msg-provider-1","to":["never-log@example.test"]}}`)
	headers := signedFeedbackHeaders(secret, "msg_hook_1", strconv.FormatInt(now.Unix(), 10), body)
	feedback, err := VerifyFeedback(whsec, headers, body, now)
	if err != nil || feedback.Kind != FeedbackBounce || feedback.EmailID != "msg-provider-1" {
		t.Fatalf("bounce feedback = %+v err=%v", feedback, err)
	}
	complaint := []byte(`{"type":"email.complained","data":{"email_id":"msg-provider-2"}}`)
	headers = signedFeedbackHeaders(secret, "msg_hook_2", strconv.FormatInt(now.Unix(), 10), complaint)
	feedback, err = VerifyFeedback(whsec, headers, complaint, now)
	if err != nil || feedback.Kind != FeedbackComplaint || feedback.EmailID != "msg-provider-2" {
		t.Fatalf("complaint feedback = %+v err=%v", feedback, err)
	}
	unknown := []byte(`{"type":"email.opened","data":{"email_id":"msg-provider-3"}}`)
	headers = signedFeedbackHeaders(secret, "msg_hook_3", strconv.FormatInt(now.Unix(), 10), unknown)
	feedback, err = VerifyFeedback(whsec, headers, unknown, now)
	if err != nil || !feedback.Unknown {
		t.Fatalf("unknown event = %+v err=%v", feedback, err)
	}
}

func TestVerifyFeedbackRejectsTamperMissingAndStale(t *testing.T) {
	secret := base64.StdEncoding.EncodeToString([]byte("synthetic-feedback-signing-secret"))
	whsec := "whsec_" + secret
	now := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	body := []byte(`{"type":"email.bounced","data":{"email_id":"msg-provider-1"}}`)
	headers := signedFeedbackHeaders(secret, "msg_hook_1", strconv.FormatInt(now.Unix(), 10), body)

	tampered := []byte(`{"type":"email.bounced","data":{"email_id":"msg-provider-other"}}`)
	if _, err := VerifyFeedback(whsec, headers, tampered, now); err == nil {
		t.Fatal("tampered payload accepted")
	}
	if _, err := VerifyFeedback("whsec_"+base64.StdEncoding.EncodeToString([]byte("other-secret")), headers, body, now); err == nil {
		t.Fatal("wrong secret accepted")
	}
	missing := http.Header{}
	if _, err := VerifyFeedback(whsec, missing, body, now); err == nil {
		t.Fatal("missing signature accepted")
	}
	stale := signedFeedbackHeaders(secret, "msg_hook_1", strconv.FormatInt(now.Add(-6*time.Minute).Unix(), 10), body)
	if _, err := VerifyFeedback(whsec, stale, body, now); err == nil {
		t.Fatal("stale timestamp accepted")
	}
	if _, err := VerifyFeedback("not-a-webhook-secret", headers, body, now); err == nil {
		t.Fatal("non-whsec secret accepted")
	}
	malformed := []byte(`{"type":"email.bounced"}`)
	malformedHeaders := signedFeedbackHeaders(secret, "msg_hook_4", strconv.FormatInt(now.Unix(), 10), malformed)
	if _, err := VerifyFeedback(whsec, malformedHeaders, malformed, now); err == nil {
		t.Fatal("malformed signed event accepted")
	}
}
