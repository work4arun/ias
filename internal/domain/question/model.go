// Package question implements the Question Bank domain for iAssist LMS.
// It supports multiple question types, hierarchical categories, tagging,
// difficulty levels, and versioning.
package question

import (
	"time"

	"github.com/google/uuid"
)

// ─────────────────────────────────────────────────────────────────────────────
// Enumerations
// ─────────────────────────────────────────────────────────────────────────────

type QuestionType string

const (
	TypeMCQ           QuestionType = "mcq"            // single correct option
	TypeMultipleAnswer QuestionType = "multiple_answer" // one or more correct options
	TypeTrueFalse     QuestionType = "true_false"
	TypeShortAnswer   QuestionType = "short_answer"
	TypeEssay         QuestionType = "essay"
	TypeCoding        QuestionType = "coding"
	TypeFillBlank     QuestionType = "fill_blank"
)

func (t QuestionType) IsValid() bool {
	switch t {
	case TypeMCQ, TypeMultipleAnswer, TypeTrueFalse,
		TypeShortAnswer, TypeEssay, TypeCoding, TypeFillBlank:
		return true
	}
	return false
}

func (t QuestionType) Label() string {
	labels := map[QuestionType]string{
		TypeMCQ:            "Multiple Choice",
		TypeMultipleAnswer: "Multiple Answer",
		TypeTrueFalse:      "True / False",
		TypeShortAnswer:    "Short Answer",
		TypeEssay:          "Essay",
		TypeCoding:         "Coding Problem",
		TypeFillBlank:      "Fill in the Blank",
	}
	if l, ok := labels[t]; ok {
		return l
	}
	return string(t)
}

type Difficulty string

const (
	DifficultyEasy   Difficulty = "easy"
	DifficultyMedium Difficulty = "medium"
	DifficultyHard   Difficulty = "hard"
	DifficultyExpert Difficulty = "expert"
)

func (d Difficulty) IsValid() bool {
	switch d {
	case DifficultyEasy, DifficultyMedium, DifficultyHard, DifficultyExpert:
		return true
	}
	return false
}

// ─────────────────────────────────────────────────────────────────────────────
// Domain entities
// ─────────────────────────────────────────────────────────────────────────────

// Category represents a hierarchical grouping of questions.
type Category struct {
	ID          uuid.UUID  `json:"id"`
	Name        string     `json:"name"`
	Description string     `json:"description"`
	ParentID    *uuid.UUID `json:"parent_id,omitempty"`
	CourseID    *uuid.UUID `json:"course_id,omitempty"` // nil = global bank
	CreatedBy   uuid.UUID  `json:"created_by"`
	CreatedAt   time.Time  `json:"created_at"`
	Children    []Category `json:"children,omitempty"`
}

// Question is the core question entity.
type Question struct {
	ID           uuid.UUID    `json:"id"`
	CategoryID   *uuid.UUID   `json:"category_id,omitempty"`
	QuestionType QuestionType `json:"question_type"`
	Title        string       `json:"title"`       // internal admin label
	Body         string       `json:"body"`        // Markdown-rendered question text
	Difficulty   Difficulty   `json:"difficulty"`
	MaxScore     float64      `json:"max_score"`
	Tags         []string     `json:"tags"`
	Hint         *string      `json:"hint,omitempty"`
	Explanation  *string      `json:"explanation,omitempty"` // shown after submission
	IsPublic     bool         `json:"is_public"`
	Version      int          `json:"version"`
	ParentID     *uuid.UUID   `json:"parent_id,omitempty"` // for versioning chain
	Options      []Option     `json:"options,omitempty"`   // for MCQ / TF / multiple_answer
	CodingConfig *CodingConfig `json:"coding_config,omitempty"`
	CreatedBy    uuid.UUID    `json:"created_by"`
	CreatedAt    time.Time    `json:"created_at"`
	UpdatedAt    time.Time    `json:"updated_at"`
}

// Option is a single answer choice for choice-based questions.
type Option struct {
	ID         uuid.UUID `json:"id"`
	QuestionID uuid.UUID `json:"question_id"`
	Body       string    `json:"body"`
	IsCorrect  bool      `json:"is_correct"`
	Position   int       `json:"position"`
	Feedback   *string   `json:"feedback,omitempty"` // per-option feedback
}

