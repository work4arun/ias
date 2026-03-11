package quiz

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ── Repository interface ───────────────────────────────────────────────────────

type Repository interface {
	// Quiz CRUD
	CreateQuiz(ctx context.Context, in CreateQuizInput) (*Quiz, error)
	GetQuiz(ctx context.Context, id uuid.UUID) (*Quiz, error)
	UpdateQuiz(ctx context.Context, id uuid.UUID, in UpdateQuizInput) (*Quiz, error)
	DeleteQuiz(ctx context.Context, id uuid.UUID) error
	ListQuizzes(ctx context.Context, f ListQuizzesFilter) (*ListQuizzesResult, error)

	// Quiz questions
	AddQuestion(ctx context.Context, quizID uuid.UUID, in AddQuestionInput) (*QuizQuestion, error)
	RemoveQuestion(ctx context.Context, quizID, questionID uuid.UUID) error
	ReorderQuestions(ctx context.Context, quizID uuid.UUID, in ReorderQuestionsInput) error
	ListQuizQuestions(ctx context.Context, quizID uuid.UUID) ([]QuizQuestion, error)

	// Attempts
	CreateAttempt(ctx context.Context, quizID, userID uuid.UUID, attemptNum int, expiresAt *time.Time) (*QuizAttempt, error)
	GetAttempt(ctx context.Context, id uuid.UUID) (*QuizAttempt, error)
	CountAttempts(ctx context.Context, quizID, userID uuid.UUID) (int, error)
	GetInProgressAttempt(ctx context.Context, quizID, userID uuid.UUID) (*QuizAttempt, error)
	UpdateAttemptStatus(ctx context.Context, id uuid.UUID, status AttemptStatus, score, maxScore float64, timeSpent int) error
	ListAttempts(ctx context.Context, f ListAttemptsFilter) ([]QuizAttempt, error)

	// Responses
	UpsertResponse(ctx context.Context, r AttemptResponse) (*AttemptResponse, error)
	GetResponses(ctx context.Context, attemptID uuid.UUID) ([]AttemptResponse, error)
	UpdateResponseGrade(ctx context.Context, responseID uuid.UUID, isCorrect bool, score float64, feedback string) error

	// Linking
	LinkToActivity(ctx context.Context, quizID, courseID, activityID uuid.UUID) error
}

// ── pgRepository implementation ────────────────────────────────────────────────

type pgRepository struct {
	pool *pgxpool.Pool
}

func NewRepository(pool *pgxpool.Pool) Repository {
	return &pgRepository{pool: pool}
}

// ── Quiz CRUD ─────────────────────────────────────────────────────────────────

func (r *pgRepository) CreateQuiz(ctx context.Context, in CreateQuizInput) (*Quiz, error) {
	id := uuid.New()

	showResults := in.ShowResults
	if showResults == "" {
		showResults = ShowImmediate
	}

	row := r.pool.QueryRow(ctx, `
		INSERT INTO quizzes (
			id, course_id, activity_id, title, description, instructions,
			time_limit_mins, max_attempts, pass_score,
			shuffle_questions, shuffle_options, allow_review, show_results,
			start_date, end_date, status, created_by
		) VALUES (
			$1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,'draft',$16
		)
		RETURNING id, course_id, activity_id, title, description, instructions,
			time_limit_mins, max_attempts, pass_score,
			shuffle_questions, shuffle_options, allow_review, show_results,
			start_date, end_date, status, created_by, created_at, updated_at`,
		id, in.CourseID, in.ActivityID, in.Title, in.Description, in.Instructions,
		in.TimeLimitMins, in.MaxAttempts, in.PassScore,
		in.ShuffleQuestions, in.ShuffleOptions, in.AllowReview, showResults,
		in.StartDate, in.EndDate, in.CreatedBy,
	)

	return scanQuiz(row)
}

func (r *pgRepository) GetQuiz(ctx context.Context, id uuid.UUID) (*Quiz, error) {
	row := r.pool.QueryRow(ctx, `
		SELECT id, course_id, activity_id, title, description, instructions,
			time_limit_mins, max_attempts, pass_score,
			shuffle_questions, shuffle_options, allow_review, show_results,
			start_date, end_date, status, created_by, created_at, updated_at
		FROM quizzes WHERE id = $1`, id)

	q, err := scanQuiz(row)
	if err != nil {
		return nil, err
	}

	// Load questions
	q.Questions, err = r.ListQuizQuestions(ctx, id)
	if err != nil {
		return nil, err
	}

	return q, nil
}

