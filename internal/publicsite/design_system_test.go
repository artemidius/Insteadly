package publicsite

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

func TestSharedDesignSystemContract(t *testing.T) {
	css := string(mustRead(t, embeddedFS, "assets/design-system.css"))
	tokens := []string{
		"--ink:", "--muted:", "--line:", "--paper:", "--accent:", "--accent-dark:",
		"--surface:", "--card:", "--accent-tint:", "--success:", "--warning:", "--error:",
		"--focus-ring:", "--selection:", "--space-1:", "--space-12:", "--radius-md:",
		"--shadow-card:", "--content-width:", "--z-header:", "--z-dialog:", "--z-toast:",
		"--duration-fast:", "--font-sans:", "--text-display:", "--leading-normal:",
		"--tracking-tight:",
	}
	for _, token := range tokens {
		if !strings.Contains(css, token) {
			t.Errorf("shared design system missing token %q", token)
		}
	}
	for _, palette := range []string{
		"--ink: #1f2933", "--muted: #5f6b7a", "--line: #d9e1ea", "--paper: #f5f7fa",
		"--accent: #2457c5", "--accent-dark: #1b4297",
	} {
		if !strings.Contains(css, palette) {
			t.Errorf("shared design system palette changed: missing %q", palette)
		}
	}
	components := []string{
		".ds-button", ".ds-button--primary", ".ds-button--secondary", ".ds-button--quiet",
		".ds-input", ".ds-select", ".ds-textarea", ".ds-field__label", ".ds-field__help",
		".ds-field__error", ".ds-card", ".ds-badge", ".ds-pill", ".ds-table", ".ds-dialog",
		".ds-toast", ".ds-nav", ".ds-footer", ".ds-focus-ring", ".ds-state--success",
		".ds-state--error", ".ds-state--empty", ".ds-state--loading", ".ds-eyebrow",
		".ds-display", ".ds-display__accent", ".ds-lead", ".ds-actions", ".ds-section",
		".ds-steps", ".ds-feature-card", ".ds-price-card", ".ds-trust-band", ".ds-cta-band",
		".ds-faq", ".ds-legal", ".ds-notice--info", ".ds-notice--warning", ".ds-notice--provisional",
	}
	for _, component := range components {
		if !strings.Contains(css, component) {
			t.Errorf("shared design system missing component %q", component)
		}
	}
	for _, needle := range []string{
		"color-scheme: light", "prefers-reduced-motion", "font-weight: 700",
		"margin-inline", "padding-inline", "inset-inline", "text-align: start",
	} {
		if !strings.Contains(css, needle) {
			t.Errorf("shared design system missing %q", needle)
		}
	}
	for _, forbidden := range []string{"fonts.googleapis.com", "@font-face", "prefers-color-scheme: dark"} {
		if strings.Contains(css, forbidden) {
			t.Errorf("shared design system contains forbidden %q", forbidden)
		}
	}
	if regexp.MustCompile(`(?m)^(body|h1|h2|h3|button|input|select|textarea|table)\s*\{`).MatchString(css) {
		t.Error("shared design system must not contain element-level selectors")
	}
	if regexp.MustCompile(`(?m)^\s*(margin|padding)-(left|right)\s*:`).MatchString(css) {
		t.Error("shared design system uses a physical margin or padding property")
	}

	layout := string(mustRead(t, embeddedFS, "templates/layout.html"))
	designIndex := strings.Index(layout, `href="/site/assets/design-system.css"`)
	siteIndex := strings.Index(layout, `href="/site/assets/site.css"`)
	if designIndex < 0 || siteIndex < 0 || designIndex > siteIndex {
		t.Error("layout must link design-system.css before site.css")
	}

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate design system test file")
	}
	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(thisFile), "..", ".."))
	spa, err := os.ReadFile(filepath.Join(repoRoot, "web", "src", "styles.css"))
	if err != nil {
		t.Fatalf("read web styles: %v", err)
	}
	styles := string(spa)
	importLine := "@import '../../internal/publicsite/assets/design-system.css';"
	if !strings.HasPrefix(strings.TrimSpace(styles), importLine) {
		t.Error("SPA styles.css must import the shared design system first")
	}
	if strings.Contains(styles, ":root") {
		t.Error("SPA styles.css still declares a duplicate token source")
	}
	for _, token := range []string{"--ink:", "--muted:", "--line:", "--paper:", "--accent:", "--accent-dark:", "--card:", "--error:", "--ok:"} {
		if strings.Contains(styles, token) {
			t.Errorf("SPA styles.css redeclares shared token %q", token)
		}
	}

	vite, err := os.ReadFile(filepath.Join(repoRoot, "web", "vite.config.ts"))
	if err != nil {
		t.Fatalf("read vite config: %v", err)
	}
	if !strings.Contains(string(vite), "allow: ['..']") {
		t.Error("Vite must allow reading the shared design system from the repo root")
	}

	if _, err := fs.ReadFile(embeddedFS, "assets/design-system.css"); err != nil {
		t.Fatalf("design system is not embedded: %v", err)
	}
}
