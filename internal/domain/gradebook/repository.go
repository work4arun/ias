package gradebook

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ── Repository interface ───────────────────────────────────────────────────────

type Repository interface {
	// Grade items
	CreateGradeItem(ctx context.Context, in CreateGradeItemInput) (*GradeItem, error)
	GetGradeItem(ctx context.Context, id uuid.UUID) (*GradeItem, error)
	UpdateGradeItem(ctx context.Context, id uuid.UUID, in UpdateGradeItemInput) (*GradeItem, error)
	DeleteGradeItem(ctx context.Context, id uuid.UUID) error
	ListGradeItems(ctx context.Context, courseID uuid.UUID, publishedOnly bool) ([]GradeItem, error)

	// Grades
	UpsertGrade(ctx context.Context, in UpsertGradeInput) (*Grade, error)
	GetGrade(ctx context.Context, gradeItemID, userID uuid.UUID) (*Grade, error)
	ListGradesByItem(ctx context.Context, gradeItemID uuid.UUID) ([]Grade, error)
	ListGradesByUser(ctx context.Context, courseID, userID uuid.UUID) ([]Grade, error)
	PublishGrades(ctx context.Context, gradeItemID uuid.UUID) error

	// Submissions
	CreateSubmission(ctx context.Context, in CreateSubmissionInput) (*Submission, error)
	GetSubmission(ctx context.Context, id uuid.UUID) (*Submission, error)
	GetStudentSubmission(ctx context.Context, gradeItemID, userID uuid.UUID) (*Submission, error)
	ListSubmissions(ctx context.Context, gradeItemID uuid.UUID) ([]Submission, error)
	UpdateSubmissionStatus(ctx context.Context, id uuid.UUID, status SubmissionStatus) error

	// Aggregates
	GetEnrolledStudents(ctx context.Context, courseID uuid.UUID) ([]StudentRow, error)
	GetCourseTitle(ctx context.Context, courseID uuid.UUID) (string, error)
}

// ── pgRepository implementation ────────────────────────────────────────────────

type pgRepository struct {
	pool *pgxpool.Pool
}

func NewRepository(pool *pgxpool.Pool) Repository {
	return &pgRepository{pool: pool}
}

// ── Grade items ───────────────────────────────────────────────────────────────

func (r *pgRepository) CreateGradeItem(ctx context.Context, in CreateGradeItemInput) (*GradeItem, error) {
	id := uuid.New()
	if in.MaxScore == 0 {
		in.MaxScore = 100
	}
	if in.ItemType == "" {
		in.ItemType = ItemCustom
	}

	var gi GradeItem
	err := r.pool.QueryRow(ctx, `
		INSERT INTO grade_items (
			id, course_id, activity_id, title, description, item_type,
			weight, max_score, due_date, is_published, extra_credit, position
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,
			COALESCE((SELECT MAX(position)+1 FROM grade_items WHERE course_id=$2),1))
		RETURNING id, course_id, activity_id, title, description, item_type,
			weight, max_score, due_date, is_published, extra_credit, position,
			created_at, updated_at`,
		id, in.CourseID, in.ActivityID, in.Title, in.Description, in.ItemType,
		in.Weight, in.MaxScore, in.DueDate, in.IsPublished, in.ExtraCredit,
	).Scan(
		&gi.ID, &gi.CourseID, &gi.ActivityID, &gi.Title, &gi.Description, &gi.ItemType,
		&gi.Weight, &gi.MaxScore, &gi.DueDate, &gi.IsPublished, &gi.ExtraCredit, &gi.Position,
		&gi.CreatedAt, &gi.UpdatedAt,
	)
	return &gi, err
}

func (r *pgRepository) GetGradeItem(ctx context.Context, id uuid.UUID) (*GradeItem, error) {
	var gi GradeItem
	err := r.pool.QueryRow(ctx, `
		SELECT id, course_id, activity_id, title, description, item_type,
			weight, max_score, due_date, is_published, extra_credit, position,
			created_at, updated_at
		FROM grade_items WHERE id = $1`, id,
	).Scan(
		&gi.ID, &gi.CourseID, &gi.ActivityID, &gi.Title, &gi.Description, &gi.ItemType,
		&gi.Weight, &gi.MaxScore, &gi.DueDate, &gi.IsPublished, &gi.ExtraCredit, &gi.Position,
		&gi.CreatedAt, &gi.UpdatedAt,
	)
	return &gi, err
}

