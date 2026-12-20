package credits

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/artemidius/insteadly/internal/core/launch"
)

// WithdrawalCalculationVersion names the deterministic integer rule implemented by this
// code: the unused share is floor(captured gross * unused / granted), capped by the
// remaining unrefunded gross. The rule and its rounding remain a counsel/accountant gate;
// the approval record must name this exact version before the function is exposed.
const WithdrawalCalculationVersion = launch.SupportedWithdrawalCalculationVersion

// WithdrawalApproval is the explicit owner/counsel approval record that unlocks the
// withdrawal workflow. It is an input file, not a default: no approval file means the
// route, UI and operator commands stay closed. It records a decision; the code does not
// derive legal approval from configuration.
type WithdrawalApproval struct {
	PolicyVersion      string `json:"policy_version"`
	TermsVersion       string `json:"terms_version"`
	CalculationVersion string `json:"calculation_version"`
	WindowDays         int    `json:"withdrawal_window_days"`
	ApprovedBy         string `json:"approved_by"`
	ApprovedAt         string `json:"approved_at"`
}

// WithdrawalGate is the in-memory, trusted gate for the withdrawal workflow. Only the
// composition root builds it after checking the approved record against final published
// legal documents; the service and HTTP layer only ask whether it is open.
type WithdrawalGate struct {
	PolicyVersion      string
	TermsVersion       string
	WindowDays         int
	CalculationVersion string
	// Temporary marks the Stage 7F owner-authorized temporary path. The final 7C gate
	// leaves it false and nothing about the final approval path changes.
	Temporary bool
	// CounselReviewed must stay false for the temporary gate; it is not a counsel claim.
	CounselReviewed bool
}

// Valid reports whether every required approval field is present. The caller must also
// have matched the versions against the final published documents.
func (g *WithdrawalGate) Valid() bool {
	if g == nil {
		return false
	}
	return strings.TrimSpace(g.PolicyVersion) != "" &&
		strings.TrimSpace(g.TermsVersion) != "" &&
		g.WindowDays > 0 &&
		g.CalculationVersion == WithdrawalCalculationVersion &&
		(!g.Temporary || !g.CounselReviewed)
}

// WithdrawalsOpen reports whether the legal gate is open for this service.
func (s *Service) WithdrawalsOpen() bool {
	return s != nil && s.Withdrawals != nil && s.Withdrawals.Valid()
}

