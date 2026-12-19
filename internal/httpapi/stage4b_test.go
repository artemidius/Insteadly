package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	translatorfake "github.com/artemidius/insteadly/internal/adapters/translator/fake"
	"github.com/artemidius/insteadly/internal/core/calls"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
	"github.com/artemidius/insteadly/internal/core/transcript"
)

func stage4BUser(t *testing.T, h *stage3A, email string) domain.User {
	t.Helper()
	user, err := h.store.GetUserByEmail(context.Background(), email)
	if err != nil {
		t.Fatalf("GetUserByEmail(%s): %v", email, err)
	}
	return user
}

func attachStage4B(t *testing.T, h *stage3A, fixed time.Time, translator ports.Translator, hubBuffer int) *transcript.Service {
	t.Helper()
	svc := &transcript.Service{
		Store: h.store.TranscriptStore(), Consent: h.legal, Translator: translator,
		Events: transcript.NewHub(hubBuffer),
		Clock:  func() time.Time { return fixed },
		Log:    h.app.Log,
		Config: transcript.Config{
			Enabled: true, Retention: time.Hour, QueueDepth: 8,
			PollInterval: time.Hour, TranslationBackoff: time.Second, MaxTranslationAttempts: 3,
		},
	}
	h.app.Transcript = svc
	return svc
}

func stage4BAttempt(t *testing.T, h *stage3A, owner domain.UserID, request domain.CallRequest) domain.CallAttempt {
	t.Helper()
	if len(request.Candidates) == 0 {
		t.Fatalf("request has no candidate: %+v", request)
	}
	candidate := request.Candidates[0]
	attempt, err := h.store.CallStore().CreateAttempt(context.Background(), domain.CallAttempt{
		ID: domain.NewCallID(), RequestID: request.ID, UserID: owner, CandidateID: candidate.ID,
		PracticeID: candidate.PracticeID, AttemptNumber: 1, Status: domain.AttemptPreparing,
		DialPractice: candidate.PracticeSnapshot,
	})
	if err != nil {
		t.Fatalf("CreateAttempt: %v", err)
	}
	return attempt
}

func seedTranscriptSegment(t *testing.T, h *stage3A, owner domain.UserID, request domain.CallRequest, call domain.CallID, text string, now time.Time) domain.TranscriptSegment {
	t.Helper()
	expires := now.Add(time.Hour)
	seg, err := h.store.TranscriptStore().AppendTranscriptSegment(context.Background(), ports.TranscriptAppend{
		RequestID: request.ID, CallID: call, UserID: owner, Speaker: domain.SpeakerAssistant,
		OriginalText: text, OriginalLanguage: "de", TargetLanguage: "en",
		TranslationState: domain.TranslationUnavailable, OccurredAt: now,
		RetentionExpiresAt: &expires, Now: now,
	})
	if err != nil {
		t.Fatalf("AppendTranscriptSegment: %v", err)
	}
	return seg
}

func openTranscriptStream(t *testing.T, ts *httptest.Server, id domain.CallRequestID, cookie *http.Cookie, lastEventID string) (*http.Response, <-chan sseEvent) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/v1/call-requests/"+string(id)+"/transcript/stream", nil)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	if lastEventID != "" {
		req.Header.Set("Last-Event-ID", lastEventID)
	}
	resp, err := ts.Client().Do(req)
	if err != nil {
		cancel()
		t.Fatalf("open transcript stream: %v", err)
	}
	t.Cleanup(func() {
		cancel()
		_ = resp.Body.Close()
	})
	return resp, startSSEReader(resp.Body)
}

