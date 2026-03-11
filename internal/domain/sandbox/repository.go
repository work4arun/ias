package sandbox

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ── Repository interface ──────────────────────────────────────────────────────

// Repository handles persistence for code submissions and results.
type Repository interface {
	// Submissions
	CreateSubmission(ctx context.Context, in CreateSubmissionInput) (*CodeSubmission, error)
	GetSubmission(ctx context.Context, id uuid.UUID) (*CodeSubmission, error)
	UpdateSubmissionStatus(ctx context.Context, id uuid.UUID, status ExecutionStatus, score float64, testsPassed, testsTotal int, gradedAt *time.Time) error
	ListSubmissions(ctx context.Context, userID uuid.UUID, questionID *uuid.UUID) ([]*CodeSubmission, error)
	GetBestSubmission(ctx context.Context, userID, questionID uuid.UUID) (*CodeSubmission, error)
	CountAttempts(ctx context.Context, userID uuid.UUID, questionID *uuid.UUID) (int, error)

	// Execution results
	CreateExecutionResult(ctx context.Context, submissionID uuid.UUID, resp *RunResponse) (*ExecutionResult, error)
	GetExecutionResult(ctx context.Context, submissionID uuid.UUID) (*ExecutionResult, error)

	// Test case results
	CreateTestCaseResults(ctx context.Context, submissionID uuid.UUID, results []TestCaseResult) error
	GetTestCaseResults(ctx context.Context, submissionID uuid.UUID) ([]TestCaseResult, error)
}

// ── pgRepository ──────────────────────────────────────────────────────────────

type pgRepository struct {
	pool *pgxpool.Pool
}

// NewRepository creates a PostgreSQL-backed sandbox repository.
func NewRepository(pool *pgxpool.Pool) Repository {
	return &pgRepository{pool: pool}
}

// ── Submission methods ────────────────────────────────────────────────────────

func (r *pgRepository) CreateSubmission(ctx context.Context, in CreateSubmissionInput) (*CodeSubmission, error) {
	// Count prior attempts for attempt_number
	count, _ := r.CountAttempts(ctx, in.UserID, in.QuestionID)

	sub := &CodeSubmission{
		ID:            uuid.New(),
		UserID:        in.UserID,
		QuestionID:    in.QuestionID,
		QuizAttemptID: in.QuizAttemptID,
		Language:      in.Language,
		SourceCode:    in.SourceCode,
		Status:        StatusPending,
		MaxScore:      in.MaxScore,
		AttemptNumber: count + 1,
		SubmittedAt:   time.Now(),
	}

	_, err := r.pool.Exec(ctx, `
		INSERT INTO code_submissions
		  (id, user_id, question_id, quiz_attempt_id, language, source_code,
		   status, score, max_score, tests_passed, tests_total, attempt_number, submitted_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`,
		sub.ID, sub.UserID, sub.QuestionID, sub.QuizAttemptID,
		string(sub.Language), sub.SourceCode, string(sub.Status),
		sub.Score, sub.MaxScore, sub.TestsPassed, sub.TestsTotal,
		sub.AttemptNumber, sub.SubmittedAt,
	)
	if err != nil {
		return nil, fmt.Errorf("sandbox: create submission: %w", err)
	}
	return sub, nil
}

func (r *pgRepository) GetSubmission(ctx context.Context, id uuid.UUID) (*CodeSubmission, error) {
	row := r.pool.QueryRow(ctx, `
		SELECT id, user_id, question_id, quiz_attempt_id, language, source_code,
		       status, score, max_score, tests_passed, tests_total, attempt_number,
		       submitted_at, graded_at
		FROM code_submissions WHERE id = $1`, id)

	var s CodeSubmission
	var lang, status string
	err := row.Scan(
		&s.ID, &s.UserID, &s.QuestionID, &s.QuizAttemptID,
		&lang, &s.SourceCode, &status,
		&s.Score, &s.MaxScore, &s.TestsPassed, &s.TestsTotal,
		&s.AttemptNumber, &s.SubmittedAt, &s.GradedAt,
	)
	if err != nil {
		return nil, fmt.Errorf("sandbox: get submission: %w", err)
	}
	s.Language = Language(lang)
	s.Status = ExecutionStatus(status)
	return &s, nil
}

