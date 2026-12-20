package ports

import (
	"context"
	"errors"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
)

// NotificationChannels selects the channel rows created with an event. The event row
// itself is always recorded, even when both channels are off.
type NotificationChannels struct {
	InApp bool
	Email bool
}

// NotificationStore persists durable notification events, channel rows, preferences,
// email outbox state, suppressions and source watermarks. It has no API for message
// content and never stores a raw recipient address.
type NotificationStore interface {
	// EnqueueNotification atomically inserts the event (idempotent by dedupe key) and,
	// only when the event is new, the selected in-app/email rows. It reports whether the
	// event was created.
	EnqueueNotification(ctx context.Context, event domain.NotificationEvent, channels NotificationChannels) (bool, error)

	GetNotificationPreference(ctx context.Context, userID domain.UserID) (domain.NotificationPreference, bool, error)
	SaveNotificationPreference(ctx context.Context, pref domain.NotificationPreference) error
	ListInAppNotifications(ctx context.Context, userID domain.UserID, limit int, cursor string) ([]domain.InAppNotification, string, error)
	MarkInAppNotificationRead(ctx context.Context, userID domain.UserID, id string, now time.Time) (domain.InAppNotification, error)
	// ListNotificationEventsForUser is the owner-scoped read used by the data export.
	ListNotificationEventsForUser(ctx context.Context, userID domain.UserID, limit int) ([]domain.NotificationEvent, error)

	ClaimEmailOutbox(ctx context.Context, now, leaseUntil time.Time, owner string, limit, maxAttempts int) ([]domain.EmailOutboxItem, error)
	MarkEmailSent(ctx context.Context, id, owner, providerMessageID, recipientHash string, now time.Time) error
	MarkEmailRetry(ctx context.Context, id, owner, errorClass string, now time.Time, retryAt time.Time) error
	MarkEmailFailed(ctx context.Context, id, owner, errorClass string, now time.Time) error
	MarkEmailSuppressed(ctx context.Context, id, owner, reason string, now time.Time) error
	MarkEmailCancelled(ctx context.Context, id, owner string, now time.Time) error
	CancelPendingEmailsForUser(ctx context.Context, userID domain.UserID, now time.Time) (int, error)
	CancelPendingEmailsForUserKinds(ctx context.Context, userID domain.UserID, kinds []domain.NotificationKind, now time.Time) (int, error)
	FindEmailByProviderMessageID(ctx context.Context, providerMessageID string) (domain.EmailOutboxItem, bool, error)
	RecordEmailSuppression(ctx context.Context, suppression domain.EmailSuppression) error
	FindEmailSuppression(ctx context.Context, recipientHash string) (domain.EmailSuppression, bool, error)
	SuppressPendingEmailsByHash(ctx context.Context, recipientHash, reason string, now time.Time) (int, error)
	SuppressPendingEmailsForUser(ctx context.Context, userID domain.UserID, reason string, now time.Time) (int, error)
	RecordPendingEmailFeedback(ctx context.Context, providerMessageID, kind string, now time.Time) error
	GetPendingEmailFeedback(ctx context.Context, providerMessageID string) (domain.PendingEmailFeedback, bool, error)
	ListPendingEmailFeedback(ctx context.Context, afterProviderMessageID string, limit int) ([]domain.PendingEmailFeedback, error)
	DeletePendingEmailFeedback(ctx context.Context, providerMessageID string) error

	GetSourceWatermark(ctx context.Context, source string) (SourceWatermark, bool, error)
	InitSourceWatermark(ctx context.Context, source string, at time.Time) error
	SetSourceWatermark(ctx context.Context, source string, at time.Time, id string) error
	// SyncSourceEnablement atomically records whether a trigger is enabled and, on
	// first enablement or re-enablement after a disabled period, resets the trigger's
	// source watermark to now so the disabled period is never backfilled. The marker is
	// a source-state row, not user data.
	SyncSourceEnablement(ctx context.Context, marker, source string, enabled bool, now time.Time) error

	ClaimNotificationDispatchLease(ctx context.Context, owner string, now, until time.Time) (bool, error)
	ReleaseNotificationDispatchLease(ctx context.Context, owner string) error

	EmailOutboxCounts(ctx context.Context) (map[domain.EmailOutboxState]int, error)
	EmailOutboxOldest(ctx context.Context) (map[domain.EmailOutboxState]time.Time, error)
}

// NotificationSource exposes read-only facts derived from committed Stage 4 source
// state. It never mutates call or credit state and has no access to card/transcript
// text.
type NotificationSource interface {
	ListCompletedCallOutcomeFacts(ctx context.Context, afterAt time.Time, afterID string, until time.Time, limit int) ([]domain.CallOutcomeFact, error)
	ListCreditExpiryFacts(ctx context.Context, afterAt time.Time, afterID string, until time.Time, limit int) ([]domain.CreditExpiryFact, error)
	ListCreditReminderFacts(ctx context.Context, now time.Time, lead time.Duration, limit int) ([]domain.CreditReminderFact, error)
	// ListWithdrawalReceivedFacts and ListWithdrawalStatusFacts are the committed
	// withdrawal confirmation triggers. They return safe ids, times and status only.
	ListWithdrawalReceivedFacts(ctx context.Context, afterAt time.Time, afterID string, until time.Time, limit int) ([]domain.WithdrawalNotificationFact, error)
	ListWithdrawalStatusFacts(ctx context.Context, afterAt time.Time, afterID string, until time.Time, limit int) ([]domain.WithdrawalNotificationFact, error)
}

// NotificationStoreFactory is implemented by storage adapters that own notification
// state.
type NotificationStoreFactory interface {
	NotificationStore() NotificationStore
	NotificationSource() NotificationSource
}

// SourceWatermark is the per-source (occurred_at, id) cursor.
type SourceWatermark struct {
	Source    string    `json:"source"`
	At        time.Time `json:"at"`
	ID        string    `json:"id"`
	UpdatedAt time.Time `json:"updated_at"`
}

// EmailSender is the provider-gated email port. Implementations are the no-network log
// sender, the development Resend adapter and test-only fakes. Errors must not include the
// recipient, subject, body or provider credentials.
type EmailSender interface {
	Send(ctx context.Context, message EmailMessage) (providerMessageID string, err error)
}

// EmailMessage is a fixed server-template message. The receiver is resolved at send
// time and is never persisted in the outbox.
type EmailMessage struct {
	IdempotencyKey string
	Recipient      string
	Subject        string
	Text           string
	HTML           string
	// Headers are the fixed RFC 8058 unsubscribe headers for an optional category.
	// They never carry content, tracking or identifiers beyond the opaque signed link.
	Headers map[string]string
}

// EmailDeliveryError classifies a send failure using a safe class only.
type EmailDeliveryError struct {
	Class     string
	Permanent bool
}

func (e *EmailDeliveryError) Error() string {
	if e == nil {
		return "email: delivery failed"
	}
	if e.Class == "" {
		return "email: delivery failed"
	}
	return "email: " + e.Class
}

// IsPermanentEmailError reports whether a send error is terminal. Unclassified
// errors are retryable.
func IsPermanentEmailError(err error) bool {
	var e *EmailDeliveryError
	return errors.As(err, &e) && e.Permanent
}

// EmailErrorClass returns a safe error class for the outbox, never the provider body.
func EmailErrorClass(err error) string {
	if err == nil {
		return ""
	}
	var e *EmailDeliveryError
	if !errors.As(err, &e) || e.Class == "" {
		return "delivery_failed"
	}
	return e.Class
}
