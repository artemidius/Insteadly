package credits

import (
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
