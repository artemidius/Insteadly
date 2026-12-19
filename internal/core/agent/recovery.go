package agent

import (
	"context"
	"fmt"

	"github.com/artemidius/insteadly/internal/core/agent/langpack"
	"github.com/artemidius/insteadly/internal/core/ports"
)

// recoveryReason is the stable internal code for one bounded outcome repair. Only these
// model/conversation failures are recoverable; transport, STT/TTS, clear/mark, caller
// cancellation, and terminal call events are not.
type recoveryReason int

const (
	recoveryInvalidOutcome recoveryReason = iota
	recoveryToolConsistency
	recoveryEmptyTurn
	recoveryStall
)

func (r recoveryReason) code() string {
	switch r {
	case recoveryInvalidOutcome:
		return "invalid_outcome"
	case recoveryToolConsistency:
		return "tool_consistency"
	case recoveryEmptyTurn:
		return "empty_turn"
	case recoveryStall:
		return "model_stall"
	default:
		return "unknown"
	}
}

// recoveryInstruction is the selected reviewed-pack control instruction sent as a
// system-role message. It never contains provider bodies, model prose, validation strings,
// transcripts, patient values, or credentials.
func recoveryInstruction(pack langpack.Pack, r recoveryReason) string {
	switch r {
	case recoveryInvalidOutcome:
		return pack.Recovery.InvalidOutcome
	case recoveryToolConsistency:
		return pack.Recovery.ToolConsistency
	case recoveryEmptyTurn:
		return pack.Recovery.EmptyTurn
	case recoveryStall:
		return pack.Recovery.Stall
	default:
		return pack.Recovery.Default
	}
}

// recoveryBudget is the per-call, not per-user-turn, outcome-recovery counter. The initial
// bad turn does not count; a third consecutive need exhausts the budget.
type recoveryBudget struct {
	used int
}

// next consumes one recovery round. It returns errOutcomeRecoveryExhausted (wrapped as an
// agent.LimitError by the caller) when the configured maximum has already been used.
func (b *recoveryBudget) next(max int) error {
	if b.used >= max {
		return errOutcomeRecoveryExhausted
	}
	b.used++
	return nil
}

// recoverOutcome asks the dialogue adapter for one control turn after a recoverable model
// failure. The adapter preserves the triggering user/tool candidate and never represents
// the instruction as user speech.
func (a *Agent) recoverOutcome(ctx context.Context, session ports.DialogueSession, reason recoveryReason, pack langpack.Pack) (ports.AssistantTurn, error) {
	turn, err := session.SendControl(ctx, recoveryInstruction(pack, reason))
	if err != nil {
		return nil, fmt.Errorf("dialogue control turn: %w", err)
	}
	return turn, nil
}
