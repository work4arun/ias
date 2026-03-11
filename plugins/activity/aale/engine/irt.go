// Package engine contains the mathematical core of the AALE plugin.
//
// irt.go implements the Three-Parameter Logistic (3PL) Item Response Theory
// model, which is the statistical foundation that makes adaptive testing work.
//
// The 3PL model
// ─────────────
// The probability that a student with ability θ answers a question correctly:
//
//	P(θ) = c + (1-c) / (1 + exp(-a·(θ - b)))
//
// Parameters
//   - θ (theta)  — latent student ability, typically scaled to [-3, +3]
//   - a          — discrimination: how sharply the item differentiates ability
//                  levels. Typical range: [0.5, 2.5].
//   - b          — difficulty: the θ-value at which P = c + (1-c)/2.
//                  Typical range: [-3, +3].
//   - c          — pseudo-guessing: lower asymptote; probability that a very
//                  low-ability student answers correctly by guessing.
//                  For MCQ with 4 options a default of 0.25 is reasonable.
//
// Fisher Information
// ──────────────────
// The amount of information a question provides about a student at ability θ:
//
//	I(θ) = a² · [P'(θ)]² / [P(θ) · (1-P(θ))]
//
// CAT uses this to pick the question with maximum I(θ) given the current
// ability estimate, minimising measurement error.
package engine

import "math"

// ─────────────────────────────────────────────────────────────────────────────
// Item parameters
// ─────────────────────────────────────────────────────────────────────────────

// ItemParams holds the three IRT parameters for a single question (item).
type ItemParams struct {
	// A is the discrimination parameter (steepness of the ICC curve).
	A float64
	// B is the difficulty parameter (location of the ICC midpoint on θ-axis).
	B float64
	// C is the pseudo-guessing parameter (lower asymptote).
	C float64
}

// DefaultItemParams returns sensible defaults for a new question that has not
// yet been calibrated.  They represent a medium-difficulty, moderately
// discriminating item with a 25% guessing chance (4-option MCQ).
func DefaultItemParams() ItemParams {
	return ItemParams{A: 1.0, B: 0.0, C: 0.25}
}

// DefaultItemParamsForDifficulty maps a human-readable difficulty label to
// pre-set IRT parameters.  These are used before proper calibration data is
// accumulated.
func DefaultItemParamsForDifficulty(difficulty string) ItemParams {
	switch difficulty {
	case "easy":
		return ItemParams{A: 1.0, B: -1.5, C: 0.25}
	case "medium":
		return ItemParams{A: 1.0, B: 0.0, C: 0.25}
	case "hard":
		return ItemParams{A: 1.2, B: 1.5, C: 0.20}
	case "expert":
		return ItemParams{A: 1.4, B: 2.5, C: 0.15}
	default:
		return DefaultItemParams()
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// 3-PL core functions
// ─────────────────────────────────────────────────────────────────────────────

// Probability returns P(θ) under the 3PL model — the probability that a
// student with ability theta answers this item correctly.
func Probability(theta float64, p ItemParams) float64 {
	return p.C + (1-p.C)/(1+math.Exp(-p.A*(theta-p.B)))
}

// ProbabilityStarred returns the "starred" probability used internally:
//
//	P*(θ) = (P(θ) - c) / (1 - c)
//
// This is the 1PL component stripped of guessing, needed for derivatives and
// Fisher information.
func ProbabilityStarred(theta float64, p ItemParams) float64 {
	prob := Probability(theta, p)
	if p.C >= 1.0 {
		return 0
	}
	return (prob - p.C) / (1 - p.C)
}

// Derivative returns dP/dθ — the slope of the ICC (Item Characteristic Curve)
// at ability theta.
//
//	P'(θ) = a·(1-c)·P*(θ)·(1-P*(θ))
func Derivative(theta float64, p ItemParams) float64 {
	pStar := ProbabilityStarred(theta, p)
	return p.A * (1 - p.C) * pStar * (1 - pStar)
}

// FisherInformation returns the amount of information the item provides about
// ability theta.  Larger values → better precision at that ability level.
//
//	I(θ) = [P'(θ)]² / [P(θ)·(1-P(θ))]
//
// When P(θ) is 0 or 1 the item provides no discriminating information.
func FisherInformation(theta float64, p ItemParams) float64 {
	prob := Probability(theta, p)
	if prob <= 0 || prob >= 1 {
		return 0
	}
	deriv := Derivative(theta, p)
	return (deriv * deriv) / (prob * (1 - prob))
}

// TestInformationFunction sums Fisher information across a set of items.
// Used to evaluate how much information a *bank* of items collectively
// provides at a given ability level — useful for quiz construction.
func TestInformationFunction(theta float64, params []ItemParams) float64 {
	total := 0.0
	for _, p := range params {
		total += FisherInformation(theta, p)
	}
	return total
}

// StandardError returns the standard error of measurement at ability theta,
// given the information already accumulated:
//
//	SE(θ) = 1 / sqrt(I(θ))
//
// CAT stops when SE drops below a configurable threshold (e.g. 0.30).
func StandardError(totalInformation float64) float64 {
	if totalInformation <= 0 {
		return math.MaxFloat64
	}
	return 1.0 / math.Sqrt(totalInformation)
}

// ─────────────────────────────────────────────────────────────────────────────
// Calibration helpers
// ─────────────────────────────────────────────────────────────────────────────

// CalibrateB estimates a new difficulty parameter b from empirical data.
//
// Given n total responses to an item and k correct responses, this uses a
// simple proxy: map the proportion correct to a logistic θ-scale.
//
//	proportion p_correct = k/n
//	b ≈ −logit(p_correct) = log((1-p)/(p-c)) adjusted for guessing
//
// This is a lightweight approximation suitable for online recalibration.
// A full MMLE or Bayesian calibration is outside scope for v1.
func CalibrateB(nTotal, nCorrect int, c float64) float64 {
	if nTotal <= 0 {
		return 0
	}
	pCorrect := float64(nCorrect) / float64(nTotal)
	// Clamp to avoid log(0); stay away from the asymptotes.
	pCorrect = math.Max(c+0.01, math.Min(0.99, pCorrect))
	// Adjusted for guessing: p* = (p - c) / (1 - c)
	pStar := (pCorrect - c) / (1 - c)
	pStar = math.Max(0.01, math.Min(0.99, pStar))
	// b = -logit(p*) under 1PL approximation with a=1
	return -math.Log(pStar / (1 - pStar))
}

// ClampTheta restricts an ability estimate to the conventional IRT scale.
// Values outside [-4, +4] are numerically unstable and practically meaningless.
func ClampTheta(theta float64) float64 {
	return math.Max(-4.0, math.Min(4.0, theta))
}