func TestStage4BTranscriptJSONAuthMatrixConsentAndSnapshot(t *testing.T) {
	var logs bytes.Buffer
	h := newStage3A(t, &logs)
	fixed := time.Date(2026, 1, 5, 9, 30, 0, 0, time.UTC)
	owner := signInStage3A(t, h, "uid-owner", "owner@example.test", "+99900000001")
	ownerUser := stage4BUser(t, h, "owner@example.test")
	other := signInStage3A(t, h, "uid-other", "other@example.test", "+99900000002")
	attachStage4A(t, h, fixed)
	request := createStage4ARequest(t, h, owner)
	attempt := stage4BAttempt(t, h, ownerUser.ID, request)
	path := "/api/v1/call-requests/" + string(request.ID) + "/transcript"

	// Feature disabled: no transcript service is composed yet.
	resp := postJSON(t, h.ts, http.MethodGet, path, nil, owner)
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("disabled transcript = %d: %s", resp.StatusCode, readBody(t, resp))
	}
	if code := decodeErr(t, resp).Error.Code; code != "transcript_unavailable" {
		t.Errorf("disabled code = %q", code)
	}
	streamResp := postJSON(t, h.ts, http.MethodGet, path+"/stream", nil, owner)
	if streamResp.StatusCode != http.StatusServiceUnavailable || strings.HasPrefix(streamResp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("disabled stream = %d, content-type %q", streamResp.StatusCode, streamResp.Header.Get("Content-Type"))
	}

	svc := attachStage4B(t, h, fixed, nil, 8)
	secret := "Synthetic vertraulicher Befund 4711"
	seedTranscriptSegment(t, h, ownerUser.ID, request, attempt.ID, secret, fixed)

	// Unauthenticated, cross-user and unknown are rejected without an existence oracle.
	if resp := postJSON(t, h.ts, http.MethodGet, path, nil, nil); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("anonymous transcript = %d", resp.StatusCode)
	}
	if resp := postJSON(t, h.ts, http.MethodGet, path, nil, other); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("cross-user transcript = %d: %s", resp.StatusCode, readBody(t, resp))
	}
	if resp := postJSON(t, h.ts, http.MethodGet, "/api/v1/call-requests/unknown/transcript", nil, owner); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown transcript = %d", resp.StatusCode)
	}

	resp = postJSON(t, h.ts, http.MethodGet, path, nil, owner)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("owner transcript = %d: %s", resp.StatusCode, readBody(t, resp))
	}
	if resp.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("Cache-Control = %q", resp.Header.Get("Cache-Control"))
	}
	var snapshot transcript.Snapshot
	if err := json.Unmarshal([]byte(readBody(t, resp)), &snapshot); err != nil {
		t.Fatal(err)
	}
	if snapshot.RequestID != request.ID || snapshot.CallLanguage != "de" || snapshot.Locale != "en" ||
		len(snapshot.Segments) != 1 || snapshot.Segments[0].OriginalText != secret ||
		snapshot.Segments[0].TranslationState != domain.TranslationUnavailable ||
		len(snapshot.Calls) != 1 || snapshot.Calls[0].CallID != attempt.ID ||
		snapshot.Calls[0].TranscriptIncomplete {
		t.Fatalf("snapshot = %+v", snapshot)
	}

	// A newly required consent version that the recorded snapshot lacks yields 403.
	h.legal.CallDocs = append(h.legal.CallDocs, domain.LegalDocumentVersion{
		ID: "call-transcript-consent-v2", Version: "fixture-v2",
	})
	resp = postJSON(t, h.ts, http.MethodGet, path, nil, owner)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("unconsented transcript = %d: %s", resp.StatusCode, readBody(t, resp))
	}
	if code := decodeErr(t, resp).Error.Code; code != "transcript_not_consented" {
		t.Errorf("unconsented code = %q", code)
	}
	if strings.Contains(logs.String(), secret) {
		t.Fatalf("transcript text leaked to structured logs: %s", logs.String())
	}
	_ = svc
}

