package notifications

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
)

// Approval is the explicit owner/counsel approval record that unlocks production
// notifications. It is an input artifact, never a default: without it the production
// path stays closed. The record names the exact policy, template and confirmation
// catalog versions plus the final legal document versions it was approved against.
type Approval struct {
	PolicyVersion              string `json:"policy_version"`
	TemplatesVersion           string `json:"templates_version"`
	ConfirmationCatalogVersion string `json:"confirmation_catalog_version"`
	TermsVersion               string `json:"terms_version"`
	PrivacyVersion             string `json:"privacy_version"`
	ApprovedBy                 string `json:"approved_by"`
	ApprovedAt                 string `json:"approved_at"`
}

// LegalStatus is the read-only final legal-document state supplied by the 7A legal
// gate. The caller must have verified that the 7A production legal gate ran; this
// record only carries the version match for the notification approval.
type LegalStatus struct {
	TermsVersion   string
	PrivacyVersion string
	TermsFinal     bool
	PrivacyFinal   bool
}

// ProductionGate is the in-memory trusted gate. Only the composition root builds it
// after loading the final policy, approval record and final legal versions.
type ProductionGate struct {
	PolicyVersion              string
	TemplatesVersion           string
	ConfirmationCatalogVersion string
}

// Valid reports whether the gate was constructed by NewProductionGate.
func (g *ProductionGate) Valid() bool {
	return g != nil && strings.TrimSpace(g.PolicyVersion) != "" &&
		strings.TrimSpace(g.TemplatesVersion) != "" &&
		strings.TrimSpace(g.ConfirmationCatalogVersion) != ""
}

