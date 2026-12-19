package docs

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// These checks keep the operator runbooks/checklist tied to commands that exist. They
// never run a command or contact a provider; the CLIs have their own local fixture tests.
func TestRunbookAndChecklistCommandsResolve(t *testing.T) {
	root := filepath.Join("..", "..")
	var files []string
	for _, pattern := range []string{
		filepath.Join(root, "docs", "runbooks", "*.md"),
		filepath.Join(root, "docs", "seo", "*.md"),
	} {
		matches, err := filepath.Glob(pattern)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, matches...)
	}
	if len(files) == 0 {
		t.Fatal("no runbook/checklist documents found")
	}
	makefile, err := os.ReadFile(filepath.Join(root, "Makefile"))
	if err != nil {
		t.Fatal(err)
	}
	targets := map[string]bool{}
	for _, match := range regexp.MustCompile(`(?m)^([a-z0-9-]+)\s*:`).FindAllSubmatch(makefile, -1) {
		targets[string(match[1])] = true
	}
	cmdRef := regexp.MustCompile(`go run \./cmd/([a-z0-9-]+)`)
	scriptRef := regexp.MustCompile(`scripts/[a-z0-9-]+/[a-z0-9-]+\.sh`)
	inlineMake := regexp.MustCompile("`make ([a-z0-9-]+)[^`]*`")
	blockMake := regexp.MustCompile(`(?m)^make ([a-z0-9-]+)`)
	linkRef := regexp.MustCompile(`\]\(([^)#]+)(?:#[^)]+)?\)`)
	secretRef := regexp.MustCompile(`(sk_live_|rk_live_|whsec_)[A-Za-z0-9]{10,}|AKIA[0-9A-Z]{16}|BEGIN [A-Z ]*PRIVATE KEY`)
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		text := string(data)
		if secretRef.MatchString(text) {
			t.Errorf("%s contains a live-secret-shaped value", file)
		}
		for _, match := range cmdRef.FindAllStringSubmatch(text, -1) {
			name := match[1]
			if _, err := os.Stat(filepath.Join(root, "cmd", name, "main.go")); err != nil {
				t.Errorf("%s references missing command cmd/%s", file, name)
			}
		}
		for _, script := range scriptRef.FindAllString(text, -1) {
			if _, err := os.Stat(filepath.Join(root, script)); err != nil {
				t.Errorf("%s references missing script %s", file, script)
			}
		}
		for _, match := range inlineMake.FindAllStringSubmatch(text, -1) {
			if !targets[match[1]] {
				t.Errorf("%s references missing make target %q", file, match[1])
			}
		}
		for _, match := range blockMake.FindAllStringSubmatch(text, -1) {
			if !targets[match[1]] {
				t.Errorf("%s references missing make target %q", file, match[1])
			}
		}
		for _, match := range linkRef.FindAllStringSubmatch(text, -1) {
			link := match[1]
			if strings.Contains(link, "://") || strings.HasPrefix(link, "mailto:") {
				continue
			}
			if _, err := os.Stat(filepath.Join(filepath.Dir(file), link)); err != nil {
				t.Errorf("%s has broken local link %q", file, link)
			}
		}
	}
}

func TestPilotChecklistAndMeasurementDocsKeepGatesOpen(t *testing.T) {
	read := func(name string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join("..", "..", "docs", name))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	pilot := read(filepath.Join("runbooks", "pilot-readiness.md"))
	if !strings.Contains(pilot, "does **not** claim a pilot or") {
		t.Error("pilot checklist is missing the no-launch-claim statement")
	}
	for _, gate := range []string{
		"Live email provider", "Legal/counsel/DPO", "Support/admin credentials", "Operations/deployment",
		"Payments/credits", "SEO/LLM measurement", "Carried Stage 3/4", "Pilot cohort/invite",
	} {
		if !strings.Contains(pilot, gate) {
			t.Errorf("pilot checklist is missing open gate %q", gate)
		}
	}
	for _, owner := range []string{"Product owner", "Counsel/DPO", "Security/ops", "Payments/finance", "Support lead", "Engineering"} {
		if !strings.Contains(pilot, owner) {
			t.Errorf("pilot checklist is missing sign-off owner %q", owner)
		}
	}
	seo := read(filepath.Join("runbooks", "seo-measurement.md"))
	for _, needle := range []string{"No ranking", "open owner gates", "No Search Console API call", "prompt-baseline.md"} {
		if !strings.Contains(seo, needle) {
			t.Errorf("SEO measurement runbook is missing %q", needle)
		}
	}
	prompt := read(filepath.Join("seo", "prompt-baseline.md"))
	for _, needle := range []string{"even when every result is zero", "Never include user", "no live prompt/assistant"} {
		if !strings.Contains(prompt, needle) {
			t.Errorf("prompt baseline template is missing %q", needle)
		}
	}
	smoke := read(filepath.Join("runbooks", "pilot-smoke.md"))
	for _, needle := range []string{"no live", "not a pilot or production launch", "active call attempt", "make web-e2e"} {
		if !strings.Contains(smoke, needle) {
			t.Errorf("pilot smoke runbook is missing %q", needle)
		}
	}
}