func (r *pgRepository) UpdateQuiz(ctx context.Context, id uuid.UUID, in UpdateQuizInput) (*Quiz, error) {
	setClauses := []string{"updated_at = NOW()"}
	args := []any{}
	argIdx := 1

	addSet := func(col string, val any) {
		setClauses = append(setClauses, fmt.Sprintf("%s = $%d", col, argIdx))
		args = append(args, val)
		argIdx++
	}

	if in.Title != nil         { addSet("title", *in.Title) }
	if in.Description != nil   { addSet("description", *in.Description) }
	if in.Instructions != nil  { addSet("instructions", *in.Instructions) }
	if in.TimeLimitMins != nil { addSet("time_limit_mins", *in.TimeLimitMins) }
	if in.MaxAttempts != nil   { addSet("max_attempts", *in.MaxAttempts) }
	if in.PassScore != nil     { addSet("pass_score", *in.PassScore) }
	if in.StartDate != nil     { addSet("start_date", *in.StartDate) }
	if in.EndDate != nil       { addSet("end_date", *in.EndDate) }
	if in.ShuffleQuestions != nil { addSet("shuffle_questions", *in.ShuffleQuestions) }
	if in.ShuffleOptions != nil   { addSet("shuffle_options", *in.ShuffleOptions) }
	if in.AllowReview != nil      { addSet("allow_review", *in.AllowReview) }
	if in.ShowResults != nil      { addSet("show_results", *in.ShowResults) }
	if in.Status != nil           { addSet("status", *in.Status) }

	args = append(args, id)
	query := fmt.Sprintf(`
		UPDATE quizzes SET %s WHERE id = $%d
		RETURNING id, course_id, activity_id, title, description, instructions,
			time_limit_mins, max_attempts, pass_score,
			shuffle_questions, shuffle_options, allow_review, show_results,
			start_date, end_date, status, created_by, created_at, updated_at`,
		strings.Join(setClauses, ", "), argIdx)

	row := r.pool.QueryRow(ctx, query, args...)
	return scanQuiz(row)
}

func (r *pgRepository) DeleteQuiz(ctx context.Context, id uuid.UUID) error {
	_, err := r.pool.Exec(ctx, `DELETE FROM quizzes WHERE id = $1`, id)
	return err
}

