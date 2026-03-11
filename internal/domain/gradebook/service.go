package gradebook

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// ── Errors ────────────────────────────────────────────────────────────────────

var (
	ErrGradeItemNotFound  = errors.New("grade item not found")
	ErrNotEnrolled        = errors.New("student is not enrolled in this course")
	ErrSubmissionNotFound = errors.New("submission not found")
	ErrAlreadyGraded      = errors.New("submission already has a grade")
)

// ── Service interface ─────────────────────────────────────────────────────────

type Service interface {
	// Grade item management (instructor)
	CreateGradeItem(ctx context.Context, in CreateGradeItemInput) (*GradeItem, error)
	GetGradeItem(ctx context.Context, id uuid.UUID) (*GradeItem, error)
	UpdateGradeItem(ctx context.Context, id uuid.UUID, in UpdateGradeItemInput) (*GradeItem, error)
	DeleteGradeItem(ctx context.Context, id uuid.UUID) error
	ListGradeItems(ctx context.Context, courseID uuid.UUID, publishedOnly bool) ([]GradeItem, error)

	// Grading (instructor)
	GradeStudent(ctx context.Context, in UpsertGradeInput) (*Grade, error)
	BulkGrade(ctx context.Context, in BulkGradeInput) ([]Grade, error)
	PublishGrades(ctx context.Context, gradeItemID uuid.UUID) error
	GradeSubmission(ctx context.Context, in GradeSubmissionInput) (*Grade, error)
	ListSubmissions(ctx context.Context, gradeItemID uuid.UUID) ([]Submission, error)

	// Student views
	GetStudentGradebook(ctx context.Context, courseID, studentID uuid.UUID) (*StudentGradebook, error)
	SubmitAssignment(ctx context.Context, in CreateSubmissionInput) (*Submission, error)
	GetStudentSubmission(ctx context.Context, gradeItemID, studentID uuid.UUID) (*Submission, error)

	// Instructor class view
	GetInstructorGradebook(ctx context.Context, courseID uuid.UUID) (*InstructorGradebook, error)
}

// ── service implementation ────────────────────────────────────────────────────

type service struct {
	repo Repository
}

func NewService(repo Repository) Service {
	return &service{repo: repo}
}

// ── Grade item management ─────────────────────────────────────────────────────

func (s *service) CreateGradeItem(ctx context.Context, in CreateGradeItemInput) (*GradeItem, error) {
	if in.MaxScore == 0 {
		in.MaxScore = 100
	}
	if in.ItemType == "" {
		in.ItemType = ItemCustom
	}
	return s.repo.CreateGradeItem(ctx, in)
}

func (s *service) GetGradeItem(ctx context.Context, id uuid.UUID) (*GradeItem, error) {
	item, err := s.repo.GetGradeItem(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrGradeItemNotFound
	}
	return item, err
}

func (s *service) UpdateGradeItem(ctx context.Context, id uuid.UUID, in UpdateGradeItemInput) (*GradeItem, error) {
	if _, err := s.GetGradeItem(ctx, id); err != nil {
		return nil, err
	}
	return s.repo.UpdateGradeItem(ctx, id, in)
}

func (s *service) DeleteGradeItem(ctx context.Context, id uuid.UUID) error {
	if _, err := s.GetGradeItem(ctx, id); err != nil {
		return err
	}
	return s.repo.DeleteGradeItem(ctx, id)
}

func (s *service) ListGradeItems(ctx context.Context, courseID uuid.UUID, publishedOnly bool) ([]GradeItem, error) {
	return s.repo.ListGradeItems(ctx, courseID, publishedOnly)
}

// ── Grading ───────────────────────────────────────────────────────────────────

func (s *service) GradeStudent(ctx context.Context, in UpsertGradeInput) (*Grade, error) {
	item, err := s.GetGradeItem(ctx, in.GradeItemID)
	if err != nil {
		return nil, err
	}
	// Clamp score to max
	if in.Score > item.MaxScore {
		in.Score = item.MaxScore
	}
	return s.repo.UpsertGrade(ctx, in)
}

func (s *service) BulkGrade(ctx context.Context, in BulkGradeInput) ([]Grade, error) {
	item, err := s.GetGradeItem(ctx, in.GradeItemID)
	if err != nil {
		return nil, err
	}
	var grades []Grade
	for _, g := range in.Grades {
		g.GradeItemID = in.GradeItemID
		if g.Score > item.MaxScore {
			g.Score = item.MaxScore
		}
		grade, err := s.repo.UpsertGrade(ctx, g)
		if err != nil {
			continue
		}
		grades = append(grades, *grade)
	}
	return grades, nil
}

func (s *service) PublishGrades(ctx context.Context, gradeItemID uuid.UUID) error {
	return s.repo.PublishGrades(ctx, gradeItemID)
}

func (s *service) GradeSubmission(ctx context.Context, in GradeSubmissionInput) (*Grade, error) {
	sub, err := s.repo.GetSubmission(ctx, in.SubmissionID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrSubmissionNotFound
	}
	if err != nil {
		return nil, err
	}

	// Get grade item for max score
	item, err := s.GetGradeItem(ctx, sub.GradeItemID)
	if err != nil {
		return nil, err
	}
	if in.Score > item.MaxScore {
		in.Score = item.MaxScore
	}

	grade, err := s.repo.UpsertGrade(ctx, UpsertGradeInput{
		GradeItemID:  sub.GradeItemID,
		UserID:       sub.UserID,
		Score:        in.Score,
		Feedback:     in.Feedback,
		IsPublished:  in.IsPublished,
		SubmissionID: &in.SubmissionID,
		GradedBy:     in.GradedBy,
	})
	if err != nil {
		return nil, err
	}

	_ = s.repo.UpdateSubmissionStatus(ctx, in.SubmissionID, SubGraded)
	return grade, nil
}

