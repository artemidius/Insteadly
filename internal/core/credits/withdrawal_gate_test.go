package credits

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestWithdrawalApprovalFileIsStrictAndExplicit(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	valid := `{"policy_version":"policy-final-1","terms_version":"terms-final-1","calculation_version":"pro-rata-floor-v1","withdrawal_window_days":14,"approved_by":"owner","approved_at":"2026-12-20T10:00:00Z"}`
	approval, err := LoadWithdrawalApproval(write("valid.json", valid))
	if err != nil {
		t.Fatalf("valid approval rejected: %v", err)
	}
	if approval.PolicyVersion != "policy-final-1" || approval.WindowDays != 14 {
		t.Fatalf("approval = %+v", approval)
	}
	if _, err := LoadWithdrawalApproval(write("unknown.json", valid[:len(valid)-1]+`,"extra":true}`)); err == nil {
		t.Fatal("unknown approval field accepted")
	}
	if _, err := LoadWithdrawalApproval(write("missing.json", `{"policy_version":"p","terms_version":"t","calculation_version":"pro-rata-floor-v1","withdrawal_window_days":14,"approved_at":"2026-12-20T10:00:00Z"}`)); err == nil {
		t.Fatal("approval without approved_by accepted")
	}
	if _, err := LoadWithdrawalApproval(write("window.json", `{"policy_version":"p","terms_version":"t","calculation_version":"pro-rata-floor-v1","withdrawal_window_days":0,"approved_by":"owner","approved_at":"2026-12-20T10:00:00Z"}`)); err == nil {
		t.Fatal("approval without a positive window accepted")
	}
	if _, err := LoadWithdrawalApproval(write("calc.json", `{"policy_version":"p","terms_version":"t","calculation_version":"invented","withdrawal_window_days":14,"approved_by":"owner","approved_at":"2026-12-20T10:00:00Z"}`)); err == nil {
		t.Fatal("approval with an unknown calculation version accepted")
	}
	if _, err := LoadWithdrawalApproval(""); err == nil {
		t.Fatal("empty approval path accepted")
	}
}

func TestWithdrawalGateRequiresFinalDocumentsAndMatchingVersions(t *testing.T) {
	approval := WithdrawalApproval{
		PolicyVersion: "policy-final-1", TermsVersion: "terms-final-1",
		CalculationVersion: WithdrawalCalculationVersion, WindowDays: 14,
		ApprovedBy: "owner", ApprovedAt: "2026-12-20T10:00:00Z",
	}
	gate, err := NewWithdrawalGate(approval, "policy-final-1", "terms-final-1", true, true)
	if err != nil || !gate.Valid() {
		t.Fatalf("valid gate = %+v err=%v", gate, err)
	}
	cases := []struct {
		name                        string
		policyVersion, termsVersion string
		policyFinal, termsFinal     bool
		mutate                      func(*WithdrawalApproval)
	}{
		{name: "policy not final", policyVersion: "policy-final-1", termsVersion: "terms-final-1", termsFinal: true},
		{name: "terms not final", policyVersion: "policy-final-1", termsVersion: "terms-final-1", policyFinal: true},
		{name: "policy version mismatch", policyVersion: "other", termsVersion: "terms-final-1", policyFinal: true, termsFinal: true},
		{name: "terms version mismatch", policyVersion: "policy-final-1", termsVersion: "other", policyFinal: true, termsFinal: true},
		{name: "unknown calculation", policyVersion: "policy-final-1", termsVersion: "terms-final-1", policyFinal: true, termsFinal: true,
			mutate: func(a *WithdrawalApproval) { a.CalculationVersion = "invented" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a := approval
			if tc.mutate != nil {
				tc.mutate(&a)
			}
			if _, err := NewWithdrawalGate(a, tc.policyVersion, tc.termsVersion, tc.policyFinal, tc.termsFinal); err == nil {
				t.Fatal("invalid gate accepted")
			}
		})
	}
}