func (r *pgRepository) ListQuizzes(ctx context.Context, f ListQuizzesFilter) (*ListQuizzesResult, error) {
	where := []string{"1=1"}
	args := []any{}
	idx := 1

	if f.CourseID != nil {
		where = append(where, fmt.Sprintf("q.course_id = $%d", idx))
		args = append(args, *f.CourseID)
		idx++
	}
	if f.Status != nil {
		where = append(where, fmt.Sprintf("q.status = $%d", idx))
		args = append(args, *f.Status)
		idx++
	}
	if f.Search != "" {
		where = append(where, fmt.Sprintf("q.title ILIKE $%d", idx))
		args = append(args, "%"+f.Search+"%")
		idx++
	}

	if f.PerPage == 0 { f.PerPage = 20 }
	if f.Page == 0    { f.Page = 1 }

	countQuery := fmt.Sprintf(`SELECT COUNT(*) FROM quizzes q WHERE %s`, strings.Join(where, " AND "))
	var total int
	if err := r.pool.QueryRow(ctx, countQuery, args...).Scan(&total); err != nil {
		return nil, err
	}

	offset := (f.Page - 1) * f.PerPage
	args = append(args, f.PerPage, offset)
	dataQuery := fmt.Sprintf(`
		SELECT q.id, q.course_id, q.activity_id, q.title, q.description, q.instructions,
			q.time_limit_mins, q.max_attempts, q.pass_score,
			q.shuffle_questions, q.shuffle_options, q.allow_review, q.show_results,
			q.start_date, q.end_date, q.status, q.created_by, q.created_at, q.updated_at
		FROM quizzes q
		WHERE %s
		ORDER BY q.created_at DESC
		LIMIT $%d OFFSET $%d`, strings.Join(where, " AND "), idx, idx+1)

	rows, err := r.pool.Query(ctx, dataQuery, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var quizzes []Quiz
	for rows.Next() {
		q, err := scanQuizRow(rows)
		if err != nil {
			return nil, err
		}
		quizzes = append(quizzes, *q)
	}

	return &ListQuizzesResult{
		Quizzes:    quizzes,
		TotalCount: total,
		Page:       f.Page,
		PerPage:    f.PerPage,
	}, nil
}

// ── Quiz Questions ─────────────────────────────────────────────────────────────

func (r *pgRepository) AddQuestion(ctx context.Context, quizID uuid.UUID, in AddQuestionInput) (*QuizQuestion, error) {
	id := uuid.New()

	// Auto-position if not specified
	if in.Position == 0 {
		var maxPos int
		_ = r.pool.QueryRow(ctx,
			`SELECT COALESCE(MAX(position),0) FROM quiz_questions WHERE quiz_id = $1`, quizID).Scan(&maxPos)
		in.Position = maxPos + 1
	}

	var qq QuizQuestion
	err := r.pool.QueryRow(ctx, `
		INSERT INTO quiz_questions (id, quiz_id, question_id, position, points)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id, quiz_id, question_id, position, points`,
		id, quizID, in.QuestionID, in.Position, in.Points,
	).Scan(&qq.ID, &qq.QuizID, &qq.QuestionID, &qq.Position, &qq.Points)

	if err != nil {
		return nil, err
	}
	return &qq, nil
}

func (r *pgRepository) RemoveQuestion(ctx context.Context, quizID, questionID uuid.UUID) error {
	_, err := r.pool.Exec(ctx,
		`DELETE FROM quiz_questions WHERE quiz_id = $1 AND question_id = $2`,
		quizID, questionID)
	return err
}

func (r *pgRepository) ReorderQuestions(ctx context.Context, quizID uuid.UUID, in ReorderQuestionsInput) error {
	batch := &pgx.Batch{}
	for i, qID := range in.QuestionIDs {
		batch.Queue(
			`UPDATE quiz_questions SET position = $1 WHERE quiz_id = $2 AND question_id = $3`,
			i+1, quizID, qID,
		)
	}
	return r.pool.SendBatch(ctx, batch).Close()
}

func (r *pgRepository) ListQuizQuestions(ctx context.Context, quizID uuid.UUID) ([]QuizQuestion, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT qq.id, qq.quiz_id, qq.question_id, qq.position,
			   COALESCE(qq.points, q.max_score, 1) AS points,
			   COALESCE(q.title, '') AS question_title,
			   COALESCE(q.question_type::text, '') AS question_type,
			   COALESCE(q.max_score, 1) AS max_score
		FROM quiz_questions qq
		LEFT JOIN questions q ON q.id = qq.question_id
		WHERE qq.quiz_id = $1
		ORDER BY qq.position ASC`, quizID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var questions []QuizQuestion
	for rows.Next() {
		var qq QuizQuestion
		if err := rows.Scan(
			&qq.ID, &qq.QuizID, &qq.QuestionID, &qq.Position, &qq.Points,
			&qq.QuestionTitle, &qq.QuestionType, &qq.MaxScore,
		); err != nil {
			return nil, err
		}
		questions = append(questions, qq)
	}
	return questions, nil
}

// ── Attempts ──────────────────────────────────────────────────────────────────

func (r *pgRepository) CreateAttempt(ctx context.Context, quizID, userID uuid.UUID, attemptNum int, expiresAt *time.Time) (*QuizAttempt, error) {
	id := uuid.New()
	var a QuizAttempt
	err := r.pool.QueryRow(ctx, `
		INSERT INTO quiz_attempts (id, quiz_id, user_id, attempt_number, status, expires_at)
		VALUES ($1, $2, $3, $4, 'in_progress', $5)
		RETURNING id, quiz_id, user_id, attempt_number, status,
			started_at, submitted_at, graded_at, expires_at,
			score, max_score, passed, time_spent_secs`,
		id, quizID, userID, attemptNum, expiresAt,
	).Scan(
		&a.ID, &a.QuizID, &a.UserID, &a.AttemptNumber, &a.Status,
		&a.StartedAt, &a.SubmittedAt, &a.GradedAt, &a.ExpiresAt,
		&a.Score, &a.MaxScore, &a.Passed, &a.TimeSpent,
	)
	if err != nil {
		return nil, err
	}
	return &a, nil
}

func (r *pgRepository) GetAttempt(ctx context.Context, id uuid.UUID) (*QuizAttempt, error) {
	var a QuizAttempt
	err := r.pool.QueryRow(ctx, `
		SELECT a.id, a.quiz_id, a.user_id, a.attempt_number, a.status,
			a.started_at, a.submitted_at, a.graded_at, a.expires_at,
			a.score, a.max_score, a.passed, a.time_spent_secs,
			COALESCE(q.title, '') AS quiz_title
		FROM quiz_attempts a
		LEFT JOIN quizzes q ON q.id = a.quiz_id
		WHERE a.id = $1`, id,
	).Scan(
		&a.ID, &a.QuizID, &a.UserID, &a.AttemptNumber, &a.Status,
		&a.StartedAt, &a.SubmittedAt, &a.GradedAt, &a.ExpiresAt,
		&a.Score, &a.MaxScore, &a.Passed, &a.TimeSpent, &a.QuizTitle,
	)
	if err != nil {
		return nil, err
	}

	// Load responses
	a.Responses, err = r.GetResponses(ctx, id)
	return &a, err
}

func (r *pgRepository) CountAttempts(ctx context.Context, quizID, userID uuid.UUID) (int, error) {
	var count int
	err := r.pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM quiz_attempts WHERE quiz_id = $1 AND user_id = $2`,
		quizID, userID).Scan(&count)
	return count, err
}

