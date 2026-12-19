package demo

import (
	"context"
	"strings"
	"testing"

	"github.com/artemidius/insteadly/internal/core/ports"
)

func TestTranslatorMapsKnownDemoLines(t *testing.T) {
	tr := New()
	cases := []string{
		"Guten Tag, ich bin ein KI-Assistent. Dieser Anruf ist ein Demo-Anruf mit Demo-Daten.",
		"Ich möchte einen Termin für eine Demo-Patientin vereinbaren.",
		"Guten Tag, hier ist die Praxis Demo Practice One. Wir können Ihnen nächsten Werktag einen Termin anbieten.",
		"Vielen Dank, der Termin ist bestätigt. Die Bestätigungsnummer lautet DEMO-ABC12345.",
	}
	for _, text := range cases {
		result, err := tr.Translate(context.Background(), ports.TranslateInput{
			Text: text, SourceLanguage: "de", TargetLanguage: "en",
		})
		if err != nil {
			t.Errorf("translate %q: %v", text, err)
			continue
		}
		if strings.TrimSpace(result.Text) == "" || result.Text == text {
			t.Errorf("translation of %q = %q", text, result.Text)
		}
	}
	result, err := tr.Translate(context.Background(), ports.TranslateInput{
		Text:           "Guten Tag, hier ist die Praxis Demo Practice One. Wir können Ihnen nächsten Werktag einen Termin anbieten.",
		SourceLanguage: "de", TargetLanguage: "en",
	})
	if err != nil || !strings.Contains(result.Text, "Demo Practice One") {
		t.Errorf("dynamic practice translation = %q / %v", result.Text, err)
	}
	if _, err := tr.Translate(context.Background(), ports.TranslateInput{
		Text: "unbekannter Text", SourceLanguage: "de", TargetLanguage: "en",
	}); err == nil {
		t.Error("unknown text must fail closed")
	}
}
