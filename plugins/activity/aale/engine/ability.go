// ability.go — θ (ability) estimation algorithms.
//
// Two algorithms are provided:
//
//  1. EAP (Expected A Posteriori) — integrates over a prior distribution to
//     produce the posterior mean of θ.  More stable than MLE for short tests
//     because it never diverges.  Recommended for AALE.
//
//  2. MLE (Maximum Likelihood Estimation) — finds the θ that maximises the
//     log-likelihood of the observed responses.  Fast and asymptotically
//     unbiased but undefined when all responses are correct or all wrong.
package engine

import "math"

// ─────────────────────────────────────────────────────────────────────────────
// Response record
// ─────────────────────────────────────────────────────────────────────────────

// Response holds a single item response for ability estimation.
type Response struct {
	// Params are the IRT parameters of the answered item.
	Params ItemParams
	// Correct is true if the student answered correctly.
	Correct bool
}

// ─────────────────────────────────────────────────────────────────────────────
// EAP estimation
// ─────────────────────────────────────────────────────────────────────────────

// EAPConfig controls the numerical integration grid for EAP estimation.
type EAPConfig struct {
	// ThetaMin / ThetaMax define the integration range (typically -4 to +4).
	ThetaMin float64
	ThetaMax float64
	// Points is the number of quadrature points (more = higher precision, slower).
	Points int
}

// DefaultEAPConfig returns production-ready defaults.
func DefaultEAPConfig() EAPConfig {
	return EAPConfig{ThetaMin: -4.0, ThetaMax: 4.0, Points: 61}
}

// EAP computes the Expected A Posteriori ability estimate and its standard
// deviation (posterior SD) given a slice of item responses.
//
// The prior is assumed to be standard normal N(0,1), which reflects the
// population distribution of student abilities on the θ-scale.
//
// Returns (thetaEAP, posteriorSD).
func EAP(responses []Response, cfg EAPConfig) (theta, sd float64) {
	if len(responses) == 0 {
		return 0.0, 1.0 // fall back to prior mean and SD
	}

	step := (cfg.ThetaMax - cfg.ThetaMin) / float64(cfg.Points-1)

	// Build quadrature points and un-normalised posterior weights.
	thetas := make([]float64, cfg.Points)
	weights := make([]float64, cfg.Points)
	sumW := 0.0

	for i := 0; i < cfg.Points; i++ {
		t := cfg.ThetaMin + float64(i)*step
		thetas[i] = t
		// Prior: standard normal density (log for numerical stability)
		logPrior := -0.5 * t * t
		// Likelihood: product over all responses
		logLike := logLikelihood(t, responses)
		w := math.Exp(logPrior + logLike)
		weights[i] = w
		sumW += w
	}

	if sumW == 0 {
		return 0.0, 1.0
	}

	// Posterior mean (EAP)
	mean := 0.0
	for i, t := range thetas {
		mean += t * weights[i] / sumW
	}

	// Posterior variance
	variance := 0.0
	for i, t := range thetas {
		diff := t - mean
		variance += diff * diff * weights[i] / sumW
	}

	return ClampTheta(mean), math.Sqrt(variance)
}

// ─────────────────────────────────────────────────────────────────────────────
// MLE estimation
// ─────────────────────────────────────────────────────────────────────────────

// MLEConfig controls the Newton-Raphson MLE solver.
type MLEConfig struct {
	// MaxIter is the maximum number of Newton-Raphson iterations.
	MaxIter int
	// Tolerance is the convergence threshold for |Δθ|.
	Tolerance float64
	// InitTheta is the starting point for the search.
	InitTheta float64
}

// DefaultMLEConfig returns sensible defaults.
func DefaultMLEConfig() MLEConfig {
	return MLEConfig{MaxIter: 50, Tolerance: 1e-6, InitTheta: 0.0}
}

// MLE finds the θ that maximises the log-likelihood of the observed responses
// using Newton-Raphson iteration.
//
// Returns the MLE estimate and a bool indicating convergence.
// When all responses are correct (or all wrong) MLE is undefined; in that case
// the function returns the boundary value ±3.5 and converged = false.
func MLE(responses []Response, cfg MLEConfig) (theta float64, converged bool) {
	if len(responses) == 0 {
		return 0.0, false
	}

	// Edge-case detection: all-correct or all-wrong → MLE ±∞
	allCorrect, allWrong := true, true
	for _, r := range responses {
		if !r.Correct {
			allCorrect = false
		}
		if r.Correct {
			allWrong = false
		}
	}
	if allCorrect {
		return ClampTheta(3.5), false
	}
	if allWrong {
		return ClampTheta(-3.5), false
	}

	t := cfg.InitTheta
	for iter := 0; iter < cfg.MaxIter; iter++ {
		score, info := scoreAndInfo(t, responses)
		if info == 0 {
			break
		}
		delta := score / info
		t = ClampTheta(t + delta)
		if math.Abs(delta) < cfg.Tolerance {
			return t, true
		}
	}
	return t, false
}

// ─────────────────────────────────────────────────────────────────────────────
// Shared helpers
// ─────────────────────────────────────────────────────────────────────────────

// logLikelihood returns log P(responses | θ) — the sum of log P_i or log(1-P_i)
// for correct/wrong responses respectively.
func logLikelihood(theta float64, responses []Response) float64 {
	ll := 0.0
	for _, r := range responses {
		p := Probability(theta, r.Params)
		// Clamp to avoid log(0)
		p = math.Max(1e-10, math.Min(1-1e-10, p))
		if r.Correct {
			ll += math.Log(p)
		} else {
			ll += math.Log(1 - p)
		}
	}
	return ll
}

// scoreAndInfo returns the first and second derivatives of the log-likelihood
// (i.e. the score function and negative observed information) needed for
// Newton-Raphson MLE.
//
//	score = Σ [u_i - P_i] · P'_i / [P_i(1-P_i)]
//	info  = Σ [P'_i]² / [P_i(1-P_i)]   (observed Fisher information)
func scoreAndInfo(theta float64, responses []Response) (score, info float64) {
	for _, r := range responses {
		p := Probability(theta, r.Params)
		p = math.Max(1e-10, math.Min(1-1e-10, p))
		pPrime := Derivative(theta, r.Params)
		denom := p * (1 - p)
		if denom == 0 {
			continue
		}
		u := 0.0
		if r.Correct {
			u = 1.0
		}
		score += (u - p) * pPrime / denom
		info += pPrime * pPrime / denom
	}
	return
}

// AccumulatedInformation returns the total Fisher information accumulated so
// far from a set of responses at the current ability estimate.
func AccumulatedInformation(theta float64, responses []Response) float64 {
	total := 0.0
	for _, r := range responses {
		total += FisherInformation(theta, r.Params)
	}
	return total
}