func (r *pgRepository) GetInProgressAttempt(ctx context.Context, quizID, userID uuid.UUID) (*QuizAttempt, error) {
	var a QuizAttempt
	err := r.pool.QueryRow(ctx, `
		SELECT id, quiz_id, user_id, attempt_number, status,
			started_at, submitted_at, graded_at, expires_at,
			score, max_score, passed, time_spent_secs
		FROM quiz_attempts
		WHERE quiz_id = $1 AND user_id = $2 AND status = 'in_progress'
		LIMIT 1`, quizID, userID,
	).Scan(
		&a.ID, &a.QuizID, &a.UserID, &a.AttemptNumber, &a.Status,
		&a.StartedAt, &a.SubmittedAt, &a.GradedAt, &a.ExpiresAt,
		&a.Score, &a.MaxScore, &a.Passed, &a.TimeSpent,
	)
	if err != nil {
		return nil, err
	}
	return &a, nil
}

func (r *pgRepository) UpdateAttemptStatus(ctx context.Context, id uuid.UUID, status AttemptStatus, score, maxScore float64, timeSpent int) error {
	now := time.Now()
	var pct float64
	if maxScore > 0 {
		pct = (score / maxScore) * 100
	}

	var submittedAt *time.Time
	var gradedAt *time.Time
	switch status {
	case AttemptSubmitted, AttemptExpired:
		submittedAt = &now
	case AttemptGraded:
		gradedAt = &now
	}

	_, err := r.pool.Exec(ctx, `
		UPDATE quiz_attempts
		SET status = $2, score = $3, max_score = $4,
			passed = (($3 / NULLIF($4,0)) * 100 >= (SELECT pass_score FROM quizzes WHERE id = quiz_id)),
			time_spent_secs = $5, submitted_at = COALESCE($6, submitted_at),
			graded_at = COALESCE($7, graded_at), updated_at = NOW()
		WHERE id = $1`,
		id, status, score, maxScore, timeSpent, submittedAt, gradedAt)
	_ = pct
	return err
}

func (r *pgRepository) ListAttempts(ctx context.Context, f ListAttemptsFilter) ([]QuizAttempt, error) {
	where := []string{"1=1"}
	args := []any{}
	idx := 1

	if f.QuizID != nil {
		where = append(where, fmt.Sprintf("a.quiz_id = $%d", idx))
		args = append(args, *f.QuizID)
		idx++
	}
	if f.UserID != nil {
		where = append(where, fmt.Sprintf("a.user_id = $%d", idx))
		args = append(args, *f.UserID)
		idx++
	}
	if f.Status != nil {
		where = append(where, fmt.Sprintf("a.status = $%d", idx))
		args = append(args, *f.Status)
		idx++
	}

	if f.PerPage == 0 { f.PerPage = 50 }
	args = append(args, f.PerPage)

	query := fmt.Sprintf(`
		SELECT a.id, a.quiz_id, a.user_id, a.attempt_number, a.status,
			a.started_at, a.submitted_at, a.graded_at, a.expires_at,
			a.score, a.max_score, a.passed, a.time_spent_secs,
			COALESCE(q.title,'') AS quiz_title,
			COALESCE(u.full_name,'') AS user_full_name
		FROM quiz_attempts a
		LEFT JOIN quizzes q ON q.id = a.quiz_id
		LEFT JOIN users u ON u.id = a.user_id
		WHERE %s
		ORDER BY a.started_at DESC
		LIMIT $%d`, strings.Join(where, " AND "), idx)

	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var attempts []QuizAttempt
	for rows.Next() {
		var a QuizAttempt
		if err := rows.Scan(
			&a.ID, &a.QuizID, &a.UserID, &a.AttemptNumber, &a.Status,
			&a.StartedAt, &a.SubmittedAt, &a.GradedAt, &a.ExpiresAt,
			&a.Score, &a.MaxScore, &a.Passed, &a.TimeSpent,
			&a.QuizTitle, &a.UserFullName,
		); err != nil {
			return nil, err
		}
		if a.MaxScore > 0 {
			a.Percentage = (a.Score / a.MaxScore) * 100
		}
		attempts = append(attempts, a)
	}
	return attempts, nil
}