func TestStage4BTranscriptSSESnapshotLiveTranslationReconnectAndCursor(t *testing.T) {
	h := newStage3A(t, nil)
	fixed := time.Date(2026, 1, 5, 9, 30, 0, 0, time.UTC)
	owner := signInStage3A(t, h, "uid-owner", "owner@example.test", "+99900000001")
	ownerUser := stage4BUser(t, h, "owner@example.test")
	attachStage4A(t, h, fixed)
	request := createStage4ARequest(t, h, owner)
	attempt := stage4BAttempt(t, h, ownerUser.ID, request)
	svc := attachStage4B(t, h, fixed, translatorfake.New(), 8)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	svc.Start(ctx)
	t.Cleanup(func() { _ = svc.Close(context.Background()) })

	resp, frames := openTranscriptStream(t, h.ts, request.ID, owner, "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("stream status = %d", resp.StatusCode)
	}
	if resp.Header.Get("Content-Type") != "text/event-stream" ||
		resp.Header.Get("Cache-Control") != "no-store" ||
		resp.Header.Get("X-Accel-Buffering") != "no" {
		t.Errorf("SSE headers = %v", resp.Header)
	}
	first := waitSSE(t, frames, func(ev sseEvent) bool { return ev.name != "" })
	if first.name != "snapshot" {
		t.Fatalf("first event = %q, want snapshot", first.name)
	}
	var firstSnap transcript.Snapshot
	if err := json.Unmarshal([]byte(first.data), &firstSnap); err != nil {
		t.Fatal(err)
	}
	if firstSnap.RequestID != request.ID || len(firstSnap.Segments) != 0 {
		t.Fatalf("initial snapshot = %+v", firstSnap)
	}

	svc.EmitTranscript(ports.TranscriptUtterance{
		CallID: attempt.ID, Speaker: domain.SpeakerAssistant, Text: "Guten Tag.", At: fixed,
	})
	segEvent := waitSSE(t, frames, func(ev sseEvent) bool { return ev.name == "segment" })
	if segEvent.id == "" || segEvent.id != "1" {
		t.Errorf("segment event id = %q, want sequence 1", segEvent.id)
	}
	var live transcript.SegmentView
	if err := json.Unmarshal([]byte(segEvent.data), &live); err != nil {
		t.Fatal(err)
	}
	if live.Seq != 1 || live.OriginalText != "Guten Tag." || live.TranslationState != domain.TranslationPending {
		t.Fatalf("live segment = %+v", live)
	}
	if _, err := svc.RunTranslationOnce(ctx); err != nil {
		t.Fatal(err)
	}
	translation := waitSSE(t, frames, func(ev sseEvent) bool { return ev.name == "translation" })
	if translation.id != "1" {
		t.Errorf("translation event id = %q", translation.id)
	}
	var translated transcript.TranslationView
	if err := json.Unmarshal([]byte(translation.data), &translated); err != nil {
		t.Fatal(err)
	}
	if translated.SegmentID != live.ID || translated.TranslationState != domain.TranslationReady ||
		translated.TranslatedText == nil || *translated.TranslatedText != "[fake en] Guten Tag." {
		t.Fatalf("translation event = %+v", translated)
	}

	// A reconnect always re-snapshots, even when Last-Event-ID is present; no delta
	// replay is promised.
	resp2, frames2 := openTranscriptStream(t, h.ts, request.ID, owner, "1")
	if resp2.StatusCode != http.StatusOK {
		t.Fatalf("reconnect status = %d", resp2.StatusCode)
	}
	reconnect := waitSSE(t, frames2, func(ev sseEvent) bool { return ev.name != "" })
	if reconnect.name != "snapshot" {
		t.Fatalf("reconnect first event = %q, want snapshot", reconnect.name)
	}
	var secondSnap transcript.Snapshot
	if err := json.Unmarshal([]byte(reconnect.data), &secondSnap); err != nil {
		t.Fatal(err)
	}
	if len(secondSnap.Segments) != 1 || secondSnap.Segments[0].TranslationState != domain.TranslationReady ||
		secondSnap.Segments[0].TranslatedText == nil || secondSnap.NextSeq != 1 {
		t.Fatalf("reconnect snapshot = %+v", secondSnap)
	}
}

