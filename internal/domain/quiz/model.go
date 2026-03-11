package quiz

import (
	"time"

	"github.com/google/uuid"
)

// ── Enums ─────────────────────────────────────────────────────────────────────

type QuizStatus string

const (
	StatusDraft     QuizStatus = "draft"
	StatusPublished QuizStatus = "published"
	StatusArchived  QuizStatus = "archived"
)

type AttemptStatus string

const (
	AttemptInProgress AttemptStatus = "in_progress"
	AttemptSubmitted  AttemptStatus = "submitted"
	AttemptGraded     AttemptStatus = "graded"
	AttemptExpired    AttemptStatus = "expired"
)

type ShowResults string

const (
	ShowImmediate ShowResults = "immediate"
	ShowAfterDue  ShowResults = "after_due"
	ShowNever     ShowResults = "never"
)

// ── Core models ───────────────────────────────────────────────────────────────

// Quiz is the top-level quiz entity.
type Quiz struct {
	ID           uuid.UUID  `json:"id"`
	CourseID     *uuid.UUID `json:"course_id,omitempty"`
	ActivityID   *uuid.UUID `json:"activity_id,omitempty"`
	Title        string     `json:"title"`
	Description  string     `json:"description"`
	Instructions string     `json:"instructions"`

	// Timing
	TimeLimitMins int        `json:"time_limit_mins"` // 0 = unlimited
	StartDate     *time.Time `json:"start_date,omitempty"`
	EndDate       *time.Time `json:"end_date,omitempty"`

	// Attempt rules
	MaxAttempts int     `json:"max_attempts"` // 0 = unlimited
	PassScore   float64 `json:"pass_score"`   // percentage 0-100

	// Behaviour flags
	ShuffleQuestions bool        `json:"shuffle_questions"`
	ShuffleOptions   bool        `json:"shuffle_options"`
	AllowReview      bool        `json:"allow_review"`
	ShowResults      ShowResults `json:"show_results"`

	Status    QuizStatus `json:"status"`
	CreatedBy uuid.UUID  `json:"created_by"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`

	// Eager-loaded
	Questions []QuizQuestion `json:"questions,omitempty"`
}

// QuizQuestion is a question included in a quiz (with optional point override).
type QuizQuestion struct {
	ID         uuid.UUID `json:"id"`
	QuizID     uuid.UUID `json:"quiz_id"`
	QuestionID uuid.UUID `json:"question_id"`
	Position   int       `json:"position"`
	Points     float64   `json:"points"` // 0 = use question's default

	// Denormalised question preview fields (read-only)
	QuestionTitle string `json:"question_title,omitempty"`
	QuestionType  string `json:"question_type,omitempty"`
	MaxScore      float64 `json:"max_score,omitempty"`
}

// QuizAttempt represents one student attempt at a quiz.
type QuizAttempt struct {
	ID            uuid.UUID     `json:"id"`
	QuizID        uuid.UUID     `json:"quiz_id"`
	UserID        uuid.UUID     `json:"user_id"`
	AttemptNumber int           `json:"attempt_number"`
	Status        AttemptStatus `json:"status"`

	StartedAt   time.Time  `json:"started_at"`
	SubmittedAt *time.Time `json:"submitted_at,omitempty"`
	GradedAt    *time.Time `json:"graded_at,omitempty"`
	ExpiresAt   *time.Time `json:"expires_at,omitempty"`

	Score      float64 `json:"score"`
	MaxScore   float64 `json:"max_score"`
	Percentage float64 `json:"percentage"`
	Passed     bool    `json:"passed"`
	TimeSpent  int     `json:"time_spent_secs"`

	// Eager-loaded
	Responses []AttemptResponse `json:"responses,omitempty"`

	// Denormalised
	QuizTitle    string     `json:"quiz_title,omitempty"`
	UserFullName string     `json:"user_full_name,omitempty"`
}

