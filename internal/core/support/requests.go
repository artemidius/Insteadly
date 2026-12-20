package support

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

const (
	supportRequestListLimit = 100
	supportEvidenceMaxRunes = 500
)

// RequestInput is an authenticated owner's support request. Message may be empty; the
// category is a fixed safe code and the idempotency key makes the receipt durable across
// retries.
type RequestInput struct {
	UserID         domain.UserID
	Category       string
	Message        string
	IdempotencyKey string
}

// OperatorRequestInput records an email/post request verified by an active operator.
// Source must be email or post and Evidence is the operator's reference, not message copy.
type OperatorRequestInput struct {
	ActorID        domain.UserID
	UserID         domain.UserID
	Category       string
	Message        string
	Source         string
	Evidence       string
	IdempotencyKey string
}

// RequestStatusInput is an active operator's status action with a fixed safe reason code.
type RequestStatusInput struct {
	ActorID    domain.UserID
	RequestID  string
	Status     string
	ReasonCode string
}

// RequestView is the owner's own support request; only this view includes the message.
type RequestView struct {
	ID               string     `json:"id"`
	ReceiptReference string     `json:"receipt_reference"`
	Category         string     `json:"category"`
	Status           string     `json:"status"`
	Source           string     `json:"source"`
	Message          string     `json:"message,omitempty"`
	HasMessage       bool       `json:"has_message"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
	ClosedAt         *time.Time `json:"closed_at,omitempty"`
	LastReasonCode   string     `json:"last_reason_code,omitempty"`
}

// RequestMetadataView is the staff queue projection. It never includes the message or
// operator evidence.
type RequestMetadataView struct {
	ID               string     `json:"id"`
	ReceiptReference string     `json:"receipt_reference"`
	Category         string     `json:"category"`
	Status           string     `json:"status"`
	Source           string     `json:"source"`
	HasMessage       bool       `json:"has_message"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
	ClosedAt         *time.Time `json:"closed_at,omitempty"`
	LastReasonCode   string     `json:"last_reason_code,omitempty"`
}

// RequestMessageView is message content returned only through a scoped grant.
type RequestMessageView struct {
	ID         string `json:"id"`
	Message    string `json:"message"`
	HasMessage bool   `json:"has_message"`
}

func validSupportCategory(category string) bool {
	switch category {
	case domain.SupportCategoryAccount, domain.SupportCategoryCall, domain.SupportCategoryCredits,
		domain.SupportCategoryTechnical, domain.SupportCategoryPrivacy, domain.SupportCategoryOther:
		return true
	}
	return false
}

func validateSupportMessage(message string) (string, error) {
	message = strings.TrimSpace(message)
	if !utf8.ValidString(message) || utf8.RuneCountInString(message) > domain.SupportMessageMaxRunes {
		return "", ports.ErrInvalidInput
	}
	for _, r := range message {
		if (r < 0x20 && r != '\n' && r != '\t' && r != '\r') || r == 0x7f {
			return "", ports.ErrInvalidInput
		}
	}
	return message, nil
}

func validateSupportIdempotencyKey(key string) (string, error) {
	key = strings.TrimSpace(key)
	if key == "" || len(key) > domain.SupportIdempotencyKeyMaxSize {
		return "", ports.ErrInvalidInput
	}
	return key, nil
}

func validateSupportEvidence(evidence string) (string, error) {
	evidence = strings.TrimSpace(evidence)
	if evidence == "" || utf8.RuneCountInString(evidence) > supportEvidenceMaxRunes {
		return "", ports.ErrInvalidInput
	}
	if strings.IndexFunc(evidence, func(r rune) bool { return r < 0x20 || r == 0x7f }) >= 0 {
		return "", ports.ErrInvalidInput
	}
	return evidence, nil
}

func requestToView(req domain.SupportRequest) RequestView {
	return RequestView{
		ID: req.ID, ReceiptReference: req.ReceiptReference, Category: req.Category,
		Status: req.Status, Source: req.Source, Message: req.Message,
		HasMessage: req.Message != "", CreatedAt: req.CreatedAt, UpdatedAt: req.UpdatedAt,
		ClosedAt: req.ClosedAt, LastReasonCode: req.LastReasonCode,
	}
}

