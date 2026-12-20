package support_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/artemidius/insteadly/internal/core/support"
)

func TestProvisionalSupportNoticeFixtureIsMarkedNonProduction(t *testing.T) {
	path := filepath.Join("..", "..", "..", "deploy", "phase7e", "support-notice.provisional.json")
	notice, err := support.LoadNotice(path)
	if err != nil {
		t.Fatalf("LoadNotice: %v", err)
	}
	if notice.Status != "provisional" || !strings.Contains(notice.Version, "provisional") ||
		!strings.Contains(notice.Version, "not-owner-reviewed") {
		t.Fatalf("fixture is not clearly marked non-production: %+v", notice)
	}
	if notice.ProductionApproved() {
		t.Fatalf("provisional fixture is production-approved: %+v", notice)
	}
	if notice.Text == "" {
		t.Fatal("fixture notice text is empty")
	}
}

func TestSupportNoticeProductionGateAndStrictParsing(t *testing.T) {
	approved, err := support.ParseNotice([]byte(`{
		"version": "2027-01-01-owner-approved-v1",
		"status": "approved",
		"text": "Synthetic approved notice."
	}`))
	if err != nil {
		t.Fatalf("approved notice parse: %v", err)
	}
	if !approved.ProductionApproved() {
		t.Fatalf("approved notice was not production-approved: %+v", approved)
	}
	provisional, err := support.ParseNotice([]byte(`{
		"version": "2027-01-01-provisional-v1",
		"status": "provisional",
		"text": "Synthetic provisional notice."
	}`))
	if err != nil {
		t.Fatalf("provisional notice parse: %v", err)
	}
	if provisional.ProductionApproved() {
		t.Fatalf("provisional notice was production-approved: %+v", provisional)
	}
	for name, body := range map[string]string{
		"unknown field":      `{"version":"v1","status":"approved","text":"x","extra":true}`,
		"missing version":    `{"status":"approved","text":"x"}`,
		"bad status":         `{"version":"v1","status":"blessed","text":"x"}`,
		"empty text":         `{"version":"v1","status":"approved","text":"  "}`,
		"trailing content":   `{"version":"v1","status":"approved","text":"x"} {}`,
		"oversized text":     `{"version":"v1","status":"approved","text":"` + strings.Repeat("a", 2001) + `"}`,
		"control characters": `{"version":"v1","status":"approved","text":"bad\u0000text"}`,
	} {
		if _, err := support.ParseNotice([]byte(body)); err == nil {
			t.Errorf("%s notice was accepted", name)
		}
	}

	svc := &support.Service{}
	if svc.IntakeNotice() != nil {
		t.Fatal("service without a configured notice returned customer copy")
	}
	svc.Notice = &provisional
	view := svc.IntakeNotice()
	if view == nil || view.Status != "provisional" || view.Version != provisional.Version || view.Text != provisional.Text {
		t.Fatalf("notice view = %+v", view)
	}
}