func (r *pgRepository) UpdateSubmissionStatus(ctx context.Context, id uuid.UUID, status ExecutionStatus, score float64, testsPassed, testsTotal int, gradedAt *time.Time) error {
	_, err := r.pool.Exec(ctx, `
		UPDATE code_submissions
		SET status=$2, score=$3, tests_passed=$4, tests_total=$5, graded_at=$6
		WHERE id=$1`,
		id, string(status), score, testsPassed, testsTotal, gradedAt,
	)
	return err
}

func (r *pgRepository) ListSubmissions(ctx context.Context, userID uuid.UUID, questionID *uuid.UUID) ([]*CodeSubmission, error) {
	var query string
	var args []any

	if questionID != nil {
		query = `SELECT id, user_id, question_id, quiz_attempt_id, language, source_code,
		               status, score, max_score, tests_passed, tests_total, attempt_number,
		               submitted_at, graded_at
		         FROM code_submissions
		         WHERE user_id=$1 AND question_id=$2
		         ORDER BY submitted_at DESC`
		args = []any{userID, *questionID}
	} else {
		query = `SELECT id, user_id, question_id, quiz_attempt_id, language, source_code,
		               status, score, max_score, tests_passed, tests_total, attempt_number,
		               submitted_at, graded_at
		         FROM code_submissions
		         WHERE user_id=$1
		         ORDER BY submitted_at DESC LIMIT 50`
		args = []any{userID}
	}

	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var subs []*CodeSubmission
	for rows.Next() {
		var s CodeSubmission
		var lang, status string
		if err := rows.Scan(
			&s.ID, &s.UserID, &s.QuestionID, &s.QuizAttemptID,
			&lang, &s.SourceCode, &status,
			&s.Score, &s.MaxScore, &s.TestsPassed, &s.TestsTotal,
			&s.AttemptNumber, &s.SubmittedAt, &s.GradedAt,
		); err != nil {
			continue
		}
		s.Language = Language(lang)
		s.Status = ExecutionStatus(status)
		subs = append(subs, &s)
	}
	return subs, nil
}

func (r *pgRepository) GetBestSubmission(ctx context.Context, userID, questionID uuid.UUID) (*CodeSubmission, error) {
	row := r.pool.QueryRow(ctx, `
		SELECT id, user_id, question_id, quiz_attempt_id, language, source_code,
		       status, score, max_score, tests_passed, tests_total, attempt_number,
		       submitted_at, graded_at
		FROM code_submissions
		WHERE user_id=$1 AND question_id=$2
		ORDER BY score DESC, submitted_at DESC
		LIMIT 1`, userID, questionID)

	var s CodeSubmission
	var lang, status string
	err := row.Scan(
		&s.ID, &s.UserID, &s.QuestionID, &s.QuizAttemptID,
		&lang, &s.SourceCode, &status,
		&s.Score, &s.MaxScore, &s.TestsPassed, &s.TestsTotal,
		&s.AttemptNumber, &s.SubmittedAt, &s.GradedAt,
	)
	if err != nil {
		return nil, fmt.Errorf("sandbox: best submission: %w", err)
	}
	s.Language = Language(lang)
	s.Status = ExecutionStatus(status)
	return &s, nil
}

func (r *pgRepository) CountAttempts(ctx context.Context, userID uuid.UUID, questionID *uuid.UUID) (int, error) {
	var count int
	var err error
	if questionID != nil {
		err = r.pool.QueryRow(ctx,
			`SELECT COUNT(*) FROM code_submissions WHERE user_id=$1 AND question_id=$2`,
			userID, *questionID).Scan(&count)
	} else {
		err = r.pool.QueryRow(ctx,
			`SELECT COUNT(*) FROM code_submissions WHERE user_id=$1`,
			userID).Scan(&count)
	}
	return count, err
}

