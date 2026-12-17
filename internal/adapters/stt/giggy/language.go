package giggy

import (
	"errors"
	"strings"
)

// giggyLanguages is Giggy's documented 27-code language allowlist. It is not a generic
// BCP-47 two-letter rule: Cantonese (yue) and Filipino (fil) are three letters.
var giggyLanguages = map[string]struct{}{
	"ar": {}, "yue": {}, "zh": {}, "cs": {}, "nl": {}, "en": {}, "fil": {}, "fr": {},
	"de": {}, "el": {}, "hi": {}, "hu": {}, "id": {}, "it": {}, "ja": {}, "ko": {},
	"ms": {}, "fa": {}, "pl": {}, "pt": {}, "ro": {}, "ru": {}, "es": {}, "sv": {},
	"th": {}, "tr": {}, "vi": {},
}

// normalizeLanguage lowers the primary BCP-47 subtag and checks it against Giggy's
// allowlist. Empty stays empty (autodetect); an unknown language is rejected before any
// dial or request.
func normalizeLanguage(lang string) (string, error) {
	lang = strings.TrimSpace(lang)
	if lang == "" {
		return "", nil
	}
	primary, _, _ := strings.Cut(strings.ToLower(lang), "-")
	if _, ok := giggyLanguages[primary]; !ok {
		return "", errors.New("giggy stt: invalid language: not one of giggy's supported language codes")
	}
	return primary, nil
}
