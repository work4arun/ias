// stopping.go — Stopping-criteria evaluators for the CAT loop.
//
// A CAT session should stop when one or more conditions are met:
//   - The standard error of the ability estimate has dropped below a target
//     (precision-based stopping).
//   - The maximum allowed number of items has been reached.
//   - The time limit for the session has expired.
//   - The item pool is exhausted (no more un-used candidates).
//
// Multiple criteria are composed with StoppingCriteria.Evaluate().
package engine

import "time"

// ─────────────────────────────────────────────────────────────────────────────
// Stop reason
// ─────────────────────────────────────────────────────────────────────────────

// StopReason describes why a CAT session terminated.
type StopReason string

const (
	// StopReasonPrecision — SE(θ) dropped below the configured threshold.
	StopReasonPrecision StopReason = "precision_reached"
	// StopReasonMaxItems — maximum number of items administered.
	StopReasonMaxItems StopReason = "max_items_reached"
	// StopReasonTimeLimit — session time limit expired.
	StopReasonTimeLimit StopReason = "time_limit_expired"
	// StopReasonPoolExhausted — no un-used items remain in the pool.
	StopReasonPoolExhausted StopReason = "pool_exhausted"
	// StopReasonContinue — none of the stopping criteria are met yet.
	StopReasonContinue StopReason = "continue"
)

// ─────────────────────────────────────────────────────────────────────────────
// Stopping criteria config
// ─────────────────────────────────────────────────────────────────────────────

// StoppingConfig holds all configurable thresholds for a CAT session.
type StoppingConfig struct {
	// TargetSE is the precision goal; the session stops when SE(θ) ≤ TargetSE.
	// Typical value: 0.30 (which corresponds to a 95% CI of roughly ±0.6θ).
	// Set to 0 to disable precision-based stopping.
	TargetSE float64

	// MinItems is the minimum number of items that MUST be administered before
	// any stopping criterion is applied (ensures face validity).
	// Typical value: 5.
	MinItems int

	// MaxItems is the hard cap on the number of items regardless of precision.
	// Typical value: 20.
	MaxItems int

	// TimeLimitSeconds is the wall-clock duration for the whole session.
	// Set to 0 to disable time-based stopping.
	TimeLimitSeconds int
}

// DefaultStoppingConfig returns conservative defaults suitable for a 20-item
// adaptive quiz with a reliability target of ≈ 0.90 (SE ≤ 0.32).
func DefaultStoppingConfig() StoppingConfig {
	return StoppingConfig{
		TargetSE:         0.30,
		MinItems:         5,
		MaxItems:         20,
		TimeLimitSeconds: 0, // no time limit by default
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// Session state snapshot
// ─────────────────────────────────────────────────────────────────────────────

// SessionState is a lightweight snapshot of the CAT session used for stopping
// evaluation.
type SessionState struct {
	// ItemsAnswered is the number of items administered so far.
	ItemsAnswered int
	// AccumulatedInfo is the total Fisher information from all answered items.
	AccumulatedInfo float64
	// StartedAt is when the session began (used for time-limit checks).
	StartedAt time.Time
	// PoolEmpty is true when no un-used items remain.
	PoolEmpty bool
}

// ─────────────────────────────────────────────────────────────────────────────
// Evaluator
// ─────────────────────────────────────────────────────────────────────────────

// Evaluate checks all configured stopping criteria against the current session
// state and returns the first criterion that fires, or StopReasonContinue if
// the session should proceed.
func Evaluate(cfg StoppingConfig, state SessionState) StopReason {
	// Always honour MinItems before checking other criteria.
	if state.ItemsAnswered < cfg.MinItems {
		return StopReasonContinue
	}

	// Pool exhausted?
	if state.PoolEmpty {
		return StopReasonPoolExhausted
	}

	// MaxItems hard cap.
	if cfg.MaxItems > 0 && state.ItemsAnswered >= cfg.MaxItems {
		return StopReasonMaxItems
	}

	// Time limit.
	if cfg.TimeLimitSeconds > 0 {
		elapsed := time.Since(state.StartedAt)
		if int(elapsed.Seconds()) >= cfg.TimeLimitSeconds {
			return StopReasonTimeLimit
		}
	}

	// Precision-based stopping.
	if cfg.TargetSE > 0 {
		se := StandardError(state.AccumulatedInfo)
		if se <= cfg.TargetSE {
			return StopReasonPrecision
		}
	}

	return StopReasonContinue
}

// ShouldStop is a convenience wrapper that returns true when the session must
// terminate.
func ShouldStop(cfg StoppingConfig, state SessionState) bool {
	return Evaluate(cfg, state) != StopReasonContinue
}

// ProgressPercent returns an approximate completion percentage for display in
// the student UI.
//
// It combines item progress (items answered / max items) and precision
// progress (current SE / target SE), taking the maximum so that the bar never
// goes backwards even if new items temporarily raise the SE estimate.
func ProgressPercent(cfg StoppingConfig, state SessionState) float64 {
	var byItems, byPrecision float64

	if cfg.MaxItems > 0 {
		byItems = float64(state.ItemsAnswered) / float64(cfg.MaxItems) * 100
	}

	if cfg.TargetSE > 0 && state.ItemsAnswered > 0 {
		currentSE := StandardError(state.AccumulatedInfo)
		// Map from startSE (≈1.0) down to targetSE as 0→100 progress.
		startSE := 1.0
		if currentSE > startSE {
			byPrecision = 0
		} else if currentSE <= cfg.TargetSE {
			byPrecision = 100
		} else {
			byPrecision = (startSE - currentSE) / (startSE - cfg.TargetSE) * 100
		}
	}

	pct := byItems
	if byPrecision > pct {
		pct = byPrecision
	}
	if pct > 100 {
		pct = 100
	}
	return pct
}