// ── Execution result methods ──────────────────────────────────────────────────

func (r *pgRepository) CreateExecutionResult(ctx context.Context, submissionID uuid.UUID, resp *RunResponse) (*ExecutionResult, error) {
	result := &ExecutionResult{
		ID:            uuid.New(),
		SubmissionID:  submissionID,
		Stdout:        resp.Stdout,
		Stderr:        resp.Stderr,
		CompileOutput: resp.CompileOutput,
		ExitCode:      resp.ExitCode,
		TimeMs:        resp.TimeMs,
		MemoryKB:      resp.MemoryKB,
		Status:        resp.Status,
		ExecutedAt:    time.Now(),
	}

	_, err := r.pool.Exec(ctx, `
		INSERT INTO execution_results
		  (id, submission_id, stdout, stderr, compile_output, exit_code, time_ms, memory_kb, status, executed_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
		result.ID, result.SubmissionID, result.Stdout, result.Stderr,
		result.CompileOutput, result.ExitCode, result.TimeMs, result.MemoryKB,
		string(result.Status), result.ExecutedAt,
	)
	if err != nil {
		return nil, fmt.Errorf("sandbox: create execution result: %w", err)
	}
	return result, nil
}

func (r *pgRepository) GetExecutionResult(ctx context.Context, submissionID uuid.UUID) (*ExecutionResult, error) {
	row := r.pool.QueryRow(ctx, `
		SELECT id, submission_id, stdout, stderr, compile_output, exit_code,
		       time_ms, memory_kb, status, executed_at
		FROM execution_results WHERE submission_id=$1
		ORDER BY executed_at DESC LIMIT 1`, submissionID)

	var res ExecutionResult
	var status string
	err := row.Scan(
		&res.ID, &res.SubmissionID, &res.Stdout, &res.Stderr, &res.CompileOutput,
		&res.ExitCode, &res.TimeMs, &res.MemoryKB, &status, &res.ExecutedAt,
	)
	if err != nil {
		return nil, err
	}
	res.Status = ExecutionStatus(status)
	return &res, nil
}

// ── Test case result methods ──────────────────────────────────────────────────

func (r *pgRepository) CreateTestCaseResults(ctx context.Context, submissionID uuid.UUID, results []TestCaseResult) error {
	for _, tcr := range results {
		_, err := r.pool.Exec(ctx, `
			INSERT INTO test_case_results
			  (id, submission_id, test_index, input, expected_output, actual_output,
			   passed, time_ms, error_message)
			VALUES (gen_random_uuid(),$1,$2,$3,$4,$5,$6,$7,$8)`,
			submissionID, tcr.TestIndex, tcr.Input, tcr.ExpectedOutput,
			tcr.ActualOutput, tcr.Passed, tcr.TimeMs, tcr.ErrorMessage,
		)
		if err != nil {
			return fmt.Errorf("sandbox: create test case result: %w", err)
		}
	}
	return nil
}

func (r *pgRepository) GetTestCaseResults(ctx context.Context, submissionID uuid.UUID) ([]TestCaseResult, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT test_index, input, expected_output, actual_output, passed, time_ms, error_message
		FROM test_case_results WHERE submission_id=$1
		ORDER BY test_index`, submissionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var results []TestCaseResult
	for rows.Next() {
		var tcr TestCaseResult
		if err := rows.Scan(
			&tcr.TestIndex, &tcr.Input, &tcr.ExpectedOutput, &tcr.ActualOutput,
			&tcr.Passed, &tcr.TimeMs, &tcr.ErrorMessage,
		); err != nil {
			continue
		}
		results = append(results, tcr)
	}
	return results, nil
}
