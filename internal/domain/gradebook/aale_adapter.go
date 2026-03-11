package gradebook

// aale_adapter.go — adapts gradebook.Service to the AALE plugin's GradebookPort.
//
// When an adaptive session completes, AALE calls UpsertGrade to push the final
// score into the course gradebook automatically.

import (
	"context"

	"github.com/google/uuid"
)

// AALEGradebookAdapter wraps gradebook.Service to satisfy aaleSvc.GradebookPort.
type AALEGradebookAdapter struct {
	svc Service
}

// NewAALEGradebookAdapter creates the adapter.
func NewAALEGradebookAdapter(svc Service) *AALEGradebookAdapter {
	return &AALEGradebookAdapter{svc: svc}
}

// UpsertGrade writes or updates the student's AALE score in the gradebook.
func (a *AALEGradebookAdapter) UpsertGrade(
	ctx context.Context,
	gradeItemID, userID uuid.UUID,
	score, maxScore float64,
	feedback string,
) error {
	_, err := a.svc.GradeStudent(ctx, UpsertGradeInput{
		GradeItemID: gradeItemID,
		UserID:      userID,
		Score:       score,
		Feedback:    feedback,
		IsPublished: true,
	})
	return err
}
