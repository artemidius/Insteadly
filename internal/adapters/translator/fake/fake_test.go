package fake

import (
	"context"
	"errors"
	"testing"

	"github.com/artemidius/insteadly/internal/core/ports"
)

func TestDeterministicTranslation(t *testing.T) {
	tr := New()
	in := ports.TranslateInput{Text: "Guten Tag.", SourceLanguage: "de", TargetLanguage: "en"}
	first, err := tr.Translate(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	second, err := tr.Translate(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	if first != second || first.Text != "[fake en] Guten Tag." {
		t.Fatalf("translations = %+v / %+v", first, second)
	}
	if _, err := tr.Translate(context.Background(), ports.TranslateInput{}); !errors.Is(err, ports.ErrTranslatorInvalidResponse) {
		t.Fatalf("empty translate err = %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := tr.Translate(ctx, in); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled translate err = %v", err)
	}
}