func (r *pgRepository) UpdateGradeItem(ctx context.Context, id uuid.UUID, in UpdateGradeItemInput) (*GradeItem, error) {
	sets := []string{"updated_at = NOW()"}
	args := []any{}
	idx := 1

	add := func(col string, val any) {
		sets = append(sets, fmt.Sprintf("%s = $%d", col, idx))
		args = append(args, val)
		idx++
	}

	if in.Title != nil       { add("title", *in.Title) }
	if in.Description != nil { add("description", *in.Description) }
	if in.Weight != nil      { add("weight", *in.Weight) }
	if in.MaxScore != nil    { add("max_score", *in.MaxScore) }
	if in.DueDate != nil     { add("due_date", *in.DueDate) }
	if in.IsPublished != nil { add("is_published", *in.IsPublished) }
	if in.ExtraCredit != nil { add("extra_credit", *in.ExtraCredit) }
	if in.Position != nil    { add("position", *in.Position) }

	args = append(args, id)
	query := fmt.Sprintf(`
		UPDATE grade_items SET %s WHERE id = $%d
		RETURNING id, course_id, activity_id, title, description, item_type,
			weight, max_score, due_date, is_published, extra_credit, position,
			created_at, updated_at`,
		strings.Join(sets, ", "), idx)

	var gi GradeItem
	err := r.pool.QueryRow(ctx, query, args...).Scan(
		&gi.ID, &gi.CourseID, &gi.ActivityID, &gi.Title, &gi.Description, &gi.ItemType,
		&gi.Weight, &gi.MaxScore, &gi.DueDate, &gi.IsPublished, &gi.ExtraCredit, &gi.Position,
		&gi.CreatedAt, &gi.UpdatedAt,
	)
	return &gi, err
}

func (r *pgRepository) DeleteGradeItem(ctx context.Context, id uuid.UUID) error {
	_, err := r.pool.Exec(ctx, `DELETE FROM grade_items WHERE id = $1`, id)
	return err
}

func (r *pgRepository) ListGradeItems(ctx context.Context, courseID uuid.UUID, publishedOnly bool) ([]GradeItem, error) {
	query := `
		SELECT id, course_id, activity_id, title, description, item_type,
			weight, max_score, due_date, is_published, extra_credit, position,
			created_at, updated_at
		FROM grade_items WHERE course_id = $1`
	args := []any{courseID}

	if publishedOnly {
		query += " AND is_published = true"
	}
	query += " ORDER BY position ASC, created_at ASC"

	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var items []GradeItem
	for rows.Next() {
		var gi GradeItem
		if err := rows.Scan(
			&gi.ID, &gi.CourseID, &gi.ActivityID, &gi.Title, &gi.Description, &gi.ItemType,
			&gi.Weight, &gi.MaxScore, &gi.DueDate, &gi.IsPublished, &gi.ExtraCredit, &gi.Position,
			&gi.CreatedAt, &gi.UpdatedAt,
		); err != nil {
			return nil, err
		}
		items = append(items, gi)
	}
	return items, nil
}

// ── Grades ────────────────────────────────────────────────────────────────────

func (r *pgRepository) UpsertGrade(ctx context.Context, in UpsertGradeInput) (*Grade, error) {
	id := uuid.New()
	now := time.Now()

	var g Grade
	err := r.pool.QueryRow(ctx, `
		INSERT INTO grades (id, grade_item_id, user_id, score, feedback, graded_by, graded_at, is_published, submission_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		ON CONFLICT (grade_item_id, user_id) DO UPDATE SET
			score        = EXCLUDED.score,
			feedback     = EXCLUDED.feedback,
			graded_by    = EXCLUDED.graded_by,
			graded_at    = EXCLUDED.graded_at,
			is_published = EXCLUDED.is_published,
			submission_id = COALESCE(EXCLUDED.submission_id, grades.submission_id),
			updated_at   = NOW()
		RETURNING id, grade_item_id, user_id, score, feedback, graded_by, graded_at, is_published,
			submission_id, created_at, updated_at`,
		id, in.GradeItemID, in.UserID, in.Score, in.Feedback,
		in.GradedBy, now, in.IsPublished, in.SubmissionID,
	).Scan(
		&g.ID, &g.GradeItemID, &g.UserID, &g.Score, &g.Feedback,
		&g.GradedBy, &g.GradedAt, &g.IsPublished, &g.SubmissionID,
		&g.CreatedAt, &g.UpdatedAt,
	)
	return &g, err
}

