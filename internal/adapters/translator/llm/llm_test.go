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
	"time"

	"github.com/artemidius/insteadly/internal/core/ports"
)

func translateResponse(content string) []byte {
	data, _ := json.Marshal(map[string]any{
		"choices": []map[string]any{{"message": map[string]string{"content": content}}},
	})
	return data
}

func TestLoopbackTranslationRequestContract(t *testing.T) {
	var calls int32
	var requestBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		if r.URL.Path != "/chat/completions" || r.Method != http.MethodPost {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer test-key" {
			t.Errorf("authorization = %q", got)
		}
		if err := json.NewDecoder(r.Body).Decode(&requestBody); err != nil {
			t.Errorf("decode request: %v", err)
		}
		_, _ = w.Write(translateResponse("Good day."))
	}))
	defer server.Close()
	adapter, err := New(Config{Provider: "openai", APIKey: "test-key", BaseURL: server.URL, Model: "test-model", Timeout: 2 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	result, err := adapter.Translate(context.Background(), ports.TranslateInput{
		Text: "Guten Tag.", SourceLanguage: "de", TargetLanguage: "en",
	})
	if err != nil {
		t.Fatalf("Translate: %v", err)
	}
	if result.Text != "Good day." {
		t.Fatalf("result = %+v", result)
	}
	if atomic.LoadInt32(&calls) != 1 {
		t.Fatalf("provider calls = %d, want 1", calls)
	}
	// The provider receives only the single utterance and language pair: no metadata,
	// no tools, no streaming.
	for _, forbidden := range []string{"tools", "tool_choice", "owner", "patient", "phone", "request_id", "user_id", "messages_history"} {
		if _, ok := requestBody[forbidden]; ok {
			t.Errorf("request unexpectedly carried %q", forbidden)
		}
	}
	if stream, ok := requestBody["stream"]; !ok || stream != false {
		t.Errorf("stream = %v, want false", requestBody["stream"])
	}
	messages, ok := requestBody["messages"].([]any)
	if !ok || len(messages) != 2 {
		t.Fatalf("messages = %#v", requestBody["messages"])
	}
	user := messages[1].(map[string]any)
	if user["role"] != "user" || user["content"] != "Guten Tag." {
		t.Errorf("user message = %#v", user)
	}
}

func TestLoopbackProviderRejectsInvalidAndSanitizesErrors(t *testing.T) {
	for _, content := range []string{"", "   "} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write(translateResponse(content))
		}))
		adapter, err := New(Config{Provider: "deepseek", APIKey: "test-key", BaseURL: server.URL, Model: "test-model"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := adapter.Translate(context.Background(), ports.TranslateInput{Text: "x", SourceLanguage: "de", TargetLanguage: "en"}); !errors.Is(err, ports.ErrTranslatorInvalidResponse) {
			t.Errorf("empty content err = %v", err)
		}
		server.Close()
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":"sensitive provider body"}`))
	}))
	defer server.Close()
	adapter, err := New(Config{Provider: "openai", APIKey: "test-key", BaseURL: server.URL, Model: "test-model"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = adapter.Translate(context.Background(), ports.TranslateInput{Text: "x", SourceLanguage: "de", TargetLanguage: "en"})
	if !errors.Is(err, ports.ErrTranslatorUnavailable) {
		t.Fatalf("err = %v", err)
	}
	if strings.Contains(err.Error(), "sensitive") || strings.Contains(err.Error(), "x") {
		t.Errorf("error leaked provider body or text: %v", err)
	}
}

func TestTimeoutIsBoundedAndNonLoopbackHTTPRejected(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(200 * time.Millisecond)
		_, _ = w.Write(translateResponse("late"))
	}))
	defer server.Close()
	adapter, err := New(Config{Provider: "openai", APIKey: "test-key", BaseURL: server.URL, Model: "test-model", Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := adapter.Translate(ctx, ports.TranslateInput{Text: "x", SourceLanguage: "de", TargetLanguage: "en"}); !errors.Is(err, ports.ErrTranslatorUnavailable) {
		t.Fatalf("timeout err = %v", err)
	}
	if elapsed := time.Since(start); elapsed > 150*time.Millisecond {
		t.Errorf("translation timeout took %v", elapsed)
	}
	if _, err := New(Config{Provider: "openai", APIKey: "test-key", BaseURL: "http://example.com", Model: "m"}); err == nil {
		t.Fatal("non-loopback http base url accepted")
	}
	if _, err := New(Config{Provider: "openai", BaseURL: "https://example.com", Model: "m"}); err == nil {
		t.Fatal("missing api key accepted")
	}
	if _, err := New(Config{Provider: "other", APIKey: "k", BaseURL: "https://example.com", Model: "m"}); err == nil {
		t.Fatal("unknown provider accepted")
	}
}
