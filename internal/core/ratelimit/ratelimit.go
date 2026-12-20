// Package ratelimit holds the Stage 5B in-process HTTP rate-limit configuration.
// Limits are operational starting values, not security boundaries; distributed limits
// and trusted-proxy IP semantics are open production gates.
package ratelimit

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
)

// Route classes. Unknown names are refused at startup.
const (
	ClassAuth          = "auth"
	ClassAccount       = "account"
	ClassIntake        = "intake"
	ClassCheckout      = "checkout"
	ClassExport        = "export"
	ClassSupport       = "support"
	ClassSupportIntake = "support_intake"
	ClassTranscript    = "transcript"
	ClassGeneral       = "general"
)

// Limit is a fixed-window request budget.
type Limit struct {
	Requests int           `json:"requests"`
	Window   time.Duration `json:"-"`
}

// Defaults returns fresh operational defaults. They are overridable and not a legal
// retention policy.
func Defaults() map[string]Limit {
	return map[string]Limit{
		ClassAuth:          {Requests: 30, Window: time.Minute},
		ClassAccount:       {Requests: 60, Window: time.Minute},
		ClassIntake:        {Requests: 60, Window: time.Minute},
		ClassCheckout:      {Requests: 10, Window: time.Minute},
		ClassExport:        {Requests: 5, Window: time.Hour},
		ClassSupport:       {Requests: 60, Window: time.Minute},
		ClassSupportIntake: {Requests: 30, Window: time.Minute},
		ClassTranscript:    {Requests: 60, Window: time.Minute},
		ClassGeneral:       {Requests: 120, Window: time.Minute},
	}
}

type rawLimit struct {
	Requests      *int `json:"requests"`
	WindowSeconds *int `json:"window_seconds"`
}

// ParseOverrides parses INSTEADLY_RATE_LIMITS_JSON. Unknown classes, unknown keys,
// non-positive numbers and non-positive windows fail closed.
func ParseOverrides(raw string) (map[string]Limit, error) {
	out := map[string]Limit{}
	if strings.TrimSpace(raw) == "" {
		return out, nil
	}
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	var parsed map[string]rawLimit
	if err := dec.Decode(&parsed); err != nil {
		return nil, errors.New("rate limits: malformed JSON")
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return nil, errors.New("rate limits: trailing content")
	}
	for class, value := range parsed {
		if !ValidClass(class) {
			return nil, fmt.Errorf("rate limits: unknown class %q", class)
		}
		if value.Requests == nil || value.WindowSeconds == nil || *value.Requests <= 0 || *value.WindowSeconds <= 0 {
			return nil, fmt.Errorf("rate limits: %s requires positive requests and window_seconds", class)
		}
		out[class] = Limit{Requests: *value.Requests, Window: time.Duration(*value.WindowSeconds) * time.Second}
	}
	return out, nil
}

// ValidClass reports whether name is a known route class.
func ValidClass(name string) bool {
	switch name {
	case ClassAuth, ClassAccount, ClassIntake, ClassCheckout, ClassExport,
		ClassSupport, ClassSupportIntake, ClassTranscript, ClassGeneral:
		return true
	}
	return false
}

// Resolve merges defaults with validated overrides.
func Resolve(overrides map[string]Limit) map[string]Limit {
	limits := Defaults()
	for class, limit := range overrides {
		limits[class] = limit
	}
	return limits
}
