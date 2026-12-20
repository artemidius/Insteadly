package launch

// NoteRequirement records whether the owner/legal department must keep or may replace a
// public in-body caveat. A required replacement cannot be resolved by keeping the old
// caveat.
type NoteRequirement string

const (
	KeepOrReplace   NoteRequirement = "keep-or-replace"
	ReplaceRequired NoteRequirement = "replace-required"
)

// InventoryNote is one in-body note from the 7F plan §4.1 inventory. Caveat is the exact
// published text that must remain when the note is kept or be absent once replaced.
type InventoryNote struct {
	Key         string
	Caveat      string
	Requirement NoteRequirement
}

// InventoryPages is the page-by-page note inventory for the English temporary launch.
// It contains all nine legal pages, including the two with no in-body note. The
// authorization's temporary_copy section must resolve every entry.
var InventoryPages = map[string][]InventoryNote{
	"imprint":                 {},
	"call-transcript-consent": {},
	"call-consent": {
		{
			Key:         "call-consent-production-script",
			Caveat:      "The production call script must include the approved wording equivalent to:",
			Requirement: KeepOrReplace,
		},
		{
			Key:         "call-consent-final-wording-review",
			Caveat:      "The final wording must be reviewed for the launch market and the call language.",
			Requirement: KeepOrReplace,
		},
	},
	"cookies": {
		{
			Key:         "cookies-session-ttl",
			Caveat:      "Current default session is 24 hours or until sign-out; may be shorter in production configuration",
			Requirement: KeepOrReplace,
		},
		{
			Key:         "cookies-analytics-duration",
			Caveat:      "we will publish the final configured duration and property ID before enabling analytics",
			Requirement: KeepOrReplace,
		},
		{
			Key:         "cookies-ga4-property",
			Caveat:      "when it is enabled, it must load only after you accept and the cookie policy must identify the final GA4 property and cookie durations",
			Requirement: KeepOrReplace,
		},
		{
			Key:         "cookies-final-privacy-review",
			Caveat:      "subject to your consent and the final privacy review",
			Requirement: KeepOrReplace,
		},
		{
			Key:         "cookies-production-gpc",
			Caveat:      "confirm the production implementation before launch",
			Requirement: KeepOrReplace,
		},
	},
	"health-data-consent": {
		{
			Key:         "health-data-retention",
			Caveat:      "The health data is retained under the Privacy Policy and the approved retention schedule. Current maximum for call cards, requests, transcripts, translations, outcomes and appointments is 12 months after the last call/request activity, unless you delete it sooner or a legal/financial hold applies.",
			Requirement: KeepOrReplace,
		},
		{
			Key:         "health-data-final-consent",
			Caveat:      "The final production consent text may differ only after counsel review.",
			Requirement: KeepOrReplace,
		},
	},
	"privacy": {
		{
			Key:         "privacy-high-risk-location",
			Caveat:      "If a provider is in a high-risk location for health data, we will not use it for live calls without legal approval and a transfer impact assessment.",
			Requirement: KeepOrReplace,
		},
		{
			Key:         "privacy-intended-retention-schedule",
			Caveat:      "The intended production schedule is:",
			Requirement: KeepOrReplace,
		},
		{
			Key:         "privacy-final-retention-schedule",
			Caveat:      "The final retention schedule must be approved by the owner/counsel and reflected in the configured retention policy.",
			Requirement: KeepOrReplace,
		},
	},
	"refund-and-withdrawal": {
		{
			Key:         "refund-withdrawal-account-function",
			Caveat:      "use the withdrawal function in your account where available (we will confirm receipt without undue delay); or",
			Requirement: KeepOrReplace,
		},
		{
			Key:         "refund-tax-inclusive",
			Caveat:      "Taxes: refunds include the VAT/tax included in the price for the refunded part, as required by law.",
			Requirement: ReplaceRequired,
		},
	},
	"subprocessors": {
		{
			Key:         "subprocessors-enabled-final-list",
			Caveat:      "These providers are enabled only after the corresponding production gates, DPAs and transfer assessments are approved. They are the intended production stack; the final list must be confirmed with counsel/owner and kept current.",
			Requirement: KeepOrReplace,
		},
		{
			Key:         "subprocessors-twilio-entity",
			Caveat:      "(final contracting entity to be confirmed)",
			Requirement: KeepOrReplace,
		},
		{
			Key:         "subprocessors-openai-recommended",
			Caveat:      "recommended production provider",
			Requirement: KeepOrReplace,
		},
		{
			Key:         "subprocessors-deepseek-not-approved",
			Caveat:      "Not approved for production health data. It is not part of the approved production stack unless counsel expressly approves it with a DPIA/TIA and the provider is added here.",
			Requirement: KeepOrReplace,
		},
		{
			Key:         "subprocessors-deepseek-prc-risk",
			Caveat:      "PRC; high-risk transfer — do not enable for live health data without approval",
			Requirement: KeepOrReplace,
		},
		{
			Key:         "subprocessors-final-provider-selection",
			Caveat:      "The final production provider selection must respect the health-data restrictions in the Privacy Policy and the legal pack. The subprocessor list must not be published with a provider that is not under contract.",
			Requirement: KeepOrReplace,
		},
		{
			Key:         "subprocessors-resend-sender",
			Caveat:      "Email notifications are sent through Resend with the approved sender identity. The production sender is contact@insteadly.org.",
			Requirement: KeepOrReplace,
		},
		{
			Key:         "subprocessors-other-country",
			Caveat:      "or, if approved, another country",
			Requirement: KeepOrReplace,
		},
	},
	"terms": {
		{
			Key:         "terms-prices-vat",
			Caveat:      "Prices are in euro and include applicable VAT unless stated otherwise.",
			Requirement: ReplaceRequired,
		},
		{
			Key:         "terms-withdrawal-account-function",
			Caveat:      "You can withdraw using the withdrawal function in your account where available, or by emailing or writing to us at the contact details below.",
			Requirement: KeepOrReplace,
		},
		{
			Key:         "terms-digital-withdrawal-function",
			Caveat:      "A digital withdrawal function may be required by the Italian Consumer Code, as amended by D.Lgs. 209/2025, for distance contracts. The production app must provide that function and record a withdrawal request; the team must confirm the exact legal requirements with counsel before launch.",
			Requirement: KeepOrReplace,
		},
		{
			Key:         "terms-model-form-function",
			Caveat:      "If you use the withdrawal function in your account, that is sufficient.",
			Requirement: KeepOrReplace,
		},
	},
}

// InventoryPageIDs returns the inventory page IDs in a stable order.
func InventoryPageIDs() []string {
	return []string{
		"call-consent", "call-transcript-consent", "cookies", "health-data-consent",
		"imprint", "privacy", "refund-and-withdrawal", "subprocessors", "terms",
	}
}

// InventoryNotes returns the inventory notes for one legal page, or nil if the page is
// not part of the inventory.
func InventoryNotes(pageID string) ([]InventoryNote, bool) {
	notes, ok := InventoryPages[pageID]
	return notes, ok
}
