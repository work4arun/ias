package question

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrNotFound = errors.New("question: not found")

// Repository defines the persistence interface for the question bank.
type Repository interface {
	// Questions
	CreateQuestion(ctx context.Context, q *Question) error
	GetQuestion(ctx context.Context, id uuid.UUID) (*Question, error)
	UpdateQuestion(ctx context.Context, q *Question) error
	DeleteQuestion(ctx context.Context, id uuid.UUID) error
	ListQuestions(ctx context.Context, f ListQuestionsFilter) (ListQuestionsResult, error)

	// Options
	CreateOptions(ctx context.Context, questionID uuid.UUID, opts []Option) error
	DeleteOptions(ctx context.Context, questionID uuid.UUID) error

	// Categories
	CreateCategory(ctx context.Context, c *Category) error
	GetCategory(ctx context.Context, id uuid.UUID) (*Category, error)
	ListCategories(ctx context.Context, courseID *uuid.UUID) ([]Category, error)
	DeleteCategory(ctx context.Context, id uuid.UUID) error
}

type pgRepository struct {
	pool *pgxpool.Pool
}

func NewRepository(pool *pgxpool.Pool) Repository {
	return &pgRepository{pool: pool}
}

// ─────────────────────────────────────────────────────────────────────────────
// Questions
// ─────────────────────────────────────────────────────────────────────────────

func (r *pgRepository) CreateQuestion(ctx context.Context, q *Question) error {
	const query = `
		INSERT INTO questions
		    (id, category_id, question_type, title, body, difficulty,
		     max_score, tags, hint, explanation, is_public, version, parent_id, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)
		RETURNING created_at, updated_at`

	return r.pool.QueryRow(ctx, query,
		q.ID, q.CategoryID, q.QuestionType, q.Title, q.Body,
		q.Difficulty, q.MaxScore, q.Tags, q.Hint, q.Explanation,
		q.IsPublic, q.Version, q.ParentID, q.CreatedBy,
	).Scan(&q.CreatedAt, &q.UpdatedAt)
}

func (r *pgRepository) GetQuestion(ctx context.Context, id uuid.UUID) (*Question, error) {
	const query = `
		SELECT id, category_id, question_type, title, body, difficulty,
		       max_score, tags, hint, explanation, is_public, version,
		       parent_id, created_by, created_at, updated_at
		FROM questions WHERE id = $1`

	q := &Question{}
	err := r.pool.QueryRow(ctx, query, id).Scan(
		&q.ID, &q.CategoryID, &q.QuestionType, &q.Title, &q.Body, &q.Difficulty,
		&q.MaxScore, &q.Tags, &q.Hint, &q.Explanation, &q.IsPublic, &q.Version,
		&q.ParentID, &q.CreatedBy, &q.CreatedAt, &q.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("question.GetQuestion: %w", err)
	}

	// Load options
	opts, err := r.loadOptions(ctx, id)
	if err != nil {
		return nil, err
	}
	q.Options = opts
	return q, nil
}

func (r *pgRepository) UpdateQuestion(ctx context.Context, q *Question) error {
	const query = `
		UPDATE questions
		SET category_id=$2, title=$3, body=$4, difficulty=$5,
		    max_score=$6, tags=$7, hint=$8, explanation=$9, is_public=$10
		WHERE id=$1
		RETURNING updated_at`
	return r.pool.QueryRow(ctx, query,
		q.ID, q.CategoryID, q.Title, q.Body, q.Difficulty,
		q.MaxScore, q.Tags, q.Hint, q.Explanation, q.IsPublic,
	).Scan(&q.UpdatedAt)
}

