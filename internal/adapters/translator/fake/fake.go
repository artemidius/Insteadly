// Package fake is a deterministic in-process Translator for normal tests and the
// test-only browser fixture. It performs no network I/O and can never be selected by
// production configuration; production compositions use the provider-gated llm adapter.
package fake

import (
	"context"
	"strings"

	"github.com/artemidius/insteadly/internal/core/ports"
)

// Translator returns a visibly synthetic, deterministic translation.
type Translator struct{}

var _ ports.Translator = (*Translator)(nil)

// New returns the deterministic fake translator.
func New() *Translator { return &Translator{} }

// Translate returns "[fake <target>] <original>". It never alters the input and does no
// network I/O.
func (t *Translator) Translate(ctx context.Context, in ports.TranslateInput) (ports.TranslateResult, error) {
	if err := ctx.Err(); err != nil {
		return ports.TranslateResult{}, err
	}
	text := strings.TrimSpace(in.Text)
	if text == "" {
		return ports.TranslateResult{}, ports.ErrTranslatorInvalidResponse
	}
	target := strings.TrimSpace(in.TargetLanguage)
	if target == "" {
		target = "unknown"
	}
	return ports.TranslateResult{Text: "[fake " + target + "] " + text}, nil
}