func requestToMetadataView(req domain.SupportRequest) RequestMetadataView {
	return RequestMetadataView{
		ID: req.ID, ReceiptReference: req.ReceiptReference, Category: req.Category,
		Status: req.Status, Source: req.Source, HasMessage: req.Message != "",
		CreatedAt: req.CreatedAt, UpdatedAt: req.UpdatedAt, ClosedAt: req.ClosedAt,
		LastReasonCode: req.LastReasonCode,
	}
}

func metadataToView(meta domain.SupportRequestMetadata) RequestMetadataView {
	return RequestMetadataView{
		ID: meta.ID, ReceiptReference: meta.ReceiptReference, Category: meta.Category,
		Status: meta.Status, Source: meta.Source, HasMessage: meta.HasMessage,
		CreatedAt: meta.CreatedAt, UpdatedAt: meta.UpdatedAt, ClosedAt: meta.ClosedAt,
		LastReasonCode: meta.LastReasonCode,
	}
}

// SubmitRequest creates the owner's durable support request and receipt. A duplicate
// idempotency key returns the same receipt without creating a second request.
func (s *Service) SubmitRequest(ctx context.Context, in RequestInput) (RequestView, bool, error) {
	if s == nil || s.Store == nil {
		return RequestView{}, false, ErrUnavailable
	}
	if in.UserID == "" || !validSupportCategory(strings.TrimSpace(in.Category)) {
		return RequestView{}, false, ports.ErrInvalidInput
	}
	message, err := validateSupportMessage(in.Message)
	if err != nil {
		return RequestView{}, false, err
	}
	key, err := validateSupportIdempotencyKey(in.IdempotencyKey)
	if err != nil {
		return RequestView{}, false, err
	}
	now := s.now()
	request := domain.SupportRequest{
		ID: domain.NewSupportRequestID(), UserID: in.UserID,
		ReceiptReference: domain.NewSupportRequestReceiptReference(),
		Category:         strings.TrimSpace(in.Category), Message: message,
		Source: domain.SupportRequestSourceAccount, Status: domain.SupportRequestStatusReceived,
		IdempotencyKey: key, CreatedAt: now, UpdatedAt: now,
		LastActor: string(in.UserID), LastReasonCode: domain.SupportReasonSubmitted,
	}
	event := domain.SupportRequestEvent{
		ID: domain.NewSupportRequestEventID(), RequestID: request.ID, UserID: in.UserID,
		Actor: string(in.UserID), ActorKind: "owner", Action: "submitted",
		ReasonCode: domain.SupportReasonSubmitted, CreatedAt: now,
	}
	saved, duplicate, err := s.Store.CreateSupportRequest(ctx, request, event)
	if err != nil {
		return RequestView{}, false, err
	}
	return requestToView(saved), duplicate, nil
}

// Requests returns the owner's own requests with their messages, newest first.
func (s *Service) Requests(ctx context.Context, userID domain.UserID) ([]RequestView, error) {
	if s == nil || s.Store == nil {
		return nil, ErrUnavailable
	}
	if userID == "" {
		return nil, ports.ErrInvalidInput
	}
	requests, err := s.Store.ListSupportRequestsForUser(ctx, userID, supportRequestListLimit)
	if err != nil {
		return nil, err
	}
	views := make([]RequestView, 0, len(requests))
	for _, req := range requests {
		views = append(views, requestToView(req))
	}
	return views, nil
}