func (r *pgRepository) DeleteQuestion(ctx context.Context, id uuid.UUID) error {
	tag, err := r.pool.Exec(ctx, `DELETE FROM questions WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *pgRepository) ListQuestions(ctx context.Context, f ListQuestionsFilter) (ListQuestionsResult, error) {
	if f.Page <= 0 {
		f.Page = 1
	}
	if f.PageSize <= 0 || f.PageSize > 100 {
		f.PageSize = 20
	}

	conditions := []string{"1=1"}
	args := []any{}
	idx := 1

	if f.CategoryID != nil {
		conditions = append(conditions, fmt.Sprintf("category_id = $%d", idx))
		args = append(args, *f.CategoryID)
		idx++
	}
	if f.QuestionType != nil {
		conditions = append(conditions, fmt.Sprintf("question_type = $%d", idx))
		args = append(args, *f.QuestionType)
		idx++
	}
	if f.Difficulty != nil {
		conditions = append(conditions, fmt.Sprintf("difficulty = $%d", idx))
		args = append(args, *f.Difficulty)
		idx++
	}
	if f.CreatedBy != nil {
		conditions = append(conditions, fmt.Sprintf("created_by = $%d", idx))
		args = append(args, *f.CreatedBy)
		idx++
	}
	if f.Search != "" {
		conditions = append(conditions, fmt.Sprintf(
			"(title ILIKE $%d OR body ILIKE $%d)", idx, idx))
		args = append(args, "%"+f.Search+"%")
		idx++
	}

	where := strings.Join(conditions, " AND ")

	var total int64
	if err := r.pool.QueryRow(ctx,
		fmt.Sprintf(`SELECT COUNT(*) FROM questions WHERE %s`, where), args...,
	).Scan(&total); err != nil {
		return ListQuestionsResult{}, err
	}

	offset := (f.Page - 1) * f.PageSize
	listArgs := append(args, f.PageSize, offset)
	listQuery := fmt.Sprintf(`
		SELECT id, category_id, question_type, title, body, difficulty,
		       max_score, tags, hint, explanation, is_public, version,
		       parent_id, created_by, created_at, updated_at
		FROM questions WHERE %s
		ORDER BY created_at DESC
		LIMIT $%d OFFSET $%d`, where, idx, idx+1)

	rows, err := r.pool.Query(ctx, listQuery, listArgs...)
	if err != nil {
		return ListQuestionsResult{}, err
	}
	defer rows.Close()

	qs := make([]Question, 0)
	for rows.Next() {
		q := Question{}
		if err := rows.Scan(
			&q.ID, &q.CategoryID, &q.QuestionType, &q.Title, &q.Body, &q.Difficulty,
			&q.MaxScore, &q.Tags, &q.Hint, &q.Explanation, &q.IsPublic, &q.Version,
			&q.ParentID, &q.CreatedBy, &q.CreatedAt, &q.UpdatedAt,
		); err != nil {
			return ListQuestionsResult{}, err
		}
		qs = append(qs, q)
	}

	return ListQuestionsResult{
		Questions:  qs,
		TotalCount: total,
		Page:       f.Page,
		PageSize:   f.PageSize,
	}, nil
}

// ─────────────────────────────────────────────────────────────────────────────
// Options
// ─────────────────────────────────────────────────────────────────────────────

func (r *pgRepository) CreateOptions(ctx context.Context, questionID uuid.UUID, opts []Option) error {
	for _, o := range opts {
		const q = `INSERT INTO question_options (id, question_id, body, is_correct, position, feedback)
		           VALUES ($1,$2,$3,$4,$5,$6)`
		if _, err := r.pool.Exec(ctx, q, o.ID, questionID, o.Body, o.IsCorrect, o.Position, o.Feedback); err != nil {
			return fmt.Errorf("question.CreateOptions: %w", err)
		}
	}
	return nil
}

func (r *pgRepository) DeleteOptions(ctx context.Context, questionID uuid.UUID) error {
	_, err := r.pool.Exec(ctx, `DELETE FROM question_options WHERE question_id = $1`, questionID)
	return err
}

func (r *pgRepository) loadOptions(ctx context.Context, questionID uuid.UUID) ([]Option, error) {
	const q = `SELECT id, question_id, body, is_correct, position, feedback
	           FROM question_options WHERE question_id = $1 ORDER BY position`
	rows, err := r.pool.Query(ctx, q, questionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	opts := make([]Option, 0)
	for rows.Next() {
		o := Option{}
		if err := rows.Scan(&o.ID, &o.QuestionID, &o.Body, &o.IsCorrect, &o.Position, &o.Feedback); err != nil {
			return nil, err
		}
		opts = append(opts, o)
	}
	return opts, nil
}

// ─────────────────────────────────────────────────────────────────────────────
// Categories
// ─────────────────────────────────────────────────────────────────────────────

func (r *pgRepository) CreateCategory(ctx context.Context, c *Category) error {
	const query = `
		INSERT INTO question_categories (id, name, description, parent_id, course_id, created_by)
		VALUES ($1,$2,$3,$4,$5,$6)
		RETURNING created_at`
	return r.pool.QueryRow(ctx, query,
		c.ID, c.Name, c.Description, c.ParentID, c.CourseID, c.CreatedBy,
	).Scan(&c.CreatedAt)
}

func (r *pgRepository) GetCategory(ctx context.Context, id uuid.UUID) (*Category, error) {
	const query = `SELECT id, name, description, parent_id, course_id, created_by, created_at
	               FROM question_categories WHERE id = $1`
	c := &Category{}
	err := r.pool.QueryRow(ctx, query, id).Scan(
		&c.ID, &c.Name, &c.Description, &c.ParentID, &c.CourseID, &c.CreatedBy, &c.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return c, err
}

func (r *pgRepository) ListCategories(ctx context.Context, courseID *uuid.UUID) ([]Category, error) {
	var (
		rows pgx.Rows
		err  error
	)
	if courseID != nil {
		rows, err = r.pool.Query(ctx,
			`SELECT id, name, description, parent_id, course_id, created_by, created_at
			 FROM question_categories WHERE course_id = $1 OR course_id IS NULL ORDER BY name`, *courseID)
	} else {
		rows, err = r.pool.Query(ctx,
			`SELECT id, name, description, parent_id, course_id, created_by, created_at
			 FROM question_categories WHERE course_id IS NULL ORDER BY name`)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	cats := make([]Category, 0)
	for rows.Next() {
		c := Category{}
		if err := rows.Scan(&c.ID, &c.Name, &c.Description, &c.ParentID,
			&c.CourseID, &c.CreatedBy, &c.CreatedAt); err != nil {
			return nil, err
		}
		cats = append(cats, c)
	}
	return cats, nil
}

func (r *pgRepository) DeleteCategory(ctx context.Context, id uuid.UUID) error {
	_, err := r.pool.Exec(ctx, `DELETE FROM question_categories WHERE id = $1`, id)
	return err
}