func (s *service) ListSubmissions(ctx context.Context, gradeItemID uuid.UUID) ([]Submission, error) {
	return s.repo.ListSubmissions(ctx, gradeItemID)
}

// ── Student views ─────────────────────────────────────────────────────────────

func (s *service) GetStudentGradebook(ctx context.Context, courseID, studentID uuid.UUID) (*StudentGradebook, error) {
	// Get all published grade items
	items, err := s.repo.ListGradeItems(ctx, courseID, true)
	if err != nil {
		return nil, err
	}

	// Get all published grades for this student in this course
	grades, err := s.repo.ListGradesByUser(ctx, courseID, studentID)
	if err != nil {
		return nil, err
	}

	gradeByItem := map[uuid.UUID]*Grade{}
	for i := range grades {
		gradeByItem[grades[i].GradeItemID] = &grades[i]
	}

	courseTitle, _ := s.repo.GetCourseTitle(ctx, courseID)

	gb := &StudentGradebook{
		CourseID:    courseID,
		CourseTitle: courseTitle,
		StudentID:   studentID,
		Total:       len(items),
	}

	// Build item rows and compute weighted total
	var totalWeight, weightedSum float64
	for _, item := range items {
		row := GradeItemRow{GradeItem: item}

		grade, hasGrade := gradeByItem[item.ID]
		if hasGrade {
			row.Grade = grade
			pct := Percentage(grade.Score, item.MaxScore)
			row.Percentage = &pct
			letter := LetterGrade(pct)
			row.LetterGrade = letter
			gb.Submitted++

			if !item.ExtraCredit {
				weightedSum += (pct / 100) * item.Weight
				totalWeight += item.Weight
			} else {
				// Extra credit adds directly to weighted sum
				weightedSum += (pct / 100) * item.Weight
			}
		} else if !item.ExtraCredit {
			// Ungraded non-extra-credit item still counts toward total weight
			totalWeight += item.Weight
		}

		// Check due date for lateness (submission exists and was submitted after due date)
		if item.DueDate != nil {
			sub, err := s.repo.GetStudentSubmission(ctx, item.ID, studentID)
			if err == nil && sub.SubmittedAt != nil && sub.SubmittedAt.After(*item.DueDate) {
				row.IsLate = true
			}
			row.HasSubmission = err == nil
		}

		gb.Items = append(gb.Items, row)
	}

	if totalWeight > 0 {
		gb.WeightedTotal = (weightedSum / totalWeight) * 100
	}
	gb.LetterGrade = LetterGrade(gb.WeightedTotal)

	return gb, nil
}

func (s *service) SubmitAssignment(ctx context.Context, in CreateSubmissionInput) (*Submission, error) {
	return s.repo.CreateSubmission(ctx, in)
}

func (s *service) GetStudentSubmission(ctx context.Context, gradeItemID, studentID uuid.UUID) (*Submission, error) {
	sub, err := s.repo.GetStudentSubmission(ctx, gradeItemID, studentID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrSubmissionNotFound
	}
	return sub, err
}

// ── Instructor class view ─────────────────────────────────────────────────────

func (s *service) GetInstructorGradebook(ctx context.Context, courseID uuid.UUID) (*InstructorGradebook, error) {
	items, err := s.repo.ListGradeItems(ctx, courseID, false) // all items, not just published
	if err != nil {
		return nil, err
	}

	students, err := s.repo.GetEnrolledStudents(ctx, courseID)
	if err != nil {
		return nil, err
	}

	// For each grade item, load all grades and distribute to student rows
	for _, item := range items {
		grades, err := s.repo.ListGradesByItem(ctx, item.ID)
		if err != nil {
			continue
		}
		// Build grade map by userID
		gradeByUser := map[uuid.UUID]Grade{}
		for _, g := range grades {
			gradeByUser[g.UserID] = g
		}

		// Attach to student rows
		for i := range students {
			if g, ok := gradeByUser[students[i].UserID]; ok {
				students[i].Grades[item.ID.String()] = g
			}
		}
	}

	// Compute totals for each student
	for i := range students {
		var totalWeight, weightedSum float64
		for _, item := range items {
			if !item.IsPublished { continue }
			if g, ok := students[i].Grades[item.ID.String()]; ok {
				pct := Percentage(g.Score, item.MaxScore)
				if !item.ExtraCredit {
					weightedSum += (pct / 100) * item.Weight
					totalWeight += item.Weight
				} else {
					weightedSum += (pct / 100) * item.Weight
				}
			} else if !item.ExtraCredit {
				totalWeight += item.Weight
			}
		}
		if totalWeight > 0 {
			students[i].Total = (weightedSum / totalWeight) * 100
		}
		students[i].LetterGrade = LetterGrade(students[i].Total)
	}

	return &InstructorGradebook{
		CourseID: courseID,
		Items:    items,
		Students: students,
	}, nil
}
