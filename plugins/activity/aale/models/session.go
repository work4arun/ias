package models

import (
	"time"

	"github.com/google/uuid"
	"github.com/iassist/lms/plugins/activity/aale/engine"
)

// AdaptiveSession represents one student's run through an AALE activity.
//
// Each session tracks the evolving theta estimate, the sequence of items
// administered, and the responses given.  When the stopping criterion fires
// the session is marked Completed and a final grade is computed.
//
// DB table: aale_sessions
type AdaptiveSession struct {
	ID         uuid.UUID  `json:"id"          db:"id"`
	ActivityID uuid.UUID  `json:"activity_id" db:"activity_id"`
	UserID     uuid.UUID  `json:"user_id"     db:"user_id"`
	CourseID   *uuid.UUID `json:"course_id"   db:"course_id"`

	// CAT state
	CurrentTheta    float64 `json:"current_theta"    db:"current_theta"`
	CurrentThetaSE  float64 `json:"current_theta_se" db:"current_theta_se"`
	AccumulatedInfo float64 `json:"accumulated_info" db:"accumulated_info"`
	ItemsAnswered   int     `json:"items_answered"   db:"items_answered"`
	CorrectAnswers  int     `json:"correct_answers"  db:"correct_answers"`

	// Configuration snapshot (frozen at session start)
	MaxItems         int     `json:"max_items"          db:"max_items"`
	MinItems         int     `json:"min_items"          db:"min_items"`
	TargetSE         float64 `json:"target_se"          db:"target_se"`
	TimeLimitSeconds int     `json:"time_limit_seconds" db:"time_limit_seconds"`

	// Outcome
	Completed  bool                    `json:"completed"    db:"completed"`
	StopReason engine.StopReason       `json:"stop_reason"  db:"stop_reason"`
	FinalScore float64                 `json:"final_score"  db:"final_score"`
	MaxScore   float64                 `json:"max_score"    db:"max_score"`

	StartedAt   time.Time  `json:"started_at"    db:"started_at"`
	CompletedAt *time.Time `json:"completed_at"  db:"completed_at"`

	// Eager-loaded
	Items []SessionItem `json:"items,omitempty" db:"-"`
}

// SessionItem records a single item administered within a session, including
// the student's response and the scoring outcome.
//
// DB table: aale_session_items
type SessionItem struct {
	ID        uuid.UUID `json:"id"          db:"id"`
	SessionID uuid.UUID `json:"session_id"  db:"session_id"`
	QuestionID uuid.UUID `json:"question_id" db:"question_id"`
	Position  int       `json:"position"    db:"position"` // 1-based order

	// Ability estimate BEFORE this item was administered.
	ThetaBefore   float64 `json:"theta_before"    db:"theta_before"`
	ThetaAfter    float64 `json:"theta_after"     db:"theta_after"`
	SEBefore      float64 `json:"se_before"       db:"se_before"`
	SEAfter       float64 `json:"se_after"        db:"se_after"`
	InfoGain      float64 `json:"info_gain"       db:"info_gain"`

	// IRT params snapshot (so historical re-analysis is possible even after
	// item recalibration).
	IRTParamA float64 `json:"irt_param_a" db:"irt_param_a"`
	IRTParamB float64 `json:"irt_param_b" db:"irt_param_b"`
	IRTParamC float64 `json:"irt_param_c" db:"irt_param_c"`

	// Response data
	ResponseText    string   `json:"response_text,omitempty"    db:"response_text"`
	SelectedOptions []string `json:"selected_options,omitempty" db:"-"` // stored as JSON in DB
	IsCorrect       bool     `json:"is_correct"                 db:"is_correct"`
	Score           float64  `json:"score"                      db:"score"`
	MaxScore        float64  `json:"max_score"                  db:"max_score"`

	AnsweredAt time.Time `json:"answered_at" db:"answered_at"`
}

// ─────────────────────────────────────────────────────────────────────────────
// DTOs
// ─────────────────────────────────────────────────────────────────────────────

// CreateSessionInput initialises a new adaptive session.
type CreateSessionInput struct {
	ActivityID       uuid.UUID
	UserID           uuid.UUID
	CourseID         *uuid.UUID
	MaxItems         int
	MinItems         int
	TargetSE         float64
	TimeLimitSeconds int
	InitialTheta     float64 // typically 0.0 (prior mean) or the student's profile theta
}

// RecordItemInput persists an administered item and its response.
type RecordItemInput struct {
	SessionID   uuid.UUID
	QuestionID  uuid.UUID
	Position    int
	ThetaBefore float64
	ThetaAfter  float64
	SEBefore    float64
	SEAfter     float64
	InfoGain    float64
	IRTParamA   float64
	IRTParamB   float64
	IRTParamC   float64

	ResponseText    string
	SelectedOptions []string
	IsCorrect       bool
	Score           float64
	MaxScore        float64
}

// SessionSummary is the read-only view returned to clients after session
// completion.
type SessionSummary struct {
	SessionID     uuid.UUID         `json:"session_id"`
	UserID        uuid.UUID         `json:"user_id"`
	FinalTheta    float64           `json:"final_theta"`
	FinalThetaSE  float64           `json:"final_theta_se"`
	ItemsAnswered int               `json:"items_answered"`
	CorrectCount  int               `json:"correct_count"`
	Score         float64           `json:"score"`
	MaxScore      float64           `json:"max_score"`
	Percentage    float64           `json:"percentage"`
	AbilityLevel  string            `json:"ability_level"`
	StopReason    engine.StopReason `json:"stop_reason"`
	Duration      int               `json:"duration_seconds"`
	Items         []SessionItem     `json:"items,omitempty"`
}

// NextItemPayload is sent to the student browser to instruct it to load the
// next question.
type NextItemPayload struct {
	SessionID        string  `json:"session_id"`
	QuestionID       string  `json:"question_id"`
	Position         int     `json:"position"`
	ThetaEstimate    float64 `json:"theta_estimate"`
	ProgressPercent  float64 `json:"progress_percent"`
	ItemsAnswered    int     `json:"items_answered"`
	MaxItems         int     `json:"max_items"`
	Completed        bool    `json:"completed"`
	StopReason       string  `json:"stop_reason,omitempty"`
}
