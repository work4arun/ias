package question

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
)

// Service defines the business logic for the question bank.
type Service interface {
	// Questions
	Create(ctx context.Context, creatorID uuid.UUID, input CreateQuestionInput) (*Question, error)
	Get(ctx context.Context, id uuid.UUID) (*Question, error)
	Update(ctx context.Context, id, callerID uuid.UUID, input UpdateQuestionInput) (*Question, error)
	Delete(ctx context.Context, id, callerID uuid.UUID) error
	List(ctx context.Context, f ListQuestionsFilter) (ListQuestionsResult, error)
	CreateVersion(ctx context.Context, id, callerID uuid.UUID) (*Question, error)

	// Categories
	CreateCategory(ctx context.Context, creatorID uuid.UUID, input CreateCategoryInput) (*Category, error)
	ListCategories(ctx context.Context, courseID *uuid.UUID) ([]Category, error)
	DeleteCategory(ctx context.Context, id uuid.UUID) error
}

type service struct {
	repo Repository
}

func NewService(repo Repository) Service {
	return &service{repo: repo}
}

// ─────────────────────────────────────────────────────────────────────────────
// Questions
// ─────────────────────────────────────────────────────────────────────────────

func (s *service) Create(ctx context.Context, creatorID uuid.UUID, input CreateQuestionInput) (*Question, error) {
	if !input.QuestionType.IsValid() {
		return nil, fmt.Errorf("question: invalid type %q", input.QuestionType)
	}
	if input.Difficulty == "" {
		input.Difficulty = DifficultyMedium
	}
	if !input.Difficulty.IsValid() {
		return nil, fmt.Errorf("question: invalid difficulty %q", input.Difficulty)
	}
	if input.MaxScore <= 0 {
		input.MaxScore = 1.0
	}

	q := &Question{
		ID:           uuid.New(),
		CategoryID:   input.CategoryID,
		QuestionType: input.QuestionType,
		Title:        input.Title,
		Body:         input.Body,
		Difficulty:   input.Difficulty,
		MaxScore:     input.MaxScore,
		Tags:         input.Tags,
		Hint:         input.Hint,
		Explanation:  input.Explanation,
		IsPublic:     input.IsPublic,
		Version:      1,
		CreatedBy:    creatorID,
	}

	if err := s.repo.CreateQuestion(ctx, q); err != nil {
		return nil, fmt.Errorf("question.Create: %w", err)
	}

	// Create options for choice-based types
	if len(input.Options) > 0 {
		opts := make([]Option, len(input.Options))
		for i, o := range input.Options {
			opts[i] = Option{
				ID:        uuid.New(),
				QuestionID: q.ID,
				Body:      o.Body,
				IsCorrect: o.IsCorrect,
				Position:  o.Position,
				Feedback:  o.Feedback,
			}
		}
		if err := s.repo.CreateOptions(ctx, q.ID, opts); err != nil {
			return nil, fmt.Errorf("question.Create: options: %w", err)
		}
		q.Options = opts
	}

	// Store coding config in the question settings (JSONB) for coding type
	if input.QuestionType == TypeCoding && input.CodingConfig != nil {
		q.CodingConfig = input.CodingConfig
	}

	return q, nil
}

func (s *service) Get(ctx context.Context, id uuid.UUID) (*Question, error) {
	return s.repo.GetQuestion(ctx, id)
}