// LoadApproval reads the explicit approval record with strict JSON. Unknown fields,
// missing values and unparseable timestamps fail closed.
func LoadApproval(path string) (Approval, error) {
	if strings.TrimSpace(path) == "" {
		return Approval{}, errors.New("notification approval file is required")
	}
	f, err := os.Open(path)
	if err != nil {
		return Approval{}, fmt.Errorf("notification approval file: %w", err)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 64<<10))
	if err != nil {
		return Approval{}, fmt.Errorf("notification approval file: %w", err)
	}
	if len(data) == 0 {
		return Approval{}, errors.New("notification approval file is empty")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var approval Approval
	if err := dec.Decode(&approval); err != nil {
		return Approval{}, fmt.Errorf("notification approval file: %w", err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return Approval{}, errors.New("notification approval file has trailing content")
	}
	approval.PolicyVersion = strings.TrimSpace(approval.PolicyVersion)
	approval.TemplatesVersion = strings.TrimSpace(approval.TemplatesVersion)
	approval.ConfirmationCatalogVersion = strings.TrimSpace(approval.ConfirmationCatalogVersion)
	approval.TermsVersion = strings.TrimSpace(approval.TermsVersion)
	approval.PrivacyVersion = strings.TrimSpace(approval.PrivacyVersion)
	approval.ApprovedBy = strings.TrimSpace(approval.ApprovedBy)
	approval.ApprovedAt = strings.TrimSpace(approval.ApprovedAt)
	if approval.PolicyVersion == "" || approval.TemplatesVersion == "" || approval.ConfirmationCatalogVersion == "" ||
		approval.TermsVersion == "" || approval.PrivacyVersion == "" || approval.ApprovedBy == "" {
		return Approval{}, errors.New("notification approval file: policy_version, templates_version, confirmation_catalog_version, terms_version, privacy_version and approved_by are required")
	}
	if _, err := time.Parse(time.RFC3339, approval.ApprovedAt); err != nil {
		return Approval{}, errors.New("notification approval file: approved_at must be an RFC3339 instant")
	}
	return approval, nil
}

func looksProvisional(value string) bool {
	lower := strings.ToLower(strings.TrimSpace(value))
	return strings.Contains(lower, "provisional") || strings.Contains(lower, "demo") || strings.Contains(lower, "unreviewed")
}

// NewProductionGate validates the approval record against the loaded policy, templates
// and final legal versions. Missing, provisional or mismatched inputs refuse to open it.
// This never replaces the 7A legal gate; it is an additional gate on top of it.
func NewProductionGate(policy Policy, approval Approval, legal LegalStatus) (*ProductionGate, error) {
	if !policy.Versioned() {
		return nil, errors.New("notification gate: policy is not the approved versioned policy shape")
	}
	if err := policy.ValidateConfirmations(); err != nil {
		return nil, fmt.Errorf("notification gate: %v", err)
	}
	for _, legacy := range []domain.NotificationKind{
		domain.NotificationCallOutcome, domain.NotificationCreditExpiring, domain.NotificationCreditExpired,
	} {
		if _, ok := policy.Categories[legacy]; !ok {
			return nil, errors.New("notification gate: versioned policy is missing a required category")
		}
	}
	for kind, category := range policy.Categories {
		template, ok := policy.Templates[kind]
		if !ok || strings.TrimSpace(template.Subject) == "" || strings.TrimSpace(template.Text) == "" {
			return nil, errors.New("notification gate: an approved template is missing for a policy category")
		}
		if template.Version != category.TemplateVersion {
			return nil, errors.New("notification gate: template version does not match its category")
		}
		switch category.Classification {
		case OptionalService:
			if !strings.Contains(template.Text, "{{unsubscribe_url}}") {
				return nil, errors.New("notification gate: optional template is missing the unsubscribe link")
			}
		case RequiredConfirmation:
			if strings.Contains(template.Text, "{{unsubscribe_url}}") {
				return nil, errors.New("notification gate: required template contains an unsubscribe link")
			}
		default:
			return nil, errors.New("notification gate: unknown category classification")
		}
	}
	if len(policy.Templates) != len(policy.Categories) {
		return nil, errors.New("notification gate: approved template set does not match the category set")
	}
	if looksProvisional(policy.Version) || looksProvisional(policy.TemplatesVersion) ||
		looksProvisional(policy.ConfirmationCatalogVersion) || looksProvisional(approval.PolicyVersion) ||
		looksProvisional(approval.TemplatesVersion) || looksProvisional(approval.ConfirmationCatalogVersion) {
		return nil, errors.New("notification gate: provisional policy, template or confirmation catalog version")
	}
	if approval.PolicyVersion != strings.TrimSpace(policy.Version) {
		return nil, errors.New("notification gate: approval policy_version does not match the loaded policy")
	}
	if approval.TemplatesVersion != strings.TrimSpace(policy.TemplatesVersion) {
		return nil, errors.New("notification gate: approval templates_version does not match the loaded templates")
	}
	if approval.ConfirmationCatalogVersion != strings.TrimSpace(policy.ConfirmationCatalogVersion) {
		return nil, errors.New("notification gate: approval confirmation_catalog_version does not match the confirmation catalog")
	}
	if !legal.TermsFinal || !legal.PrivacyFinal {
		return nil, errors.New("notification gate: terms and privacy documents are not final")
	}
	if approval.TermsVersion != strings.TrimSpace(legal.TermsVersion) {
		return nil, errors.New("notification gate: approval terms_version does not match the final terms")
	}
	if approval.PrivacyVersion != strings.TrimSpace(legal.PrivacyVersion) {
		return nil, errors.New("notification gate: approval privacy_version does not match the final privacy policy")
	}
	if approval.ApprovedBy == "" {
		return nil, errors.New("notification gate: approved_by is required")
	}
	if _, err := time.Parse(time.RFC3339, approval.ApprovedAt); err != nil {
		return nil, errors.New("notification gate: approved_at must be an RFC3339 instant")
	}
	return &ProductionGate{
		PolicyVersion: approval.PolicyVersion, TemplatesVersion: approval.TemplatesVersion,
		ConfirmationCatalogVersion: approval.ConfirmationCatalogVersion,
	}, nil
}