// ── Responses ──────────────────────────────────────────────────────────────────

func (r *pgRepository) UpsertResponse(ctx context.Context, resp AttemptResponse) (*AttemptResponse, error) {
	if resp.ID == uuid.Nil {
		resp.ID = uuid.New()
	}
	resp.AnsweredAt = time.Now()

	selectedJSON, _ := json.Marshal(resp.SelectedOptions)

	var out AttemptResponse
	var selectedRaw []byte
	err := r.pool.QueryRow(ctx, `
		INSERT INTO attempt_responses (
			id, attempt_id, question_id, response_text, selected_options, answered_at
		) VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (attempt_id, question_id) DO UPDATE SET
			response_text    = EXCLUDED.response_text,
			selected_options = EXCLUDED.selected_options,
			answered_at      = EXCLUDED.answered_at
		RETURNING id, attempt_id, question_id, response_text,
			COALESCE(selected_options, '[]'::jsonb), answered_at`,
		resp.ID, resp.AttemptID, resp.QuestionID,
		resp.ResponseText, selectedJSON, resp.AnsweredAt,
	).Scan(
		&out.ID, &out.AttemptID, &out.QuestionID, &out.ResponseText,
		&selectedRaw, &out.AnsweredAt,
	)
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal(selectedRaw, &out.SelectedOptions)
	return &out, nil
}

func (r *pgRepository) GetResponses(ctx context.Context, attemptID uuid.UUID) ([]AttemptResponse, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT id, attempt_id, question_id, response_text,
			COALESCE(selected_options, '[]'::jsonb),
			is_correct, score, COALESCE(feedback,''), answered_at
		FROM attempt_responses
		WHERE attempt_id = $1
		ORDER BY answered_at ASC`, attemptID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var responses []AttemptResponse
	for rows.Next() {
		var resp AttemptResponse
		var selectedRaw []byte
		if err := rows.Scan(
			&resp.ID, &resp.AttemptID, &resp.QuestionID,
			&resp.ResponseText, &selectedRaw,
			&resp.IsCorrect, &resp.Score, &resp.Feedback, &resp.AnsweredAt,
		); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(selectedRaw, &resp.SelectedOptions)
		responses = append(responses, resp)
	}
	return responses, nil
}

func (r *pgRepository) UpdateResponseGrade(ctx context.Context, responseID uuid.UUID, isCorrect bool, score float64, feedback string) error {
	_, err := r.pool.Exec(ctx, `
		UPDATE attempt_responses
		SET is_correct = $2, score = $3, feedback = $4
		WHERE id = $1`,
		responseID, isCorrect, score, feedback,
	)
	return err
}

func (r *pgRepository) LinkToActivity(ctx context.Context, quizID, courseID, activityID uuid.UUID) error {
	_, err := r.pool.Exec(ctx, `
		UPDATE quizzes
		SET course_id = $2, activity_id = $3
		WHERE id = $1`,
		quizID, courseID, activityID,
	)
	return err
}

// ── Helpers ───────────────────────────────────────────────────────────────────

func scanQuiz(row pgx.Row) (*Quiz, error) {
	var q Quiz
	err := row.Scan(
		&q.ID, &q.CourseID, &q.ActivityID, &q.Title, &q.Description, &q.Instructions,
		&q.TimeLimitMins, &q.MaxAttempts, &q.PassScore,
		&q.ShuffleQuestions, &q.ShuffleOptions, &q.AllowReview, &q.ShowResults,
		&q.StartDate, &q.EndDate, &q.Status, &q.CreatedBy, &q.CreatedAt, &q.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	return &q, nil
}

func scanQuizRow(row pgx.Rows) (*Quiz, error) {
	var q Quiz
	err := row.Scan(
		&q.ID, &q.CourseID, &q.ActivityID, &q.Title, &q.Description, &q.Instructions,
		&q.TimeLimitMins, &q.MaxAttempts, &q.PassScore,
		&q.ShuffleQuestions, &q.ShuffleOptions, &q.AllowReview, &q.ShowResults,
		&q.StartDate, &q.EndDate, &q.Status, &q.CreatedBy, &q.CreatedAt, &q.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	return &q, nil
}
