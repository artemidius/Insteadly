package support

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

// Notice is the explicitly versioned customer intake notice artifact. No customer copy
// is built into the code: without a loaded artifact the intake UI shows no notice, and
// production refuses unapproved/provisional artifacts.
type Notice struct {
	Version string `json:"version"`
	Status  string `json:"status"`
	Text    string `json:"text"`
}

// NoticeView is the safe owner-facing projection of the configured notice.
type NoticeView struct {
	Version string `json:"version"`
	Status  string `json:"status"`
	Text    string `json:"text"`
}

// LoadNotice reads a notice artifact with strict JSON and bounded size. Unknown fields,
// missing values and malformed content fail closed.
func LoadNotice(path string) (Notice, error) {
	if strings.TrimSpace(path) == "" {
		return Notice{}, errors.New("support notice file is required")
	}
	f, err := os.Open(path)
	if err != nil {
		return Notice{}, fmt.Errorf("support notice file: %w", err)
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, 64<<10))
	if err != nil {
		return Notice{}, fmt.Errorf("support notice file: %w", err)
	}
	if len(data) == 0 {
		return Notice{}, errors.New("support notice file is empty")
	}
	return ParseNotice(data)
}

// ParseNotice validates a notice JSON document.
func ParseNotice(data []byte) (Notice, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var notice Notice
	if err := dec.Decode(&notice); err != nil {
		return Notice{}, fmt.Errorf("support notice file: %w", err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return Notice{}, errors.New("support notice file has trailing content")
	}
	notice.Version = strings.TrimSpace(notice.Version)
	notice.Status = strings.TrimSpace(notice.Status)
	text, err := validateSupportMessage(notice.Text)
	if err != nil || text == "" {
		return Notice{}, errors.New("support notice: text is required and bounded")
	}
	notice.Text = text
	if notice.Version == "" {
		return Notice{}, errors.New("support notice: version is required")
	}
	switch notice.Status {
	case "provisional", "approved":
	default:
		return Notice{}, errors.New("support notice: status must be provisional or approved")
	}
	return notice, nil
}

func looksProvisional(value string) bool {
	lower := strings.ToLower(strings.TrimSpace(value))
	return strings.Contains(lower, "provisional") || strings.Contains(lower, "demo") ||
		strings.Contains(lower, "unreviewed")
}

// ProductionApproved reports whether the artifact is a final, approved notice. A
// provisional or unreviewed version is never production-approved.
func (n Notice) ProductionApproved() bool {
	return n.Status == "approved" && !looksProvisional(n.Version) &&
		strings.TrimSpace(n.Text) != "" && validateNoticeText(n.Text)
}

func validateNoticeText(text string) bool {
	if _, err := validateSupportMessage(text); err != nil {
		return false
	}
	return true
}

// IntakeNotice returns the configured owner-facing notice, or nil when no approved or
// provisional artifact is configured. The caller must not substitute default copy.
func (s *Service) IntakeNotice() *NoticeView {
	if s == nil || s.Notice == nil {
		return nil
	}
	if !validateNoticeText(s.Notice.Text) {
		return nil
	}
	return &NoticeView{Version: s.Notice.Version, Status: s.Notice.Status, Text: s.Notice.Text}
}
