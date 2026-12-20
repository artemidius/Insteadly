package dataprivacy

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
)

// Deletion confirmation decisions allowed by Decision 5 of the 7E plan. The safe
// default is no post-deletion email: the account email is scrubbed before the data
// worker runs, so no completion email may be promised or sent unless counsel approved a
// different design. Only the no-email decision is implemented in this stage; an
// approved receipt design needs its own reviewed template and trigger.
const (
	DeletionConfirmationNone               = "none"
	DeletionConfirmationPreDeletionReceipt = "pre_deletion_receipt"
	DeletionConfirmationEncryptedRecipient = "short_lived_encrypted_recipient"
	deletionConfirmationUnsupportedPrefix  = "retention gate: deletion confirmation decision %q is not implemented in this stage"
)

// Approval is the explicit owner/counsel approval record that unlocks production
// retention, account-deletion and export. It is an input artifact, never a compiled
// default. The record names the exact versioned policy plus the final legal document
// versions and deletion-confirmation decision it was approved against.
type Approval struct {
	PolicyVersion        string `json:"policy_version"`
	TermsVersion         string `json:"terms_version"`
	PrivacyVersion       string `json:"privacy_version"`
	DeletionConfirmation string `json:"deletion_confirmation"`
	ApprovedBy           string `json:"approved_by"`
	ApprovedAt           string `json:"approved_at"`
}

// LegalStatus is the read-only final legal-document state supplied by the 7A legal
// gate. The caller must have verified that the 7A production legal gate ran; this
// record only carries the version match for the retention approval.
type LegalStatus struct {
	TermsVersion   string
	PrivacyVersion string
	TermsFinal     bool
	PrivacyFinal   bool
}

// ProductionGate is the in-memory trusted gate. Only the composition root builds it
// after loading the final policy, approval record and final legal versions.
type ProductionGate struct {
	PolicyVersion        string
	TermsVersion         string
	PrivacyVersion       string
	DeletionConfirmation string
}

// Valid reports whether the gate was constructed by NewProductionGate.
func (g *ProductionGate) Valid() bool {
	return g != nil && strings.TrimSpace(g.PolicyVersion) != "" &&
		strings.TrimSpace(g.TermsVersion) != "" && strings.TrimSpace(g.PrivacyVersion) != "" &&
		g.DeletionConfirmation == DeletionConfirmationNone
}

// LoadApproval reads the explicit approval record with strict JSON. Unknown fields,
// missing values and unparseable timestamps fail closed.
func LoadApproval(path string) (Approval, error) {
	if strings.TrimSpace(path) == "" {
		return Approval{}, errors.New("retention approval file is required")
	}
	f, err := os.Open(path)
	if err != nil {
		return Approval{}, fmt.Errorf("retention approval file: %w", err)
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, 64<<10))
	if err != nil {
		return Approval{}, fmt.Errorf("retention approval file: %w", err)
	}
	if len(data) == 0 {
		return Approval{}, errors.New("retention approval file is empty")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var approval Approval
	if err := dec.Decode(&approval); err != nil {
		return Approval{}, fmt.Errorf("retention approval file: %w", err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return Approval{}, errors.New("retention approval file has trailing content")
	}
	approval.PolicyVersion = strings.TrimSpace(approval.PolicyVersion)
	approval.TermsVersion = strings.TrimSpace(approval.TermsVersion)
	approval.PrivacyVersion = strings.TrimSpace(approval.PrivacyVersion)
	approval.DeletionConfirmation = strings.TrimSpace(approval.DeletionConfirmation)
	approval.ApprovedBy = strings.TrimSpace(approval.ApprovedBy)
	approval.ApprovedAt = strings.TrimSpace(approval.ApprovedAt)
	if approval.PolicyVersion == "" || approval.TermsVersion == "" || approval.PrivacyVersion == "" ||
		approval.DeletionConfirmation == "" || approval.ApprovedBy == "" {
		return Approval{}, errors.New("retention approval file: policy_version, terms_version, privacy_version, deletion_confirmation and approved_by are required")
	}
	if err := validateDeletionConfirmation(approval.DeletionConfirmation); err != nil {
		return Approval{}, err
	}
	if _, err := time.Parse(time.RFC3339, approval.ApprovedAt); err != nil {
		return Approval{}, errors.New("retention approval file: approved_at must be an RFC3339 instant")
	}
	return approval, nil
}

func validateDeletionConfirmation(decision string) error {
	switch decision {
	case DeletionConfirmationNone:
		return nil
	case DeletionConfirmationPreDeletionReceipt, DeletionConfirmationEncryptedRecipient:
		return fmt.Errorf(deletionConfirmationUnsupportedPrefix, decision)
	default:
		return errors.New("retention approval file: deletion_confirmation must be none, pre_deletion_receipt or short_lived_encrypted_recipient")
	}
}

// NewProductionGate validates the approval record against the loaded policy and final
// legal versions. Missing, provisional or mismatched inputs refuse to open it. This
// never replaces the 7A legal gate; it is an additional gate on top of it.
func NewProductionGate(policy Policy, approval Approval, legal LegalStatus) (*ProductionGate, error) {
	version := strings.TrimSpace(policy.Version)
	if version == "" {
		return nil, errors.New("retention gate: policy version is required")
	}
	if looksProvisional(version) || looksProvisional(approval.PolicyVersion) {
		return nil, errors.New("retention gate: provisional policy version")
	}
	if approval.PolicyVersion != version {
		return nil, errors.New("retention gate: approval policy_version does not match the loaded policy")
	}
	if err := validateDeletionConfirmation(approval.DeletionConfirmation); err != nil {
		return nil, err
	}
	if !legal.TermsFinal || !legal.PrivacyFinal {
		return nil, errors.New("retention gate: terms and privacy documents are not final")
	}
	if approval.TermsVersion != strings.TrimSpace(legal.TermsVersion) {
		return nil, errors.New("retention gate: approval terms_version does not match the final terms")
	}
	if approval.PrivacyVersion != strings.TrimSpace(legal.PrivacyVersion) {
		return nil, errors.New("retention gate: approval privacy_version does not match the final privacy policy")
	}
	if approval.ApprovedBy == "" {
		return nil, errors.New("retention gate: approved_by is required")
	}
	if _, err := time.Parse(time.RFC3339, approval.ApprovedAt); err != nil {
		return nil, errors.New("retention gate: approved_at must be an RFC3339 instant")
	}
	return &ProductionGate{
		PolicyVersion: approval.PolicyVersion, TermsVersion: approval.TermsVersion,
		PrivacyVersion: approval.PrivacyVersion, DeletionConfirmation: approval.DeletionConfirmation,
	}, nil
}

func looksProvisional(value string) bool {
	lower := strings.ToLower(strings.TrimSpace(value))
	return strings.Contains(lower, "provisional") || strings.Contains(lower, "demo") ||
		strings.Contains(lower, "unreviewed")
}
