package gradebook

import (
	"time"

	"github.com/google/uuid"
)

// ── Enums ─────────────────────────────────────────────────────────────────────

type ItemType string

const (
	ItemQuiz          ItemType = "quiz"
	ItemAssignment    ItemType = "assignment"
	ItemExam          ItemType = "exam"
	ItemParticipation ItemType = "participation"
	ItemProject       ItemType = "project"
	ItemCustom        ItemType = "custom"
)

type SubmissionStatus string

const (
	SubDraft     SubmissionStatus = "draft"
	SubSubmitted SubmissionStatus = "submitted"
	SubGraded    SubmissionStatus = "graded"
	SubLate      SubmissionStatus = "late"
)

// Letter grade thresholds (configurable per institution)
var LetterGradeThresholds = []struct {
	Min    float64
	Letter string
}{
	{90, "A"},
	{80, "B"},
	{70, "C"},
	{60, "D"},
	{0, "F"},
}

// ── Core models ───────────────────────────────────────────────────────────────

// GradeItem is a single gradable component of a course (quiz, assignment, etc.).
type GradeItem struct {
	ID          uuid.UUID  `json:"id"`
	CourseID    uuid.UUID  `json:"course_id"`
	ActivityID  *uuid.UUID `json:"activity_id,omitempty"`
	Title       string     `json:"title"`
	Description string     `json:"description"`
	ItemType    ItemType   `json:"item_type"`
	Weight      float64    `json:"weight"`      // % weight in final grade (0-100)
	MaxScore    float64    `json:"max_score"`
	DueDate     *time.Time `json:"due_date,omitempty"`
	IsPublished bool       `json:"is_published"`
	ExtraCredit bool       `json:"extra_credit"`
	Position    int        `json:"position"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

// Grade is a single student's score on a GradeItem.
type Grade struct {
	ID           uuid.UUID  `json:"id"`
	GradeItemID  uuid.UUID  `json:"grade_item_id"`
	UserID       uuid.UUID  `json:"user_id"`
	Score        float64    `json:"score"`
	Feedback     string     `json:"feedback"`
	GradedBy     *uuid.UUID `json:"graded_by,omitempty"`
	GradedAt     *time.Time `json:"graded_at,omitempty"`
	IsPublished  bool       `json:"is_published"`
	SubmissionID *uuid.UUID `json:"submission_id,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`

	// Denormalised
	GradeItemTitle   string    `json:"grade_item_title,omitempty"`
	GradeItemMaxScore float64  `json:"grade_item_max_score,omitempty"`
	GradeItemWeight   float64  `json:"grade_item_weight,omitempty"`
	StudentFullName  string    `json:"student_full_name,omitempty"`
	StudentEmail     string    `json:"student_email,omitempty"`
	GraderFullName   string    `json:"grader_full_name,omitempty"`
}

// Submission is a student's work for an assignment-type grade item.
type Submission struct {
	ID            uuid.UUID        `json:"id"`
	GradeItemID   uuid.UUID        `json:"grade_item_id"`
	UserID        uuid.UUID        `json:"user_id"`
	Content       string           `json:"content"`
	FileURL       string           `json:"file_url"`
	Status        SubmissionStatus `json:"status"`
	AttemptNumber int              `json:"attempt_number"`
	SubmittedAt   *time.Time       `json:"submitted_at,omitempty"`
	CreatedAt     time.Time        `json:"created_at"`

	// Denormalised
	StudentFullName string  `json:"student_full_name,omitempty"`
	StudentEmail    string  `json:"student_email,omitempty"`
	GradeScore      *float64 `json:"grade_score,omitempty"`
}

// ── Computed views ────────────────────────────────────────────────────────────

// StudentGradebook is the full gradebook for one student in a course.
type StudentGradebook struct {
	CourseID      uuid.UUID       `json:"course_id"`
	CourseTitle   string          `json:"course_title"`
	StudentID     uuid.UUID       `json:"student_id"`
	Items         []GradeItemRow  `json:"items"`
	WeightedTotal float64         `json:"weighted_total"`   // 0-100
	LetterGrade   string          `json:"letter_grade"`
	Submitted     int             `json:"submitted"`        // items with a grade
	Total         int             `json:"total"`            // total published items
}