func TestTemporaryWithdrawalGateRequiresTemporaryVersionsAndNoCounselClaim(t *testing.T) {
	approval := TemporaryWithdrawalApproval{
		PolicyVersion: "test-temporary-1", TermsVersion: "test-temporary-1",
		CalculationVersion: WithdrawalCalculationVersion, WindowDays: 14,
		ApprovedBy: "synthetic-owner", ApprovedAt: "2026-12-20T10:00:00Z",
	}
	gate, err := NewTemporaryWithdrawalGate(approval, "test-temporary-1", "test-temporary-1", 14, false, false)
	if err != nil || gate == nil || !gate.Valid() || !gate.Temporary || gate.CounselReviewed {
		t.Fatalf("valid temporary gate = %+v err=%v", gate, err)
	}
	cases := []struct {
		name                        string
		policyVersion, termsVersion string
		policyWindow                int
		policyFinal, termsFinal     bool
		mutate                      func(*TemporaryWithdrawalApproval)
	}{
		{name: "policy final", policyVersion: "test-temporary-1", termsVersion: "test-temporary-1", policyWindow: 14, policyFinal: true},
		{name: "terms final", policyVersion: "test-temporary-1", termsVersion: "test-temporary-1", policyWindow: 14, termsFinal: true},
		{name: "policy version mismatch", policyVersion: "other", termsVersion: "test-temporary-1", policyWindow: 14},
		{name: "terms version mismatch", policyVersion: "test-temporary-1", termsVersion: "other", policyWindow: 14},
		{name: "counsel claim", policyVersion: "test-temporary-1", termsVersion: "test-temporary-1", policyWindow: 14,
			mutate: func(a *TemporaryWithdrawalApproval) { a.CounselReviewed = true }},
		{name: "unknown calculation", policyVersion: "test-temporary-1", termsVersion: "test-temporary-1", policyWindow: 14,
			mutate: func(a *TemporaryWithdrawalApproval) { a.CalculationVersion = "invented" }},
		{name: "zero window", policyVersion: "test-temporary-1", termsVersion: "test-temporary-1", policyWindow: 14,
			mutate: func(a *TemporaryWithdrawalApproval) { a.WindowDays = 0 }},
		{name: "window mismatch shorter", policyVersion: "test-temporary-1", termsVersion: "test-temporary-1", policyWindow: 14,
			mutate: func(a *TemporaryWithdrawalApproval) { a.WindowDays = 7 }},
		{name: "window mismatch longer", policyVersion: "test-temporary-1", termsVersion: "test-temporary-1", policyWindow: 14,
			mutate: func(a *TemporaryWithdrawalApproval) { a.WindowDays = 30 }},
		{name: "policy window mismatch", policyVersion: "test-temporary-1", termsVersion: "test-temporary-1", policyWindow: 7},
		{name: "policy window missing", policyVersion: "test-temporary-1", termsVersion: "test-temporary-1", policyWindow: 0},
		{name: "missing owner", policyVersion: "test-temporary-1", termsVersion: "test-temporary-1", policyWindow: 14,
			mutate: func(a *TemporaryWithdrawalApproval) { a.ApprovedBy = "" }},
		{name: "bad time", policyVersion: "test-temporary-1", termsVersion: "test-temporary-1", policyWindow: 14,
			mutate: func(a *TemporaryWithdrawalApproval) { a.ApprovedAt = "soon" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a := approval
			if tc.mutate != nil {
				tc.mutate(&a)
			}
			if gate, err := NewTemporaryWithdrawalGate(a, tc.policyVersion, tc.termsVersion, tc.policyWindow, tc.policyFinal, tc.termsFinal); err == nil || gate != nil {
				t.Fatalf("invalid temporary gate accepted: %+v", gate)
			}
		})
	}
	// The final gate stays separate: final published documents do not accept the
	// temporary constructor, and final approval still requires final documents.
	finalApproval := WithdrawalApproval{
		PolicyVersion: "test-temporary-1", TermsVersion: "test-temporary-1",
		CalculationVersion: WithdrawalCalculationVersion, WindowDays: 14,
		ApprovedBy: "synthetic-owner", ApprovedAt: "2026-12-20T10:00:00Z",
	}
	if _, err := NewWithdrawalGate(finalApproval, "test-temporary-1", "test-temporary-1", false, false); err == nil {
		t.Fatal("final gate accepted non-final temporary documents")
	}
}

func TestTemporaryWithdrawalGatePersistsTemporaryMarker(t *testing.T) {
	f := newFixture(t, "at-vienna")
	gate, err := NewTemporaryWithdrawalGate(TemporaryWithdrawalApproval{
		PolicyVersion: "test-temporary-1", TermsVersion: "test-temporary-1",
		CalculationVersion: WithdrawalCalculationVersion, WindowDays: 14,
		ApprovedBy: "synthetic-owner", ApprovedAt: "2026-12-20T10:00:00Z",
	}, "test-temporary-1", "test-temporary-1", 14, false, false)
	if err != nil {
		t.Fatal(err)
	}
	f.svc.Withdrawals = gate
	purchase := f.paidPurchase(t, "temporary-marker")
	req, duplicate, err := f.svc.SubmitWithdrawal(context.Background(), WithdrawalRequestInput{
		UserID: f.user, PurchaseID: purchase.ID, IdempotencyKey: "temp-marker",
	})
	if err != nil || duplicate {
		t.Fatalf("temporary withdrawal = %+v duplicate=%v err=%v", req, duplicate, err)
	}
	events, err := f.svc.WithdrawalEvents(context.Background(), f.user)
	if err != nil {
		t.Fatal(err)
	}
	marked := false
	for _, event := range events {
		if event.Action == "temporary_owner_authorization" {
			marked = true
			if event.ActorKind != "system" || event.Reason != "temporary owner-authorized withdrawal; counsel_reviewed:false" {
				t.Fatalf("temporary marker = %+v", event)
			}
		}
	}
	if !marked {
		t.Fatalf("temporary marker event missing: %+v", events)
	}
}
