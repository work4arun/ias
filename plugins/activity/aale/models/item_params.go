// Package models defines the persistent domain entities for the AALE plugin.
package models

import (
	"time"

	"github.com/google/uuid"
)

// ItemCalibration stores the calibrated IRT parameters for a question.
//
// One row exists per question that has been used in AALE sessions.
// Parameters are updated online as more response data accumulates.
//
// DB table: aale_item_calibrations
type ItemCalibration struct {
	ID uuid.UUID `json:"id" db:"id"`

	// QuestionID references the question bank question.
	QuestionID uuid.UUID `json:"question_id" db:"question_id"`

	// IRT parameters (3PL model)
	ParamA float64 `json:"param_a" db:"param_a"` // discrimination
	ParamB float64 `json:"param_b" db:"param_b"` // difficulty
	ParamC float64 `json:"param_c" db:"param_c"` // pseudo-guessing

	// Calibration quality indicators
	NTotal    int     `json:"n_total"    db:"n_total"`    // total responses seen
	NCorrect  int     `json:"n_correct"  db:"n_correct"`  // correct responses
	IsSeeded  bool    `json:"is_seeded"  db:"is_seeded"`  // true = default params, not calibrated
	FitRMSEA  float64 `json:"fit_rmsea"  db:"fit_rmsea"`  // RMSEA fit statistic (0 = perfect)

	CreatedAt time.Time `json:"created_at" db:"created_at"`
	UpdatedAt time.Time `json:"updated_at" db:"updated_at"`
}

// IsCalibrated returns true if this calibration is based on real data.
func (ic *ItemCalibration) IsCalibrated() bool {
	return !ic.IsSeeded && ic.NTotal >= 30
}

// ─────────────────────────────────────────────────────────────────────────────
// DTOs
// ─────────────────────────────────────────────────────────────────────────────

// UpsertCalibrationInput is used to create or update an ItemCalibration row.
type UpsertCalibrationInput struct {
	QuestionID uuid.UUID
	ParamA     float64
	ParamB     float64
	ParamC     float64
	NTotal     int
	NCorrect   int
	IsSeeded   bool
}
