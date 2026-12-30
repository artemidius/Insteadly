package promote

import (
	"regexp"
	"strings"
)

// e164Pattern mirrors the core directory validator's E.164 contract.
var e164Pattern = regexp.MustCompile(`^\+[1-9][0-9]{6,14}$`)

// NormalizePhoneE164 converts a raw source phone string to E.164 or reports it
// unusable. defaultAreaCode is the local trunk area code for the target market;
// for at-vienna it is "1". It never invents a country or area code beyond the
// explicit rules below: numbers that cannot be resolved are rejected.
func NormalizePhoneE164(raw, defaultAreaCode string) (string, bool) {
	var b strings.Builder
	for _, r := range raw {
		switch r {
		case ' ', '-', '(', ')', '/', '.':
			continue
		default:
			b.WriteRune(r)
		}
	}
	digits := b.String()
	if digits == "" {
		return "", false
	}

	// Already valid E.164.
	if e164Pattern.MatchString(digits) {
		return digits, true
	}

	// International prefix "00": replace with "+" and re-validate.
	if strings.HasPrefix(digits, "00") {
		candidate := "+" + digits[2:]
		if e164Pattern.MatchString(candidate) {
			return candidate, true
		}
		return "", false
	}

	// A leading "+" is kept as-is and must validate.
	if strings.HasPrefix(digits, "+") {
		if e164Pattern.MatchString(digits) {
			return digits, true
		}
		return "", false
	}

	// A trunk "0" means the Austrian national number that follows it.
	if strings.HasPrefix(digits, "0") {
		candidate := "+43" + digits[1:]
		if e164Pattern.MatchString(candidate) {
			return candidate, true
		}
		return "", false
	}

	// National number already carrying the country code without "+".
	if isDigits(digits) && strings.HasPrefix(digits, "43") {
		candidate := "+" + digits
		if e164Pattern.MatchString(candidate) {
			return candidate, true
		}
		return "", false
	}

	// Bare local number. Only valid when the operator supplied a local area code;
	// for Vienna this is "1". This is an explicit Vienna-local rule, documented
	// because it is wrong for any other market.
	if isDigits(digits) && len(digits) >= 5 && len(digits) <= 8 && defaultAreaCode != "" {
		candidate := "+43" + defaultAreaCode + digits
		if e164Pattern.MatchString(candidate) {
			return candidate, true
		}
		return "", false
	}

	return "", false
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