// RecordOperatorRequest records an email/post request received at the public contact.
// The actor must be an active operator, the target user must exist and the source/evidence
// are required. It never sends email and never writes message content to audit metadata.
func (s *Service) RecordOperatorRequest(ctx context.Context, in OperatorRequestInput) (RequestMetadataView, bool, error) {
	if s == nil || s.Store == nil {
		return RequestMetadataView{}, false, ErrUnavailable
	}
	op, err := s.requireOperator(ctx, in.ActorID)
	if err != nil {
		return RequestMetadataView{}, false, s.operatorReadDenied(ctx, in.ActorID, "support.request.intake", domain.SupportSubjectSupportRequest, "", err)
	}
	if in.UserID == "" || !validSupportCategory(strings.TrimSpace(in.Category)) {
		return RequestMetadataView{}, false, ports.ErrInvalidInput
	}
	if in.Source != domain.SupportRequestSourceEmail && in.Source != domain.SupportRequestSourcePost {
		return RequestMetadataView{}, false, ports.ErrInvalidInput
	}
	evidence, err := validateSupportEvidence(in.Evidence)
	if err != nil {
		return RequestMetadataView{}, false, err
	}
	message, err := validateSupportMessage(in.Message)
	if err != nil {
		return RequestMetadataView{}, false, err
	}
	key, err := validateSupportIdempotencyKey(in.IdempotencyKey)
	if err != nil {
		return RequestMetadataView{}, false, err
	}
	if s.Users == nil {
		return RequestMetadataView{}, false, ErrUnavailable
	}
	if _, err := s.Users.GetUser(ctx, in.UserID); err != nil {
		return RequestMetadataView{}, false, err
	}
	now := s.now()
	request := domain.SupportRequest{
		ID: domain.NewSupportRequestID(), UserID: in.UserID,
		ReceiptReference: domain.NewSupportRequestReceiptReference(),
		Category:         strings.TrimSpace(in.Category), Message: message,
		Source: in.Source, SourceEvidence: evidence, Status: domain.SupportRequestStatusReceived,
		IdempotencyKey: key, CreatedAt: now, UpdatedAt: now,
		LastActor: string(in.ActorID), LastReasonCode: domain.SupportReasonOperatorIntake,
	}
	event := domain.SupportRequestEvent{
		ID: domain.NewSupportRequestEventID(), RequestID: request.ID, UserID: in.UserID,
		Actor: string(in.ActorID), ActorKind: "operator", Action: "recorded",
		ReasonCode: domain.SupportReasonOperatorIntake, CreatedAt: now,
	}
	audit := domain.OperatorAuditEvent{
		ID: domain.NewOperatorAuditID(), OccurredAt: now, ActorKind: "operator",
		ActorUserID: in.ActorID, ActorRole: op.Role, Action: "support.request.intake",
		SubjectType: domain.SupportSubjectSupportRequest, SubjectID: request.ID,
		Outcome: "allowed", ReasonCode: domain.SupportReasonOperatorIntake,
	}
	saved, duplicate, err := s.Store.CreateSupportRequestWithAudit(ctx, request, event, audit)
	if err != nil {
		return RequestMetadataView{}, false, err
	}
	s.observeSupportAudit(audit.Action, audit.Outcome)
	return requestToMetadataView(saved), duplicate, nil
}

// Queue lists support-request metadata for an active operator. It is audited and never
// returns message content or operator evidence.
func (s *Service) Queue(ctx context.Context, actorID domain.UserID, limit int, cursor string) ([]RequestMetadataView, string, error) {
	if s == nil || s.Store == nil {
		return nil, "", ErrUnavailable
	}
	if _, err := s.requireOperator(ctx, actorID); err != nil {
		return nil, "", s.operatorReadDenied(ctx, actorID, "support.request.queue.read", domain.SupportSubjectSupportRequest, "", err)
	}
	if limit <= 0 || limit > supportRequestListLimit {
		limit = 50
	}
	metas, next, err := s.Store.ListSupportRequestMetadata(ctx, limit, cursor)
	if err != nil {
		return nil, "", err
	}
	views := make([]RequestMetadataView, 0, len(metas))
	for _, meta := range metas {
		views = append(views, metadataToView(meta))
	}
	if err := s.appendAudit(ctx, auditEvent{
		ActorID: actorID, Action: "support.request.queue.read",
		SubjectType: domain.SupportSubjectSupportRequest, Outcome: "allowed",
		ReasonCode: "operator_active", Metadata: map[string]any{"request_count": len(views)},
	}); err != nil {
		return nil, "", err
	}
	return views, next, nil
}