func (s *service) Update(ctx context.Context, id, callerID uuid.UUID, input UpdateQuestionInput) (*Question, error) {
	q, err := s.repo.GetQuestion(ctx, id)
	if err != nil {
		return nil, err
	}

	if q.CreatedBy != callerID {
		return nil, fmt.Errorf("question: not authorized to edit")
	}

	if input.CategoryID != nil {
		q.CategoryID = input.CategoryID
	}
	if input.Title != nil {
		q.Title = *input.Title
	}
	if input.Body != nil {
		q.Body = *input.Body
	}
	if input.Difficulty != nil {
		q.Difficulty = *input.Difficulty
	}
	if input.MaxScore != nil {
		q.MaxScore = *input.MaxScore
	}
	if input.Tags != nil {
		q.Tags = input.Tags
	}
	if input.Hint != nil {
		q.Hint = input.Hint
	}
	if input.Explanation != nil {
		q.Explanation = input.Explanation
	}
	if input.IsPublic != nil {
		q.IsPublic = *input.IsPublic
	}

	if err := s.repo.UpdateQuestion(ctx, q); err != nil {
		return nil, err
	}

	// Replace options if provided
	if len(input.Options) > 0 {
		if err := s.repo.DeleteOptions(ctx, id); err != nil {
			return nil, err
		}
		opts := make([]Option, len(input.Options))
		for i, o := range input.Options {
			opts[i] = Option{
				ID:        uuid.New(),
				QuestionID: id,
				Body:      o.Body,
				IsCorrect: o.IsCorrect,
				Position:  o.Position,
				Feedback:  o.Feedback,
			}
		}
		if err := s.repo.CreateOptions(ctx, id, opts); err != nil {
			return nil, err
		}
		q.Options = opts
	}

	return q, nil
}

func (s *service) Delete(ctx context.Context, id, callerID uuid.UUID) error {
	q, err := s.repo.GetQuestion(ctx, id)
	if err != nil {
		return err
	}
	if q.CreatedBy != callerID {
		return fmt.Errorf("question: not authorized to delete")
	}
	return s.repo.DeleteQuestion(ctx, id)
}

func (s *service) List(ctx context.Context, f ListQuestionsFilter) (ListQuestionsResult, error) {
	return s.repo.ListQuestions(ctx, f)
}

// CreateVersion clones a question as a new version, preserving the parent lineage.
func (s *service) CreateVersion(ctx context.Context, id, callerID uuid.UUID) (*Question, error) {
	original, err := s.repo.GetQuestion(ctx, id)
	if err != nil {
		return nil, err
	}

	newQ := *original
	newQ.ID = uuid.New()
	newQ.Version = original.Version + 1
	newQ.ParentID = &original.ID
	newQ.CreatedBy = callerID

	if err := s.repo.CreateQuestion(ctx, &newQ); err != nil {
		return nil, fmt.Errorf("question.CreateVersion: %w", err)
	}

	// Clone options
	if len(original.Options) > 0 {
		opts := make([]Option, len(original.Options))
		for i, o := range original.Options {
			opts[i] = Option{
				ID:        uuid.New(),
				QuestionID: newQ.ID,
				Body:      o.Body,
				IsCorrect: o.IsCorrect,
				Position:  o.Position,
				Feedback:  o.Feedback,
			}
		}
		if err := s.repo.CreateOptions(ctx, newQ.ID, opts); err != nil {
			return nil, err
		}
		newQ.Options = opts
	}

	return &newQ, nil
}

// ─────────────────────────────────────────────────────────────────────────────
// Categories
// ─────────────────────────────────────────────────────────────────────────────

func (s *service) CreateCategory(ctx context.Context, creatorID uuid.UUID, input CreateCategoryInput) (*Category, error) {
	c := &Category{
		ID:          uuid.New(),
		Name:        input.Name,
		Description: input.Description,
		ParentID:    input.ParentID,
		CourseID:    input.CourseID,
		CreatedBy:   creatorID,
	}
	if err := s.repo.CreateCategory(ctx, c); err != nil {
		return nil, fmt.Errorf("question.CreateCategory: %w", err)
	}
	return c, nil
}

func (s *service) ListCategories(ctx context.Context, courseID *uuid.UUID) ([]Category, error) {
	return s.repo.ListCategories(ctx, courseID)
}

func (s *service) DeleteCategory(ctx context.Context, id uuid.UUID) error {
	return s.repo.DeleteCategory(ctx, id)
}

// jsonMarshal is a helper used when serialising coding configs.
func jsonMarshal(v any) ([]byte, error) {
	return json.Marshal(v)
}
