package agent

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/artemidius/insteadly/internal/core/agent/langpack"
	"github.com/artemidius/insteadly/internal/core/domain"
)

// timeZone is the policy timezone used to interpret relative dates in the prompt.
const timeZone = "Europe/Vienna"

// languagePack resolves the reviewed pack from the optional call brief. Legacy nil-brief
// orders keep the original German behavior; a configured call-request pack must exist.
func languagePack(order domain.Order) langpack.Pack {
	if order.Brief == nil {
		return langpack.German()
	}
	if order.Brief.LanguagePack == "" {
		return langpack.German()
	}
	if p, ok := langpack.Get(order.Brief.LanguagePack); ok {
		return p
	}
	return langpack.German()
}

type promptSlot struct {
	Start string `json:"start"`
	End   string `json:"end"`
}

// promptOrder is the dedicated prompt DTO. It deliberately excludes the clinic phone
// (already dialed), recording flags, outcome, attempts, and every provider setting.
type promptOrder struct {
	ClinicName             string       `json:"clinic_name,omitempty"`
	PatientFullName        string       `json:"patient_full_name,omitempty"`
	PatientPhone           string       `json:"patient_phone,omitempty"`
	PatientBirthDate       string       `json:"patient_birth_date,omitempty"`
	PatientInsuranceNumber string       `json:"patient_insurance_number,omitempty"`
	PatientReason          string       `json:"patient_reason,omitempty"`
	PatientPreferredSlots  []promptSlot `json:"preferred_slots,omitempty"`
	CurrentTime            string       `json:"current_time"`
	TimeZone               string       `json:"time_zone"`
	PreferredDays          []string     `json:"preferred_days,omitempty"`
	PreferredTimeWindows   []promptSlot `json:"preferred_time_windows,omitempty"`
	Exclusions             string       `json:"exclusions,omitempty"`
	Notes                  string       `json:"notes,omitempty"`
	RequesterName          string       `json:"requester_name,omitempty"`
	RequesterRelationship  string       `json:"requester_relationship,omitempty"`
}

// greetingState records which fixed greeting segments provider playback confirmed. A
// cleared greeting is never treated as spoken.
type greetingState struct {
	Disclosure bool
	Purpose    bool
}

// greetingSegments splits the fixed greeting into its AI-disclosure and purpose segments so
// each can be marked and confirmed separately.
func greetingSegments(order domain.Order) []string {
	pack := languagePack(order)
	return []string{
		pack.GreetingDisclosure,
		greetingPurposeSegment(order, pack),
	}
}

func greetingPurposeSegment(order domain.Order, pack langpack.Pack) string {
	return fmt.Sprintf(pack.GreetingPurposeTemplate, strings.TrimSpace(order.Patient.FullName))
}

// buildSystemPrompt returns the fixed policy plus deterministic JSON order context. The
// current time is captured once at Run start from the same injected clock the booking
// tools use, so relative dates agree.
func buildSystemPrompt(order domain.Order, now time.Time, greeting greetingState) string {
	pack := languagePack(order)
	tz := timeZone
	if order.Brief != nil && strings.TrimSpace(order.Brief.MarketTimezone) != "" {
		tz = order.Brief.MarketTimezone
	}
	data := promptOrder{
		ClinicName:             strings.TrimSpace(order.Clinic.Name),
		PatientFullName:        strings.TrimSpace(order.Patient.FullName),
		PatientPhone:           strings.TrimSpace(order.Patient.Phone),
		PatientBirthDate:       strings.TrimSpace(order.Patient.BirthDate),
		PatientInsuranceNumber: strings.TrimSpace(order.Patient.InsuranceNumber),
		PatientReason:          strings.TrimSpace(order.Patient.Reason),
		CurrentTime:            now.Format(time.RFC3339),
		TimeZone:               tz,
	}
	if order.Brief != nil {
		data.PreferredDays = append([]string(nil), order.Brief.PreferredDays...)
		for _, w := range order.Brief.PreferredTimeWindows {
			data.PreferredTimeWindows = append(data.PreferredTimeWindows, promptSlot{Start: w.Start, End: w.End})
		}
		data.Exclusions = order.Brief.Exclusions
		data.Notes = order.Brief.Notes
		data.RequesterName = order.Brief.Requester.FullName
		data.RequesterRelationship = order.Brief.Requester.Relationship
	}
	for _, slot := range order.Patient.PreferredSlots {
		data.PatientPreferredSlots = append(data.PatientPreferredSlots, promptSlot{
			Start: slot.Start.Format(time.RFC3339),
			End:   slot.End.Format(time.RFC3339),
		})
	}
	// json.Marshal escapes strings, so a hostile order field stays JSON data.
	encoded, err := json.Marshal(data)
	if err != nil {
		// The DTO only contains strings/slices, which always marshal.
		encoded = []byte(`{"current_time":"` + now.Format(time.RFC3339) + `","time_zone":"` + tz + `"}`)
	}
	return promptPolicyFor(greeting, pack) + string(encoded)
}

// promptPolicyFor selects the greeting clause that matches what was actually confirmed.
// The model must repair a missing AI disclosure/purpose in its first real response instead
// of believing a cleared greeting was heard.
func promptPolicyFor(greeting greetingState, pack langpack.Pack) string {
	clause := pack.PromptGreetingComplete
	switch {
	case !greeting.Disclosure && !greeting.Purpose:
		clause = pack.PromptGreetingMissingBoth
	case !greeting.Purpose:
		clause = pack.PromptGreetingMissingPurpose
	case !greeting.Disclosure:
		clause = pack.PromptGreetingMissingDisclosure
	}
	return strings.Replace(pack.PromptPolicy, pack.PromptGreetingComplete, clause, 1)
}
