package dataprivacy

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const validApprovalJSON = `{
  "policy_version": "synthetic-test-5b-1",
  "terms_version": "synthetic-terms-final-1",
  "privacy_version": "synthetic-privacy-final-1",
  "deletion_confirmation": "none",
  "approved_by": "synthetic-owner",
  "approved_at": "2026-12-20T10:00:00Z"
}`

func writeApproval(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "retention-approval.json")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadApprovalIsStrictAndExplicit(t *testing.T) {
	approval, err := LoadApproval(writeApproval(t, validApprovalJSON))
	if err != nil {
		t.Fatalf("LoadApproval: %v", err)
	}
	if approval.PolicyVersion != "synthetic-test-5b-1" || approval.DeletionConfirmation != DeletionConfirmationNone {
		t.Fatalf("approval = %+v", approval)
	}
	for name, body := range map[string]string{
		"unknown field":  strings.TrimSuffix(validApprovalJSON, "}") + `,"extra":true}`,
		"missing field":  `{"policy_version":"p","terms_version":"t","privacy_version":"p","deletion_confirmation":"none","approved_at":"2026-12-20T10:00:00Z"}`,
		"bad time":       strings.Replace(validApprovalJSON, "2026-12-20T10:00:00Z", "yesterday", 1),
		"bad decision":   strings.Replace(validApprovalJSON, `"none"`, `"maybe"`, 1),
		"receipt design": strings.Replace(validApprovalJSON, `"none"`, `"pre_deletion_receipt"`, 1),
		"trailing data":  validApprovalJSON + `{}`,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := LoadApproval(writeApproval(t, body)); err == nil {
				t.Fatalf("LoadApproval accepted %s", name)
			}
		})
	}
	if _, err := LoadApproval(""); err == nil {
		t.Fatal("empty approval path accepted")
	}
}

func TestNewProductionGateRequiresFinalApprovedInputs(t *testing.T) {
	policy := testPolicy(t)
	approval := Approval{
		PolicyVersion: policy.Version, TermsVersion: "synthetic-terms-final-1",
		PrivacyVersion: "synthetic-privacy-final-1", DeletionConfirmation: DeletionConfirmationNone,
		ApprovedBy: "synthetic-owner", ApprovedAt: "2026-12-20T10:00:00Z",
	}
	legal := LegalStatus{
		TermsVersion: approval.TermsVersion, PrivacyVersion: approval.PrivacyVersion,
		TermsFinal: true, PrivacyFinal: true,
	}
	gate, err := NewProductionGate(policy, approval, legal)
	if err != nil {
		t.Fatalf("NewProductionGate: %v", err)
	}
	if !gate.Valid() || gate.PolicyVersion != policy.Version {
		t.Fatalf("gate = %+v valid=%v", gate, gate.Valid())
	}

	cases := []struct {
		name   string
		mutate func(*Approval, *LegalStatus, *Policy)
	}{
		{"provisional policy", func(_ *Approval, _ *LegalStatus, p *Policy) { p.Version = "provisional-1" }},
		{"provisional approval", func(a *Approval, _ *LegalStatus, _ *Policy) { a.PolicyVersion = "unreviewed-policy" }},
		{"policy mismatch", func(a *Approval, _ *LegalStatus, _ *Policy) { a.PolicyVersion = "other" }},
		{"terms not final", func(_ *Approval, l *LegalStatus, _ *Policy) { l.TermsFinal = false }},
		{"privacy not final", func(_ *Approval, l *LegalStatus, _ *Policy) { l.PrivacyFinal = false }},
		{"terms mismatch", func(a *Approval, _ *LegalStatus, _ *Policy) { a.TermsVersion = "other" }},
		{"privacy mismatch", func(a *Approval, _ *LegalStatus, _ *Policy) { a.PrivacyVersion = "other" }},
		{"receipt not implemented", func(a *Approval, _ *LegalStatus, _ *Policy) {
			a.DeletionConfirmation = DeletionConfirmationPreDeletionReceipt
		}},
		{"encrypted recipient not implemented", func(a *Approval, _ *LegalStatus, _ *Policy) {
			a.DeletionConfirmation = DeletionConfirmationEncryptedRecipient
		}},
		{"unknown decision", func(a *Approval, _ *LegalStatus, _ *Policy) { a.DeletionConfirmation = "maybe" }},
		{"missing approver", func(a *Approval, _ *LegalStatus, _ *Policy) { a.ApprovedBy = "" }},
		{"bad approved at", func(a *Approval, _ *LegalStatus, _ *Policy) { a.ApprovedAt = "yesterday" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := policy
			a := approval
			l := legal
			tc.mutate(&a, &l, &p)
			if _, err := NewProductionGate(p, a, l); err == nil {
				t.Fatalf("gate accepted %s", tc.name)
			}
		})
	}
}

func TestServiceGateMismatchRefusesAndMatchingGateAllowsEveryOperation(t *testing.T) {
	f := newFixture(t)
	f.svc.Gate = &ProductionGate{
		PolicyVersion: "other-policy", TermsVersion: "terms", PrivacyVersion: "privacy",
		DeletionConfirmation: DeletionConfirmationNone,
	}
	ctx := context.Background()
	if _, _, err := f.svc.Export(ctx, f.user.ID); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("export with mismatched gate err = %v", err)
	}
	if _, err := f.svc.Plan(ctx, f.user.ID); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("plan with mismatched gate err = %v", err)
	}
	if _, err := f.svc.RunRetention(ctx, "operator", "synthetic"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("retention with mismatched gate err = %v", err)
	}
	if _, err := f.svc.ProcessDeletions(ctx, 10); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("deletion worker with mismatched gate err = %v", err)
	}
	// A matching gate restores the same behavior without changing the policy.
	f.svc.Gate = &ProductionGate{
		PolicyVersion: f.svc.Policy.Version, TermsVersion: "terms", PrivacyVersion: "privacy",
		DeletionConfirmation: DeletionConfirmationNone,
	}
	if _, err := f.svc.Plan(ctx, f.user.ID); err != nil {
		t.Fatalf("plan with matching gate err = %v", err)
	}
	if _, _, err := f.svc.Export(ctx, f.user.ID); err != nil {
		t.Fatalf("export with matching gate err = %v", err)
	}
	if _, err := f.svc.RunRetention(ctx, "operator", "synthetic approved gate"); err != nil {
		t.Fatalf("retention with matching gate err = %v", err)
	}
	if _, err := f.svc.ProcessDeletions(ctx, 10); err != nil {
		t.Fatalf("deletion worker with matching gate err = %v", err)
	}
}