func (r *pgRepository) GetGrade(ctx context.Context, gradeItemID, userID uuid.UUID) (*Grade, error) {
	var g Grade
	err := r.pool.QueryRow(ctx, `
		SELECT g.id, g.grade_item_id, g.user_id, g.score, g.feedback,
			g.graded_by, g.graded_at, g.is_published, g.submission_id,
			g.created_at, g.updated_at,
			gi.title, gi.max_score, gi.weight,
			COALESCE(u.full_name,'') AS student_name,
			COALESCE(u.email,'') AS student_email
		FROM grades g
		JOIN grade_items gi ON gi.id = g.grade_item_id
		JOIN users u ON u.id = g.user_id
		WHERE g.grade_item_id = $1 AND g.user_id = $2`,
		gradeItemID, userID,
	).Scan(
		&g.ID, &g.GradeItemID, &g.UserID, &g.Score, &g.Feedback,
		&g.GradedBy, &g.GradedAt, &g.IsPublished, &g.SubmissionID,
		&g.CreatedAt, &g.UpdatedAt,
		&g.GradeItemTitle, &g.GradeItemMaxScore, &g.GradeItemWeight,
		&g.StudentFullName, &g.StudentEmail,
	)
	return &g, err
}

func (r *pgRepository) ListGradesByItem(ctx context.Context, gradeItemID uuid.UUID) ([]Grade, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT g.id, g.grade_item_id, g.user_id, g.score, g.feedback,
			g.graded_by, g.graded_at, g.is_published, g.submission_id,
			g.created_at, g.updated_at,
			gi.title, gi.max_score, gi.weight,
			COALESCE(u.full_name,'') AS student_name,
			COALESCE(u.email,'') AS student_email
		FROM grades g
		JOIN grade_items gi ON gi.id = g.grade_item_id
		JOIN users u ON u.id = g.user_id
		WHERE g.grade_item_id = $1
		ORDER BY u.full_name ASC`, gradeItemID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanGrades(rows)
}

func (r *pgRepository) ListGradesByUser(ctx context.Context, courseID, userID uuid.UUID) ([]Grade, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT g.id, g.grade_item_id, g.user_id, g.score, g.feedback,
			g.graded_by, g.graded_at, g.is_published, g.submission_id,
			g.created_at, g.updated_at,
			gi.title, gi.max_score, gi.weight,
			COALESCE(u.full_name,'') AS student_name,
			COALESCE(u.email,'') AS student_email
		FROM grades g
		JOIN grade_items gi ON gi.id = g.grade_item_id
		JOIN users u ON u.id = g.user_id
		WHERE gi.course_id = $1 AND g.user_id = $2 AND g.is_published = true
		ORDER BY gi.position ASC`, courseID, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanGrades(rows)
}

func (r *pgRepository) PublishGrades(ctx context.Context, gradeItemID uuid.UUID) error {
	_, err := r.pool.Exec(ctx,
		`UPDATE grades SET is_published = true, updated_at = NOW() WHERE grade_item_id = $1`,
		gradeItemID)
	return err
}

// ── Submissions ───────────────────────────────────────────────────────────────

func (r *pgRepository) CreateSubmission(ctx context.Context, in CreateSubmissionInput) (*Submission, error) {
	id := uuid.New()
	now := time.Now()

	// Count existing submissions for attempt number
	var attemptNum int
	_ = r.pool.QueryRow(ctx,
		`SELECT COALESCE(MAX(attempt_number),0) FROM assignment_submissions WHERE grade_item_id=$1 AND user_id=$2`,
		in.GradeItemID, in.UserID).Scan(&attemptNum)
	attemptNum++

	var sub Submission
	err := r.pool.QueryRow(ctx, `
		INSERT INTO assignment_submissions (id, grade_item_id, user_id, content, file_url, status, attempt_number, submitted_at)
		VALUES ($1, $2, $3, $4, $5, 'submitted', $6, $7)
		RETURNING id, grade_item_id, user_id, content, file_url, status, attempt_number, submitted_at, created_at`,
		id, in.GradeItemID, in.UserID, in.Content, in.FileURL, attemptNum, now,
	).Scan(
		&sub.ID, &sub.GradeItemID, &sub.UserID, &sub.Content, &sub.FileURL,
		&sub.Status, &sub.AttemptNumber, &sub.SubmittedAt, &sub.CreatedAt,
	)
	return &sub, err
}