// GradeItemRow pairs an item with the student's grade (may be nil if ungraded).
type GradeItemRow struct {
	GradeItem
	Grade      *Grade   `json:"grade,omitempty"`
	Percentage *float64 `json:"percentage,omitempty"`
	LetterGrade string  `json:"letter_grade,omitempty"`
	IsLate     bool     `json:"is_late"`
	HasSubmission bool  `json:"has_submission"`
}

// InstructorGradebook is the full class view of a course's gradebook.
type InstructorGradebook struct {
	CourseID  uuid.UUID       `json:"course_id"`
	Items     []GradeItem     `json:"items"`
	Students  []StudentRow    `json:"students"`
}

// StudentRow is one row in the instructor class gradebook.
type StudentRow struct {
	UserID      uuid.UUID          `json:"user_id"`
	FullName    string             `json:"full_name"`
	Email       string             `json:"email"`
	Grades      map[string]Grade   `json:"grades"`       // gradeItemID → Grade
	Total       float64            `json:"total"`
	LetterGrade string             `json:"letter_grade"`
}

// ── DTOs ──────────────────────────────────────────────────────────────────────

type CreateGradeItemInput struct {
	CourseID    uuid.UUID  `json:"course_id"    validate:"required"`
	ActivityID  *uuid.UUID `json:"activity_id"`
	Title       string     `json:"title"        validate:"required,min=2,max=200"`
	Description string     `json:"description"`
	ItemType    ItemType   `json:"item_type"`
	Weight      float64    `json:"weight"`
	MaxScore    float64    `json:"max_score"`
	DueDate     *time.Time `json:"due_date"`
	IsPublished bool       `json:"is_published"`
	ExtraCredit bool       `json:"extra_credit"`
}

type UpdateGradeItemInput struct {
	Title       *string    `json:"title"`
	Description *string    `json:"description"`
	Weight      *float64   `json:"weight"`
	MaxScore    *float64   `json:"max_score"`
	DueDate     *time.Time `json:"due_date"`
	IsPublished *bool      `json:"is_published"`
	ExtraCredit *bool      `json:"extra_credit"`
	Position    *int       `json:"position"`
}

type UpsertGradeInput struct {
	GradeItemID  uuid.UUID  `json:"grade_item_id" validate:"required"`
	UserID       uuid.UUID  `json:"user_id"       validate:"required"`
	Score        float64    `json:"score"`
	Feedback     string     `json:"feedback"`
	IsPublished  bool       `json:"is_published"`
	SubmissionID *uuid.UUID `json:"submission_id"`
	GradedBy     uuid.UUID  `json:"-"`
}

type BulkGradeInput struct {
	GradeItemID uuid.UUID   `json:"grade_item_id"`
	Grades      []UpsertGradeInput `json:"grades"`
}

type CreateSubmissionInput struct {
	GradeItemID uuid.UUID `json:"grade_item_id" validate:"required"`
	UserID      uuid.UUID `json:"-"`
	Content     string    `json:"content"`
	FileURL     string    `json:"file_url"`
}

type GradeSubmissionInput struct {
	SubmissionID uuid.UUID `json:"submission_id"`
	Score        float64   `json:"score"`
	Feedback     string    `json:"feedback"`
	IsPublished  bool      `json:"is_published"`
	GradedBy     uuid.UUID `json:"-"`
}

// LetterGrade derives the letter grade from a percentage score.
func LetterGrade(pct float64) string {
	for _, t := range LetterGradeThresholds {
		if pct >= t.Min {
			return t.Letter
		}
	}
	return "F"
}

// Percentage computes score / maxScore * 100, guarding zero division.
func Percentage(score, maxScore float64) float64 {
	if maxScore == 0 {
		return 0
	}
	return (score / maxScore) * 100
}
