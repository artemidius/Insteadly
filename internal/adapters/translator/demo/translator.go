// Package demo is the deterministic Stage 6E translator. It is retained only as a test
// fixture; production composition no longer selects it. It translates only the fixed
// mock-call script lines and its two parameterised lines (practice name and confirmation
// reference). It has no network, model or credential.
package demo

import (
	"context"
	"strings"

	"github.com/artemidius/insteadly/internal/core/ports"
)

// Translator implements ports.Translator for the fixed demo script.
type Translator struct{}

var _ ports.Translator = (*Translator)(nil)

// New returns the deterministic demo translator.
func New() *Translator { return &Translator{} }

const (
	disclosureDE  = "Guten Tag, ich bin ein KI-Assistent. Dieser Anruf ist ein Demo-Anruf mit Demo-Daten."
	requestDE     = "Ich möchte einen Termin für eine Demo-Patientin vereinbaren."
	practicePre   = "Guten Tag, hier ist die Praxis "
	practicePost  = ". Wir können Ihnen nächsten Werktag einen Termin anbieten."
	confirmedPre  = "Vielen Dank, der Termin ist bestätigt. Die Bestätigungsnummer lautet "
	confirmedPost = "."
)

// Translate maps the known German demo lines to English. Unknown text fails closed so
// the transcript records a failed translation instead of inventing content.
func (t *Translator) Translate(ctx context.Context, in ports.TranslateInput) (ports.TranslateResult, error) {
	if err := ctx.Err(); err != nil {
		return ports.TranslateResult{}, err
	}
	if strings.TrimSpace(in.SourceLanguage) != "de" || strings.TrimSpace(in.TargetLanguage) != "en" {
		return ports.TranslateResult{}, ports.ErrTranslatorInvalidResponse
	}
	text := strings.TrimSpace(in.Text)
	switch {
	case text == disclosureDE:
		return ports.TranslateResult{Text: "Hello, I am an AI assistant. This call is a demo call with demo data."}, nil
	case text == requestDE:
		return ports.TranslateResult{Text: "I would like to book an appointment for a demo patient."}, nil
	case strings.HasPrefix(text, practicePre) && strings.HasSuffix(text, practicePost):
		name := strings.TrimSuffix(strings.TrimPrefix(text, practicePre), practicePost)
		return ports.TranslateResult{Text: "Hello, this is the practice " + name + ". We can offer you an appointment on the next weekday."}, nil
	case strings.HasPrefix(text, confirmedPre) && strings.HasSuffix(text, confirmedPost):
		code := strings.TrimSuffix(strings.TrimPrefix(text, confirmedPre), confirmedPost)
		return ports.TranslateResult{Text: "Thank you, the appointment is confirmed. The confirmation number is " + code + "."}, nil
	default:
		return ports.TranslateResult{}, ports.ErrTranslatorInvalidResponse
	}
}