// QueueRequest returns one support-request metadata projection to an active operator.
func (s *Service) QueueRequest(ctx context.Context, actorID domain.UserID, subjectID string) (RequestMetadataView, error) {
	action := "support.request.read"
	if _, err := s.requireOperator(ctx, actorID); err != nil {
		return RequestMetadataView{}, s.operatorReadDenied(ctx, actorID, action, domain.SupportSubjectSupportRequest, subjectID, err)
	}
	meta, err := s.Store.GetSupportRequestMetadata(ctx, subjectID)
	if err != nil {
		if errors.Is(err, ports.ErrNotFound) {
			if err := s.appendAudit(ctx, auditEvent{
				ActorID: actorID, Action: action, SubjectType: domain.SupportSubjectSupportRequest,
				SubjectID: subjectID, Outcome: "denied", ReasonCode: "subject_not_found",
			}); err != nil {
				return RequestMetadataView{}, err
			}
			return RequestMetadataView{}, ErrDenied
		}
		return RequestMetadataView{}, err
	}
	if err := s.appendAudit(ctx, auditEvent{
		ActorID: actorID, Action: action, SubjectType: domain.SupportSubjectSupportRequest,
		SubjectID: subjectID, Outcome: "allowed", ReasonCode: "operator_active",
	}); err != nil {
		return RequestMetadataView{}, err
	}
	return metadataToView(meta), nil
}

// QueueRequestMessage returns message content only with an active support_request/message
// grant for a different staff actor. The allowed or denied read is audited and fails
// closed if the audit cannot be written.
func (s *Service) QueueRequestMessage(ctx context.Context, actorID domain.UserID, subjectID string) (RequestMessageView, error) {
	action := "support.request.message.read"
	grant, err := s.authorize(ctx, actorID, domain.SupportSubjectSupportRequest, subjectID, action, []string{domain.SupportScopeMessage})
	if err != nil {
		return RequestMessageView{}, err
	}
	if _, err := s.resolveOwner(ctx, actorID, domain.SupportSubjectSupportRequest, subjectID, action, grant); err != nil {
		return RequestMessageView{}, err
	}
	message, err := s.Store.GetSupportRequestMessage(ctx, subjectID)
	if err != nil {
		if errors.Is(err, ports.ErrNotFound) {
			return RequestMessageView{}, s.deny(ctx, actorID, grant, action, domain.SupportSubjectSupportRequest, subjectID, "subject_not_found")
		}
		return RequestMessageView{}, err
	}
	if err := s.appendAudit(ctx, auditEvent{
		ActorID: actorID, Action: action, SubjectType: domain.SupportSubjectSupportRequest,
		SubjectID: subjectID, GrantID: grant.ID, Outcome: "allowed", ReasonCode: "granted",
		Metadata: map[string]any{"message_present": message != ""},
	}); err != nil {
		return RequestMessageView{}, err
	}
	return RequestMessageView{ID: subjectID, Message: message, HasMessage: message != ""}, nil
}

func validRequestStatusReason(status, reason string) bool {
	switch status {
	case domain.SupportRequestStatusUnderReview:
		return reason == domain.SupportReasonTriage
	case domain.SupportRequestStatusResolved:
		return reason == domain.SupportReasonHandled
	case domain.SupportRequestStatusClosed:
		switch reason {
		case domain.SupportReasonDuplicate, domain.SupportReasonWithdrawn,
			domain.SupportReasonNoResponse, domain.SupportReasonSpam:
			return true
		}
	}
	return false
}

func requestStatusTransitionAllowed(from, to string) bool {
	switch from {
	case domain.SupportRequestStatusReceived:
		return to == domain.SupportRequestStatusUnderReview || to == domain.SupportRequestStatusResolved ||
			to == domain.SupportRequestStatusClosed
	case domain.SupportRequestStatusUnderReview:
		return to == domain.SupportRequestStatusResolved || to == domain.SupportRequestStatusClosed
	case domain.SupportRequestStatusResolved:
		return to == domain.SupportRequestStatusClosed
	}
	return false
}