func (r *pgRepository) GetSubmission(ctx context.Context, id uuid.UUID) (*Submission, error) {
	var sub Submission
	err := r.pool.QueryRow(ctx, `
		SELECT s.id, s.grade_item_id, s.user_id, s.content, s.file_url,
			s.status, s.attempt_number, s.submitted_at, s.created_at,
			COALESCE(u.full_name,''), COALESCE(u.email,'')
		FROM assignment_submissions s
		JOIN users u ON u.id = s.user_id
		WHERE s.id = $1`, id,
	).Scan(
		&sub.ID, &sub.GradeItemID, &sub.UserID, &sub.Content, &sub.FileURL,
		&sub.Status, &sub.AttemptNumber, &sub.SubmittedAt, &sub.CreatedAt,
		&sub.StudentFullName, &sub.StudentEmail,
	)
	return &sub, err
}

func (r *pgRepository) GetStudentSubmission(ctx context.Context, gradeItemID, userID uuid.UUID) (*Submission, error) {
	var sub Submission
	err := r.pool.QueryRow(ctx, `
		SELECT id, grade_item_id, user_id, content, file_url,
			status, attempt_number, submitted_at, created_at
		FROM assignment_submissions
		WHERE grade_item_id = $1 AND user_id = $2
		ORDER BY attempt_number DESC LIMIT 1`, gradeItemID, userID,
	).Scan(
		&sub.ID, &sub.GradeItemID, &sub.UserID, &sub.Content, &sub.FileURL,
		&sub.Status, &sub.AttemptNumber, &sub.SubmittedAt, &sub.CreatedAt,
	)
	return &sub, err
}

func (r *pgRepository) ListSubmissions(ctx context.Context, gradeItemID uuid.UUID) ([]Submission, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT s.id, s.grade_item_id, s.user_id, s.content, s.file_url,
			s.status, s.attempt_number, s.submitted_at, s.created_at,
			COALESCE(u.full_name,''), COALESCE(u.email,''),
			g.score
		FROM assignment_submissions s
		JOIN users u ON u.id = s.user_id
		LEFT JOIN grades g ON g.grade_item_id = s.grade_item_id AND g.user_id = s.user_id
		WHERE s.grade_item_id = $1
		ORDER BY s.submitted_at DESC NULLS LAST`, gradeItemID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var subs []Submission
	for rows.Next() {
		var sub Submission
		if err := rows.Scan(
			&sub.ID, &sub.GradeItemID, &sub.UserID, &sub.Content, &sub.FileURL,
			&sub.Status, &sub.AttemptNumber, &sub.SubmittedAt, &sub.CreatedAt,
			&sub.StudentFullName, &sub.StudentEmail, &sub.GradeScore,
		); err != nil {
			return nil, err
		}
		subs = append(subs, sub)
	}
	return subs, nil
}

func (r *pgRepository) UpdateSubmissionStatus(ctx context.Context, id uuid.UUID, status SubmissionStatus) error {
	_, err := r.pool.Exec(ctx,
		`UPDATE assignment_submissions SET status = $2 WHERE id = $1`, id, status)
	return err
}

// ── Aggregates ────────────────────────────────────────────────────────────────

func (r *pgRepository) GetEnrolledStudents(ctx context.Context, courseID uuid.UUID) ([]StudentRow, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT u.id, COALESCE(u.full_name, u.username, ''), COALESCE(u.email,'')
		FROM enrollments e
		JOIN users u ON u.id = e.user_id
		WHERE e.course_id = $1 AND e.status = 'active'
		ORDER BY u.full_name ASC`, courseID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var students []StudentRow
	for rows.Next() {
		var s StudentRow
		s.Grades = map[string]Grade{}
		if err := rows.Scan(&s.UserID, &s.FullName, &s.Email); err != nil {
			return nil, err
		}
		students = append(students, s)
	}
	return students, nil
}

func (r *pgRepository) GetCourseTitle(ctx context.Context, courseID uuid.UUID) (string, error) {
	var title string
	err := r.pool.QueryRow(ctx, `SELECT title FROM courses WHERE id = $1`, courseID).Scan(&title)
	return title, err
}

// ── Scan helpers ──────────────────────────────────────────────────────────────

func scanGrades(rows interface {
	Next() bool
	Scan(...any) error
}) ([]Grade, error) {
	var grades []Grade
	for rows.Next() {
		var g Grade
		if err := rows.Scan(
			&g.ID, &g.GradeItemID, &g.UserID, &g.Score, &g.Feedback,
			&g.GradedBy, &g.GradedAt, &g.IsPublished, &g.SubmissionID,
			&g.CreatedAt, &g.UpdatedAt,
			&g.GradeItemTitle, &g.GradeItemMaxScore, &g.GradeItemWeight,
			&g.StudentFullName, &g.StudentEmail,
		); err != nil {
			return nil, err
		}
		grades = append(grades, g)
	}
	return grades, nil
}