func TestStage4BTranscriptSSETerminalEndAndOverrun(t *testing.T) {
	h := newStage3A(t, nil)
	fixed := time.Date(2026, 1, 5, 9, 30, 0, 0, time.UTC)
	owner := signInStage3A(t, h, "uid-owner", "owner@example.test", "+99900000001")
	ownerUser := stage4BUser(t, h, "owner@example.test")
	attachStage4A(t, h, fixed)
	request := createStage4ARequest(t, h, owner)
	attempt := stage4BAttempt(t, h, ownerUser.ID, request)
	svc := attachStage4B(t, h, fixed, nil, 8)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	svc.Start(ctx)
	t.Cleanup(func() { _ = svc.Close(context.Background()) })
	seedTranscriptSegment(t, h, ownerUser.ID, request, attempt.ID, "Guten Tag.", fixed)

	_, frames := openTranscriptStream(t, h.ts, request.ID, owner, "")
	waitSSE(t, frames, func(ev sseEvent) bool { return ev.name == "snapshot" })

	outcome := domain.Outcome{Kind: domain.OutcomeFailed, FailReason: "other"}
	if _, err := h.store.CallStore().CompleteRequest(context.Background(), ownerUser.ID, request.ID, outcome, fixed); err != nil {
		t.Fatalf("CompleteRequest: %v", err)
	}
	h.app.Calls.Events.Publish(calls.RequestEvent{
		RequestID: request.ID, UserID: ownerUser.ID, Status: domain.RequestCompleted, At: fixed,
	})
	end := waitSSE(t, frames, func(ev sseEvent) bool { return ev.name == "end" })
	if !strings.Contains(end.data, string(request.ID)) {
		t.Errorf("end data = %q", end.data)
	}

	// A stream opened after the request is terminal sends the snapshot and then end.
	_, terminalFrames := openTranscriptStream(t, h.ts, request.ID, owner, "")
	snap := waitSSE(t, terminalFrames, func(ev sseEvent) bool { return ev.name != "" })
	if snap.name != "snapshot" {
		t.Fatalf("terminal first event = %q", snap.name)
	}
	waitSSE(t, terminalFrames, func(ev sseEvent) bool { return ev.name == "end" })

	// A closed subscriber channel is reported as the documented overrun frame.
	h2 := newStage3A(t, nil)
	owner2 := signInStage3A(t, h2, "uid-owner2", "owner@example.test", "+99900000003")
	owner2User := stage4BUser(t, h2, "owner@example.test")
	attachStage4A(t, h2, fixed)
	request2 := createStage4ARequest(t, h2, owner2)
	_ = stage4BAttempt(t, h2, owner2User.ID, request2)
	svc2 := attachStage4B(t, h2, fixed, nil, 1)
	ctx2, cancel2 := context.WithCancel(context.Background())
	defer cancel2()
	svc2.Start(ctx2)
	t.Cleanup(func() { _ = svc2.Close(context.Background()) })
	_, frames2 := openTranscriptStream(t, h2.ts, request2.ID, owner2, "")
	waitSSE(t, frames2, func(ev sseEvent) bool { return ev.name == "snapshot" })
	if err := svc2.Events.Close(); err != nil {
		t.Fatal(err)
	}
	overrun := waitSSE(t, frames2, func(ev sseEvent) bool { return ev.name == "error" })
	if !strings.Contains(overrun.data, "overrun") {
		t.Errorf("overrun data = %q", overrun.data)
	}
}

func TestStage4BTranscriptStreamRequiresConsentBeforeHeaders(t *testing.T) {
	h := newStage3A(t, nil)
	fixed := time.Date(2026, 1, 5, 9, 30, 0, 0, time.UTC)
	owner := signInStage3A(t, h, "uid-owner", "owner@example.test", "+99900000001")
	attachStage4A(t, h, fixed)
	request := createStage4ARequest(t, h, owner)
	svc := attachStage4B(t, h, fixed, nil, 8)
	_ = svc
	h.legal.CallDocs = append(h.legal.CallDocs, domain.LegalDocumentVersion{
		ID: "call-transcript-consent-v2", Version: "fixture-v2",
	})
	path := "/api/v1/call-requests/" + string(request.ID) + "/transcript/stream"
	resp := postJSON(t, h.ts, http.MethodGet, path, nil, owner)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("consent stream status = %d: %s", resp.StatusCode, readBody(t, resp))
	}
	if strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("forbidden stream wrote SSE headers: %v", resp.Header)
	}
	if code := decodeErr(t, resp).Error.Code; code != "transcript_not_consented" {
		t.Errorf("code = %q", code)
	}
	if resp := postJSON(t, h.ts, http.MethodGet, path, nil, nil); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("anonymous stream = %d", resp.StatusCode)
	}
}