// UpdateRequestStatus applies an active operator's status action with a safe reason code.
// The transition is checked against the stored status and audited; there is no free-text
// note and no customer reply path.
func (s *Service) UpdateRequestStatus(ctx context.Context, in RequestStatusInput) (RequestMetadataView, error) {
	if s == nil || s.Store == nil {
		return RequestMetadataView{}, ErrUnavailable
	}
	action := "support.request.status"
	op, err := s.requireOperator(ctx, in.ActorID)
	if err != nil {
		return RequestMetadataView{}, s.operatorReadDenied(ctx, in.ActorID, action, domain.SupportSubjectSupportRequest, in.RequestID, err)
	}
	if strings.TrimSpace(in.RequestID) == "" || !validRequestStatusReason(in.Status, in.ReasonCode) {
		return RequestMetadataView{}, ports.ErrInvalidInput
	}
	current, err := s.Store.GetSupportRequestMetadata(ctx, in.RequestID)
	if err != nil {
		if errors.Is(err, ports.ErrNotFound) {
			if err := s.appendAudit(ctx, auditEvent{
				ActorID: in.ActorID, Action: action, SubjectType: domain.SupportSubjectSupportRequest,
				SubjectID: in.RequestID, Outcome: "denied", ReasonCode: "subject_not_found",
			}); err != nil {
				return RequestMetadataView{}, err
			}
			return RequestMetadataView{}, ErrDenied
		}
		return RequestMetadataView{}, err
	}
	if !requestStatusTransitionAllowed(current.Status, in.Status) {
		if err := s.appendAudit(ctx, auditEvent{
			ActorID: in.ActorID, Action: action, SubjectType: domain.SupportSubjectSupportRequest,
			SubjectID: in.RequestID, Outcome: "denied", ReasonCode: "invalid_transition",
		}); err != nil {
			return RequestMetadataView{}, err
		}
		return RequestMetadataView{}, ports.ErrConflict
	}
	now := s.now()
	var closedAt *time.Time
	if in.Status == domain.SupportRequestStatusClosed {
		closedAt = &now
	}
	event := domain.SupportRequestEvent{
		ID: domain.NewSupportRequestEventID(), RequestID: in.RequestID, UserID: current.UserID,
		Actor: string(in.ActorID), ActorKind: "operator", Action: "status_changed",
		ReasonCode: in.ReasonCode, CreatedAt: now,
	}
	audit := domain.OperatorAuditEvent{
		ID: domain.NewOperatorAuditID(), OccurredAt: now, ActorKind: "operator",
		ActorUserID: in.ActorID, ActorRole: op.Role, Action: action,
		SubjectType: domain.SupportSubjectSupportRequest, SubjectID: in.RequestID,
		Outcome: "allowed", ReasonCode: in.ReasonCode,
	}
	if err := s.Store.TransitionSupportRequestWithAudit(ctx, in.RequestID, []string{current.Status},
		in.Status, in.ReasonCode, string(in.ActorID), now, closedAt, event, audit); err != nil {
		if errors.Is(err, ports.ErrConflict) || errors.Is(err, ports.ErrNotFound) {
			if auditErr := s.appendAudit(ctx, auditEvent{
				ActorID: in.ActorID, Action: action, SubjectType: domain.SupportSubjectSupportRequest,
				SubjectID: in.RequestID, Outcome: "denied", ReasonCode: "invalid_transition",
			}); auditErr != nil {
				return RequestMetadataView{}, auditErr
			}
			if errors.Is(err, ports.ErrNotFound) {
				return RequestMetadataView{}, ErrDenied
			}
			return RequestMetadataView{}, ports.ErrConflict
		}
		return RequestMetadataView{}, err
	}
	s.observeSupportAudit(audit.Action, audit.Outcome)
	updated := current
	updated.Status = in.Status
	updated.UpdatedAt = now
	updated.ClosedAt = closedAt
	updated.LastReasonCode = in.ReasonCode
	return metadataToView(updated), nil
}
