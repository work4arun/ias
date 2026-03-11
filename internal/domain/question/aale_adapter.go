package question

// aale_adapter.go — adapts question.Service to the AALE plugin's QuestionBankPort.
//
// The AALE service needs two question-bank capabilities:
//   1. GetCandidatesByActivity — list questions available for an AALE activity.
//   2. GetQuestionType         — return the type string for a single question.
//
// This file satisfies both without creating an import cycle.

import (
	"context"

	"github.com/google/uuid"
	aaleSvc "github.com/iassist/lms/plugins/activity/aale/service"
)

// AALEAdapter wraps question.Service and satisfies aaleSvc.QuestionBankPort.
type AALEAdapter struct {
	svc Service
}

// NewAALEAdapter creates the adapter.
func NewAALEAdapter(svc Service) *AALEAdapter {
	return &AALEAdapter{svc: svc}
}

// GetCandidatesByActivity returns all questions in the category linked to the
// given activity, mapped to AALE QuestionCandidate objects.
//
// The activity ID is treated as a question-bank category ID for now.
// Wire this up differently once activities → categories linking is implemented.
func (a *AALEAdapter) GetCandidatesByActivity(ctx context.Context, activityID uuid.UUID) ([]aaleSvc.QuestionCandidate, error) {
	result, err := a.svc.List(ctx, ListQuestionsFilter{
		CategoryID: &activityID,
	})
	if err != nil {
		return nil, err
	}

	candidates := make([]aaleSvc.QuestionCandidate, 0, len(result.Questions))
	for _, q := range result.Questions {
		diff := "medium"
		if q.Difficulty != "" {
			diff = string(q.Difficulty)
		}
		catID := activityID // fallback when no category is set
		if q.CategoryID != nil {
			catID = *q.CategoryID
		}
		candidates = append(candidates, aaleSvc.QuestionCandidate{
			ID:         q.ID,
			Difficulty: diff,
			CategoryID: catID,
		})
	}
	return candidates, nil
}

// GetQuestionType returns the question type string for a single question.
func (a *AALEAdapter) GetQuestionType(ctx context.Context, questionID uuid.UUID) (string, error) {
	q, err := a.svc.Get(ctx, questionID)
	if err != nil {
		return "", err
	}
	return string(q.QuestionType), nil
}
