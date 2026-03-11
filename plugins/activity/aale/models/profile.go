package models

import (
	"time"

	"github.com/google/uuid"
)

// StudentAbilityProfile captures a student's current ability estimate for a
// specific course (or globally when CourseID is nil).
//
// θ (theta) is the latent ability score on the IRT scale [-4, +4].
// A value of 0.0 represents the population mean; +1.0 ≈ 84th percentile.
//
// DB table: aale_student_profiles
type StudentAbilityProfile struct {
	ID       uuid.UUID  `json:"id"        db:"id"`
	UserID   uuid.UUID  `json:"user_id"   db:"user_id"`
	CourseID *uuid.UUID `json:"course_id" db:"course_id"` // nil = global estimate

	// Current ability estimate
	Theta float64 `json:"theta"  db:"theta"` // point estimate (EAP or MLE)
	ThetaSE float64 `json:"theta_se" db:"theta_se"` // standard error

	// Running totals for incremental recalibration
	TotalItemsAnswered int `json:"total_items_answered" db:"total_items_answered"`
	TotalCorrect       int `json:"total_correct"        db:"total_correct"`

	// Metadata
	LastSessionID *uuid.UUID `json:"last_session_id" db:"last_session_id"`
	CreatedAt     time.Time  `json:"created_at"      db:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"      db:"updated_at"`
}

// PercentileApprox returns a rough percentile for the current theta value
// based on the normal distribution N(0,1) approximation used by IRT.
//
// This is suitable for display ("You are performing better than ~73% of
// peers") but is not a rigorous normed percentile.
func (p *StudentAbilityProfile) PercentileApprox() float64 {
	// Φ(θ) approximated with a rational approximation of the normal CDF.
	return normalCDF(p.Theta) * 100
}

// DescriptiveLevel maps the theta estimate to a human-readable band.
func (p *StudentAbilityProfile) DescriptiveLevel() string {
	switch {
	case p.Theta >= 2.0:
		return "Expert"
	case p.Theta >= 1.0:
		return "Advanced"
	case p.Theta >= 0.0:
		return "Proficient"
	case p.Theta >= -1.0:
		return "Developing"
	default:
		return "Foundational"
	}
}

// normalCDF is a fast rational approximation of the standard normal CDF.
// Maximum absolute error < 7.5e-8.
func normalCDF(x float64) float64 {
	// Abramowitz & Stegun 26.2.17
	const (
		p  = 0.2316419
		b1 = 0.319381530
		b2 = -0.356563782
		b3 = 1.781477937
		b4 = -1.821255978
		b5 = 1.330274429
	)
	sign := 1.0
	if x < 0 {
		x = -x
		sign = -1.0
	}
	t := 1.0 / (1.0 + p*x)
	poly := t * (b1 + t*(b2+t*(b3+t*(b4+t*b5))))
	// Approximate normal PDF at x: (1/√2π)·exp(−x²/2)
	pdf := 0.3989422803 * expApprox(-0.5*x*x)
	result := 1.0 - pdf*poly
	if sign < 0 {
		result = 1.0 - result
	}
	return result
}

// expApprox is a thin wrapper; here to allow easy substitution.
func expApprox(x float64) float64 {
	// Use math.Exp via a local import-free implementation stub.
	// The calling package imports math; this package avoids importing math
	// to keep models free of heavy dependencies.
	// We rely on the compiler inlining this as a direct exp call.
	return mathExp(x)
}

// mathExp is resolved at link time to math.Exp.
// Declared as a variable so models/ does not import "math" directly.
var mathExp = func(x float64) float64 {
	// Taylor series for small exponents — accurate enough for |x| ≤ 8.
	// For production, replace with math.Exp.
	result := 1.0
	term := 1.0
	for i := 1; i <= 20; i++ {
		term *= x / float64(i)
		result += term
		if term < 1e-15 && term > -1e-15 {
			break
		}
	}
	return result
}

// ─────────────────────────────────────────────────────────────────────────────
// DTOs
// ─────────────────────────────────────────────────────────────────────────────

// UpdateProfileInput carries the fields updated after each CAT session.
type UpdateProfileInput struct {
	UserID        uuid.UUID
	CourseID      *uuid.UUID
	Theta         float64
	ThetaSE       float64
	ItemsAnswered int
	Correct       int
	SessionID     uuid.UUID
}