// LoadWithdrawalApproval reads the explicit approval record with strict JSON. Unknown
// fields, missing values and unparseable timestamps fail closed.
func LoadWithdrawalApproval(path string) (WithdrawalApproval, error) {
	if strings.TrimSpace(path) == "" {
		return WithdrawalApproval{}, errors.New("withdrawal approval file is required")
	}
	f, err := os.Open(path)
	if err != nil {
		return WithdrawalApproval{}, fmt.Errorf("withdrawal approval file: %w", err)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 64<<10))
	if err != nil {
		return WithdrawalApproval{}, fmt.Errorf("withdrawal approval file: %w", err)
	}
	if len(data) == 0 {
		return WithdrawalApproval{}, errors.New("withdrawal approval file is empty")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var approval WithdrawalApproval
	if err := dec.Decode(&approval); err != nil {
		return WithdrawalApproval{}, fmt.Errorf("withdrawal approval file: %w", err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return WithdrawalApproval{}, errors.New("withdrawal approval file has trailing content")
	}
	approval.PolicyVersion = strings.TrimSpace(approval.PolicyVersion)
	approval.TermsVersion = strings.TrimSpace(approval.TermsVersion)
	approval.CalculationVersion = strings.TrimSpace(approval.CalculationVersion)
	approval.ApprovedBy = strings.TrimSpace(approval.ApprovedBy)
	approval.ApprovedAt = strings.TrimSpace(approval.ApprovedAt)
	if approval.PolicyVersion == "" || approval.TermsVersion == "" || approval.ApprovedBy == "" {
		return WithdrawalApproval{}, errors.New("withdrawal approval file: policy_version, terms_version and approved_by are required")
	}
	if approval.CalculationVersion != WithdrawalCalculationVersion {
		return WithdrawalApproval{}, fmt.Errorf("withdrawal approval file: unsupported calculation_version %q", approval.CalculationVersion)
	}
	if approval.WindowDays <= 0 {
		return WithdrawalApproval{}, errors.New("withdrawal approval file: withdrawal_window_days must be positive")
	}
	if _, err := time.Parse(time.RFC3339, approval.ApprovedAt); err != nil {
		return WithdrawalApproval{}, errors.New("withdrawal approval file: approved_at must be an RFC3339 instant")
	}
	return approval, nil
}

// NewWithdrawalGate validates the approval record against the final published policy
// and terms versions. Any mismatch or non-final document refuses to open the gate.
func NewWithdrawalGate(approval WithdrawalApproval, policyVersion, termsVersion string, policyFinal, termsFinal bool) (*WithdrawalGate, error) {
	if !policyFinal || !termsFinal {
		return nil, errors.New("withdrawal gate: published refund/withdrawal policy and terms are not final")
	}
	if strings.TrimSpace(approval.PolicyVersion) == "" ||
		approval.PolicyVersion != strings.TrimSpace(policyVersion) {
		return nil, errors.New("withdrawal gate: approval policy_version does not match the published policy")
	}
	if strings.TrimSpace(approval.TermsVersion) == "" ||
		approval.TermsVersion != strings.TrimSpace(termsVersion) {
		return nil, errors.New("withdrawal gate: approval terms_version does not match the published terms")
	}
	if approval.CalculationVersion != WithdrawalCalculationVersion {
		return nil, errors.New("withdrawal gate: unsupported calculation_version")
	}
	if approval.WindowDays <= 0 {
		return nil, errors.New("withdrawal gate: withdrawal_window_days must be positive")
	}
	return &WithdrawalGate{
		PolicyVersion:      approval.PolicyVersion,
		TermsVersion:       approval.TermsVersion,
		WindowDays:         approval.WindowDays,
		CalculationVersion: approval.CalculationVersion,
	}, nil
}

// TemporaryWithdrawalApproval is the temporary withdrawal coverage taken from the
// version-pinned owner launch authorization. It is a separate record from the final
// WithdrawalApproval and cannot open the final gate. The owner/time are the launch
// authorization's owner/authorized_at, so there is no second invented approval record.
type TemporaryWithdrawalApproval struct {
	PolicyVersion      string
	TermsVersion       string
	CalculationVersion string
	WindowDays         int
	ApprovedBy         string
	ApprovedAt         string
	CounselReviewed    bool
}

// NewTemporaryWithdrawalGate validates the temporary coverage against the published
// temporary policy and terms versions. It requires non-final documents (final documents
// belong to the separate final gate), the supported calculation version and exactly the
// policy's structured window. The resulting gate is explicit about being temporary and
// not counsel-reviewed.
func NewTemporaryWithdrawalGate(approval TemporaryWithdrawalApproval, policyVersion, termsVersion string, policyWindowDays int, policyFinal, termsFinal bool) (*WithdrawalGate, error) {
	if approval.CounselReviewed {
		return nil, errors.New("temporary withdrawal gate: counsel_reviewed must be false")
	}
	if strings.TrimSpace(approval.ApprovedBy) == "" {
		return nil, errors.New("temporary withdrawal gate: owner is required")
	}
	if _, err := time.Parse(time.RFC3339, strings.TrimSpace(approval.ApprovedAt)); err != nil {
		return nil, errors.New("temporary withdrawal gate: authorization time must be an RFC3339 instant")
	}
	if policyFinal || termsFinal {
		return nil, errors.New("temporary withdrawal gate: final published policy or terms must use the final gate")
	}
	if strings.TrimSpace(approval.PolicyVersion) == "" || approval.PolicyVersion != strings.TrimSpace(policyVersion) {
		return nil, errors.New("temporary withdrawal gate: authorization policy_version does not match the published policy")
	}
	if strings.TrimSpace(approval.TermsVersion) == "" || approval.TermsVersion != strings.TrimSpace(termsVersion) {
		return nil, errors.New("temporary withdrawal gate: authorization terms_version does not match the published terms")
	}
	if approval.CalculationVersion != WithdrawalCalculationVersion {
		return nil, errors.New("temporary withdrawal gate: unsupported calculation_version")
	}
	if policyWindowDays <= 0 {
		return nil, errors.New("temporary withdrawal gate: published policy withdrawal window is missing")
	}
	if approval.WindowDays <= 0 || approval.WindowDays != policyWindowDays {
		return nil, errors.New("temporary withdrawal gate: withdrawal_window_days does not match the published policy")
	}
	return &WithdrawalGate{
		PolicyVersion:      approval.PolicyVersion,
		TermsVersion:       approval.TermsVersion,
		WindowDays:         approval.WindowDays,
		CalculationVersion: approval.CalculationVersion,
		Temporary:          true,
		CounselReviewed:    false,
	}, nil
}
