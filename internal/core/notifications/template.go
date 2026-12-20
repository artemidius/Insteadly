package notifications

import (
	"strings"

	"github.com/artemidius/insteadly/internal/core/domain"
)

// messageFor returns the fixed, generic server template for a legacy notification kind.
// It never includes card, transcript, practice, doctor, appointment, reason or outcome
// content, IDs in links, tracking, attachments or user-entered text. This legacy copy is
// only for development/test compositions; production requires approved templates from
// the policy artifact.
func messageFor(kind domain.NotificationKind, origin string) (subject, text string, ok bool) {
	base := strings.TrimRight(strings.TrimSpace(origin), "/")
	switch kind {
	case domain.NotificationCallOutcome:
		subject = "Insteadly: update about your call request"
		text = "There is a new update about a call you requested.\n\nSign in to view it in Insteadly:\n" + base + "/app/requests\n"
	case domain.NotificationCreditExpiring:
		subject = "Insteadly: your call credits expire soon"
		text = "Some of your Insteadly call credits expire soon.\n\nSign in to view your credits:\n" + base + "/app/credits\n"
	case domain.NotificationCreditExpired:
		subject = "Insteadly: your call credits have expired"
		text = "Some of your Insteadly call credits have expired.\n\nSign in to view your credits:\n" + base + "/app/credits\n"
	default:
		return "", "", false
	}
	return subject, text + "\nThis is an automated account message. You can manage notification preferences in the app.\n", true
}