// CodingConfig holds metadata for coding-type questions.
type CodingConfig struct {
	Language       string     `json:"language"`       // python | go | java | c
	StarterCode    string     `json:"starter_code"`   // boilerplate shown to student
	SolutionCode   string     `json:"solution_code"`  // reference solution (hidden)
	TestCases      []TestCase `json:"test_cases"`
	TimeoutSeconds int        `json:"timeout_seconds"` // default 5
	MemoryLimitMB  int        `json:"memory_limit_mb"` // default 256
}

// TestCase is a single input/output pair for a coding question.
type TestCase struct {
	ID             string `json:"id"`
	Input          string `json:"input"`
	ExpectedOutput string `json:"expected_output"`
	IsHidden       bool   `json:"is_hidden"` // hidden test cases not shown to students
	Points         float64 `json:"points"`
}

// ─────────────────────────────────────────────────────────────────────────────
// DTOs
// ─────────────────────────────────────────────────────────────────────────────

type CreateQuestionInput struct {
	CategoryID   *uuid.UUID   `json:"category_id"`
	QuestionType QuestionType `json:"question_type" validate:"required"`
	Title        string       `json:"title"         validate:"required,min=2,max=255"`
	Body         string       `json:"body"          validate:"required,min=5"`
	Difficulty   Difficulty   `json:"difficulty"    validate:"required"`
	MaxScore     float64      `json:"max_score"     validate:"gte=0"`
	Tags         []string     `json:"tags"`
	Hint         *string      `json:"hint"`
	Explanation  *string      `json:"explanation"`
	IsPublic     bool         `json:"is_public"`
	Options      []CreateOptionInput  `json:"options"`
	CodingConfig *CodingConfig        `json:"coding_config"`
}

type CreateOptionInput struct {
	Body      string  `json:"body"       validate:"required"`
	IsCorrect bool    `json:"is_correct"`
	Position  int     `json:"position"`
	Feedback  *string `json:"feedback"`
}

type UpdateQuestionInput struct {
	CategoryID  *uuid.UUID   `json:"category_id"`
	Title       *string      `json:"title"`
	Body        *string      `json:"body"`
	Difficulty  *Difficulty  `json:"difficulty"`
	MaxScore    *float64     `json:"max_score"`
	Tags        []string     `json:"tags"`
	Hint        *string      `json:"hint"`
	Explanation *string      `json:"explanation"`
	IsPublic    *bool        `json:"is_public"`
	Options     []CreateOptionInput `json:"options"`
}

type ListQuestionsFilter struct {
	CategoryID   *uuid.UUID
	QuestionType *QuestionType
	Difficulty   *Difficulty
	Search       string
	Tags         []string
	CourseID     *uuid.UUID
	IsPublic     *bool
	CreatedBy    *uuid.UUID
	Page         int
	PageSize     int
}

type ListQuestionsResult struct {
	Questions  []Question `json:"questions"`
	TotalCount int64      `json:"total_count"`
	Page       int        `json:"page"`
	PageSize   int        `json:"page_size"`
}

type CreateCategoryInput struct {
	Name        string     `json:"name"        validate:"required,min=2,max=128"`
	Description string     `json:"description"`
	ParentID    *uuid.UUID `json:"parent_id"`
	CourseID    *uuid.UUID `json:"course_id"`
}

// AllQuestionTypes returns all available question types with their labels.
func AllQuestionTypes() []map[string]string {
	types := []QuestionType{
		TypeMCQ, TypeMultipleAnswer, TypeTrueFalse,
		TypeShortAnswer, TypeEssay, TypeCoding, TypeFillBlank,
	}
	out := make([]map[string]string, len(types))
	for i, t := range types {
		out[i] = map[string]string{"value": string(t), "label": t.Label()}
	}
	return out
}

// AllDifficulties returns all difficulty levels.
func AllDifficulties() []string {
	return []string{"easy", "medium", "hard", "expert"}
}
