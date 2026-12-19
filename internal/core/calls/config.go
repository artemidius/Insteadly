package calls

import "time"

// Profile is one certified call-language profile. Only profiles configured here may be
// dialed; the shipping configuration contains only the existing German profile.
type Profile struct {
	CallLanguage string
	PromptPack   string
	STTLanguage  string
	TTSVoice     string
}

var defaultProfiles = map[string]Profile{
	"de": {CallLanguage: "de", PromptPack: "de", STTLanguage: "de-AT"},
}

// DefaultProfiles returns a copy of the built-in certified profiles.
func DefaultProfiles() map[string]Profile {
	out := make(map[string]Profile, len(defaultProfiles))
	for k, v := range defaultProfiles {
		out[k] = v
	}
	return out
}

// Config configures the call-request scheduler. Zero values take the defaults below.
type Config struct {
	Tick                          time.Duration
	MaxConcurrent                 int
	MaxCandidates                 int
	MaxAttemptsPerCandidate       int
	MaxAttemptsPerRequest         int
	Lease                         time.Duration
	BusyBackoff                   time.Duration
	NoAnswerBackoff               time.Duration
	ErrorBackoff                  time.Duration
	MaxActivePerUser              int
	MaxActivePerPractice          int
	MaxAttemptsPerUser24h         int
	MaxAttemptsPerUserPractice24h int
	MaxAttemptsPerPractice24h     int
	WindowHorizonDays             int
	CreditRetry                   time.Duration
	// IgnoreCallWindows is set only by the demo composition so a mock call can complete
	// on any day/time. The shipping and real call paths keep practice/preference windows.
	IgnoreCallWindows bool
}

// ApplyDefaults fills zero values with the documented Stage 4A defaults.
func (c Config) ApplyDefaults() Config {
	if c.Tick <= 0 {
		c.Tick = 5 * time.Second
	}
	if c.MaxConcurrent <= 0 {
		c.MaxConcurrent = 4
	}
	if c.MaxCandidates <= 0 {
		c.MaxCandidates = 5
	}
	if c.MaxAttemptsPerCandidate <= 0 {
		c.MaxAttemptsPerCandidate = 3
	}
	if c.MaxAttemptsPerRequest <= 0 {
		c.MaxAttemptsPerRequest = 6
	}
	if c.Lease <= 0 {
		c.Lease = 10 * time.Minute
	}
	if c.BusyBackoff <= 0 {
		c.BusyBackoff = 15 * time.Minute
	}
	if c.NoAnswerBackoff <= 0 {
		c.NoAnswerBackoff = 30 * time.Minute
	}
	if c.ErrorBackoff <= 0 {
		c.ErrorBackoff = 5 * time.Minute
	}
	if c.MaxActivePerUser <= 0 {
		c.MaxActivePerUser = 1
	}
	if c.MaxActivePerPractice <= 0 {
		c.MaxActivePerPractice = 1
	}
	if c.MaxAttemptsPerUser24h <= 0 {
		c.MaxAttemptsPerUser24h = 10
	}
	if c.MaxAttemptsPerUserPractice24h <= 0 {
		c.MaxAttemptsPerUserPractice24h = 3
	}
	if c.MaxAttemptsPerPractice24h <= 0 {
		c.MaxAttemptsPerPractice24h = 5
	}
	if c.WindowHorizonDays <= 0 {
		c.WindowHorizonDays = 28
	}
	if c.CreditRetry <= 0 {
		c.CreditRetry = 5 * time.Minute
	}
	return c
}