// AttemptResponse is a single question's answer within an attempt.
type AttemptResponse struct {
	ID         uuid.UUID `json:"id"`
	AttemptID  uuid.UUID `json:"attempt_id"`
	QuestionID uuid.UUID `json:"question_id"`

	// Raw responses (mutually exclusive depending on question type)
	ResponseText    string   `json:"response_text,omitempty"`
	SelectedOptions []string `json:"selected_options,omitempty"` // option IDs

	IsCorrect  *bool   `json:"is_correct,omitempty"`
	Score      float64 `json:"score"`
	Feedback   string  `json:"feedback,omitempty"`
	AnsweredAt time.Time `json:"answered_at"`
}

// ── DTOs ──────────────────────────────────────────────────────────────────────

type CreateQuizInput struct {
	CourseID     *uuid.UUID `json:"course_id"`
	ActivityID   *uuid.UUID `json:"activity_id"`
	Title        string     `json:"title" validate:"required,min=3,max=200"`
	Description  string     `json:"description"`
	Instructions string     `json:"instructions"`

	TimeLimitMins    int        `json:"time_limit_mins"`
	MaxAttempts      int        `json:"max_attempts"`
	PassScore        float64    `json:"pass_score"`
	StartDate        *time.Time `json:"start_date"`
	EndDate          *time.Time `json:"end_date"`
	ShuffleQuestions bool       `json:"shuffle_questions"`
	ShuffleOptions   bool       `json:"shuffle_options"`
	AllowReview      bool       `json:"allow_review"`
	ShowResults      ShowResults `json:"show_results"`

	CreatedBy uuid.UUID `json:"-"`
}

type UpdateQuizInput struct {
	Title        *string     `json:"title"`
	Description  *string     `json:"description"`
	Instructions *string     `json:"instructions"`
	TimeLimitMins *int       `json:"time_limit_mins"`
	MaxAttempts  *int        `json:"max_attempts"`
	PassScore    *float64    `json:"pass_score"`
	StartDate    *time.Time  `json:"start_date"`
	EndDate      *time.Time  `json:"end_date"`
	ShuffleQuestions *bool   `json:"shuffle_questions"`
	ShuffleOptions   *bool   `json:"shuffle_options"`
	AllowReview  *bool       `json:"allow_review"`
	ShowResults  *ShowResults `json:"show_results"`
	Status       *QuizStatus  `json:"status"`
}

type AddQuestionInput struct {
	QuestionID uuid.UUID `json:"question_id" validate:"required"`
	Position   int       `json:"position"`
	Points     float64   `json:"points"`
}

type ReorderQuestionsInput struct {
	QuestionIDs []uuid.UUID `json:"question_ids" validate:"required"`
}

type StartAttemptInput struct {
	QuizID uuid.UUID
	UserID uuid.UUID
}

type SubmitResponseInput struct {
	AttemptID       uuid.UUID `json:"-"`
	QuestionID      uuid.UUID `json:"question_id" validate:"required"`
	ResponseText    string    `json:"response_text"`
	SelectedOptions []string  `json:"selected_options"`
}

type SubmitAttemptInput struct {
	AttemptID  uuid.UUID
	UserID     uuid.UUID
	TimeSpent  int
}

type ListAttemptsFilter struct {
	QuizID  *uuid.UUID
	UserID  *uuid.UUID
	Status  *AttemptStatus
	Page    int
	PerPage int
}

type ListQuizzesFilter struct {
	CourseID *uuid.UUID
	Status   *QuizStatus
	Search   string
	Page     int
	PerPage  int
}

type ListQuizzesResult struct {
	Quizzes    []Quiz `json:"quizzes"`
	TotalCount int    `json:"total_count"`
	Page       int    `json:"page"`
	PerPage    int    `json:"per_page"`
}

// GradeResult is the outcome of auto-grading an attempt.
type GradeResult struct {
	AttemptID  uuid.UUID `json:"attempt_id"`
	Score      float64   `json:"score"`
	MaxScore   float64   `json:"max_score"`
	Percentage float64   `json:"percentage"`
	Passed     bool      `json:"passed"`
	Pending    bool      `json:"pending"` // true if manual grading needed
}

// QuizWithStats is a quiz plus aggregated attempt statistics.
type QuizWithStats struct {
	Quiz
	AttemptCount   int     `json:"attempt_count"`
	AvgScore       float64 `json:"avg_score"`
	PassRate       float64 `json:"pass_rate"`
	QuestionCount  int     `json:"question_count"`
}
