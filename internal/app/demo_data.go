package app

import (
	"strings"

	"github.com/artemidius/insteadly/internal/core/domain"
)

// This file holds the labelled Stage 6E demo content: first-run seed values, the demo
// call-card fields and the provisional in-app-only notification policy. Replacing names,
// amounts or dates is a single-file change. Nothing here is a real practice, patient,
// purchase or legal document.
const (
	demoSeedMarketID       = "at-vienna"
	demoSeedMarketTimezone = "Europe/Vienna"
	demoSeedLocale         = "en"
	demoSeedCallLanguage   = "de"
	demoSeedCredits        = 5
	demoSeedExpiryDays     = 30
	demoSeedPracticeID     = domain.PracticeID("d0000000000000000000000000000001")
	demoSeedRequesterName  = "Demo Requester"
	demoSeedPatientName    = "Demo Patient"
	demoSeedReason         = "Demo appointment request — sample data only"
	demoSeedDraftReason    = "Demo draft request — sample data only"
	demoSeedDoctorName     = "Demo Doctor"
	demoSeedActor          = "demo-seeder"
	demoSeedCreditReason   = "demo.mode=mock demo grant — not a purchase"
)

// demoNotificationPolicyJSON is the checked-in provisional in-app-only notification
// policy. Email stays off; 6F owns any real email provider.
const demoNotificationPolicyJSON = `{
  "version": "demo-provisional-in-app-only-1",
  "defaults": {
    "call_outcomes": {"email": false, "in_app": true},
    "credit_expiry": {"email": false, "in_app": true}
  },
  "credit_expiry_reminder_lead": "P3D"
}`

func demoSeedMarker(userID domain.UserID) string {
	return "demo-seed:" + strings.TrimSpace(string(userID))
}
