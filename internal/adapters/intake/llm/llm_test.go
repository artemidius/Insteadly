package llm

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

func draftInput() domain.IntakeDraftInput {
	return domain.IntakeDraftInput{
		Locale: "en", MarketID: "at-vienna", Message: "Synthetic appointment",
		AllowedSpecialties: []string{"general_medicine"},
	}
}

func chatResponse(t *testing.T, content string) []byte {
	t.Helper()
	data, err := json.Marshal(map[string]any{
		"choices": []map[string]any{{"message": map[string]string{"content": content}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestLoopbackProviderStrictProposal(t *testing.T) {
	var calls int32
	var auth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		auth = r.Header.Get("Authorization")
		if r.URL.Path != "/chat/completions" {
			t.Errorf("path = %q", r.URL.Path)
		}
		content := `{"draft":{"requester":{"full_name":"Synthetic Requester","relationship":"self"},"patient":{"full_name":"Synthetic Patient"},"reason":"Synthetic reason","preferences":{"call_language":"en"}},"follow_up_questions":["Synthetic question?"],"safety":{"emergency":false,"medical_advice_requested":false,"blocked":false,"reason_code":""}}`
		_, _ = w.Write(chatResponse(t, content))
	}))
	defer server.Close()
	adapter, err := New(Config{Provider: "openai", APIKey: "test-key", BaseURL: server.URL, Model: "test-model"})
	if err != nil {
		t.Fatal(err)
	}
	proposal, err := adapter.Draft(context.Background(), draftInput())
	if err != nil {
		t.Fatalf("Draft: %v", err)
	}
	if proposal.Draft.Reason != "Synthetic reason" || proposal.Draft.Requester.FullName != "Synthetic Requester" {
		t.Errorf("proposal = %+v", proposal)
	}
	if auth != "Bearer test-key" {
		t.Errorf("authorization header not set")
	}
	if atomic.LoadInt32(&calls) != 1 {
		t.Errorf("provider calls = %d, want 1 (no automatic retry)", calls)
	}
}

func TestLoopbackProviderRejectsInvalidAndUnknownFields(t *testing.T) {
	contents := []string{
		`not json`,
		`{"draft":{"reason":"x"},"unknown":"field"}`,
		`{"draft":{"target":{"practice_id":"11111111111111111111111111111111"}}}`,
		`{"draft":{"reason":"x"}} trailing`,
	}
	for _, content := range contents {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write(chatResponse(t, content))
		}))
		adapter, err := New(Config{Provider: "deepseek", APIKey: "test-key", BaseURL: server.URL, Model: "test-model"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := adapter.Draft(context.Background(), draftInput()); !errors.Is(err, ports.ErrAssistantInvalidResponse) {
			t.Errorf("content %q err = %v, want invalid response", content, err)
		}
		server.Close()
	}
}

func TestLoopbackProviderErrorsAreSanitized(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":"sensitive provider body"}`))
	}))
	defer server.Close()
	adapter, err := New(Config{Provider: "openai", APIKey: "test-key", BaseURL: server.URL, Model: "test-model"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = adapter.Draft(context.Background(), draftInput())
	if !errors.Is(err, ports.ErrAssistantUnavailable) {
		t.Fatalf("err = %v, want assistant unavailable", err)
	}
	if strings.Contains(err.Error(), "sensitive") {
		t.Errorf("error leaked provider body: %v", err)
	}
}

func TestNonLoopbackHTTPRejected(t *testing.T) {
	if _, err := New(Config{Provider: "openai", APIKey: "test-key", BaseURL: "http://example.com", Model: "m"}); err == nil {
		t.Fatal("non-loopback http provider accepted")
	}
}
