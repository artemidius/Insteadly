// Package langpack owns the reviewed, embedded call-language packs. The shipped pack is
// the extracted existing German behavior; no new language is claimed. Packs contain
// prompt, greeting and recovery text only, never patient data or provider settings.
package langpack

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"sync"
)

//go:embed de.json
var germanJSON []byte

// Pack is one reviewed language pack. The policy text uses PromptGreetingComplete as the
// clause that is replaced by the greeting-state-specific repair instruction.
type Pack struct {
	ID                              string       `json:"id"`
	GreetingDisclosure              string       `json:"greeting_disclosure"`
	GreetingPurposeTemplate         string       `json:"greeting_purpose_template"`
	PromptGreetingComplete          string       `json:"prompt_greeting_complete"`
	PromptGreetingMissingBoth       string       `json:"prompt_greeting_missing_both"`
	PromptGreetingMissingPurpose    string       `json:"prompt_greeting_missing_purpose"`
	PromptGreetingMissingDisclosure string       `json:"prompt_greeting_missing_disclosure"`
	PromptPolicy                    string       `json:"prompt_policy"`
	PleaseRepeat                    string       `json:"please_repeat"`
	Recovery                        RecoveryPack `json:"recovery"`
}

// RecoveryPack is the bounded outcome-recovery control text.
type RecoveryPack struct {
	InvalidOutcome  string `json:"invalid_outcome"`
	ToolConsistency string `json:"tool_consistency"`
	EmptyTurn       string `json:"empty_turn"`
	Stall           string `json:"stall"`
	Default         string `json:"default"`
}

var (
	once    sync.Once
	loadErr error
	byID    map[string]Pack
)

func load() {
	once.Do(func() {
		var packs []Pack
		if err := json.Unmarshal(germanJSON, &packs); err != nil {
			var single Pack
			if err2 := json.Unmarshal(germanJSON, &single); err2 != nil {
				loadErr = fmt.Errorf("langpack: decode: %w", err)
				return
			}
			packs = []Pack{single}
		}
		if len(packs) == 0 {
			loadErr = fmt.Errorf("langpack: no packs")
			return
		}
		byID = make(map[string]Pack, len(packs))
		for _, p := range packs {
			if p.ID == "" {
				continue
			}
			byID[p.ID] = p
		}
	})
}

// Get returns one reviewed pack. Unknown packs fail closed at the caller.
func Get(id string) (Pack, bool) {
	load()
	if loadErr != nil {
		return Pack{}, false
	}
	p, ok := byID[id]
	return p, ok
}

// German returns the shipped reviewed pack.
func German() Pack {
	p, _ := Get("de")
	return p
}
