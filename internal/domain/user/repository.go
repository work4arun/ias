package user

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrNotFound is returned when a user is not found.
var ErrNotFound = errors.New("user: not found")

// ErrDuplicateEmail is returned when an email already exists.
var ErrDuplicateEmail = errors.New("user: email already exists")

// ErrDuplicateUsername is returned when a username already exists.
var ErrDuplicateUsername = errors.New("user: username already exists")

// Repository defines the persistence interface for the user domain.
type Repository interface {
	Create(ctx context.Context, u *User) error
	GetByID(ctx context.Context, id uuid.UUID) (*User, error)
	GetByEmail(ctx context.Context, email string) (*User, error)
	GetByUsername(ctx context.Context, username string) (*User, error)
	Update(ctx context.Context, u *User) error
	UpdatePassword(ctx context.Context, id uuid.UUID, hashedPassword string) error
	UpdateLastLogin(ctx context.Context, id uuid.UUID) error
	SetVerified(ctx context.Context, id uuid.UUID) error
	List(ctx context.Context, filter ListUsersFilter) (ListUsersResult, error)
	Delete(ctx context.Context, id uuid.UUID) error
	Exists(ctx context.Context, id uuid.UUID) (bool, error)
}

// pgRepository is the PostgreSQL implementation.
type pgRepository struct {
	pool *pgxpool.Pool
}

// NewRepository creates a new PostgreSQL-backed user repository.
func NewRepository(pool *pgxpool.Pool) Repository {
	return &pgRepository{pool: pool}
}

func (r *pgRepository) Create(ctx context.Context, u *User) error {
	const query = `
		INSERT INTO users (id, email, username, full_name, password, role, avatar_url, bio)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		RETURNING created_at, updated_at`

	err := r.pool.QueryRow(ctx, query,
		u.ID, u.Email, u.Username, u.FullName,
		u.Password, u.Role, u.AvatarURL, u.Bio,
	).Scan(&u.CreatedAt, &u.UpdatedAt)

	if err != nil {
		if strings.Contains(err.Error(), "users_email_key") {
			return ErrDuplicateEmail
		}
		if strings.Contains(err.Error(), "users_username_key") {
			return ErrDuplicateUsername
		}
		return fmt.Errorf("user.Create: %w", err)
	}
	return nil
}

func (r *pgRepository) GetByID(ctx context.Context, id uuid.UUID) (*User, error) {
	const query = `
		SELECT id, email, username, full_name, password, role,
		       avatar_url, bio, is_active, is_verified, last_login,
		       created_at, updated_at
		FROM users WHERE id = $1`

	u := &User{}
	err := r.pool.QueryRow(ctx, query, id).Scan(
		&u.ID, &u.Email, &u.Username, &u.FullName, &u.Password, &u.Role,
		&u.AvatarURL, &u.Bio, &u.IsActive, &u.IsVerified, &u.LastLogin,
		&u.CreatedAt, &u.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("user.GetByID: %w", err)
	}
	return u, nil
}

func (r *pgRepository) GetByEmail(ctx context.Context, email string) (*User, error) {
	const query = `
		SELECT id, email, username, full_name, password, role,
		       avatar_url, bio, is_active, is_verified, last_login,
		       created_at, updated_at
		FROM users WHERE email = $1`

	u := &User{}
	err := r.pool.QueryRow(ctx, query, email).Scan(
		&u.ID, &u.Email, &u.Username, &u.FullName, &u.Password, &u.Role,
		&u.AvatarURL, &u.Bio, &u.IsActive, &u.IsVerified, &u.LastLogin,
		&u.CreatedAt, &u.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("user.GetByEmail: %w", err)
	}
	return u, nil
}

func (r *pgRepository) GetByUsername(ctx context.Context, username string) (*User, error) {
	const query = `
		SELECT id, email, username, full_name, password, role,
		       avatar_url, bio, is_active, is_verified, last_login,
		       created_at, updated_at
		FROM users WHERE username = $1`

	u := &User{}
	err := r.pool.QueryRow(ctx, query, username).Scan(
		&u.ID, &u.Email, &u.Username, &u.FullName, &u.Password, &u.Role,
		&u.AvatarURL, &u.Bio, &u.IsActive, &u.IsVerified, &u.LastLogin,
		&u.CreatedAt, &u.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("user.GetByUsername: %w", err)
	}
	return u, nil
}

func (r *pgRepository) Update(ctx context.Context, u *User) error {
	const query = `
		UPDATE users
		SET full_name = $2, bio = $3, avatar_url = $4
		WHERE id = $1
		RETURNING updated_at`

	err := r.pool.QueryRow(ctx, query, u.ID, u.FullName, u.Bio, u.AvatarURL).
		Scan(&u.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

func (r *pgRepository) UpdatePassword(ctx context.Context, id uuid.UUID, hashedPassword string) error {
	const query = `UPDATE users SET password = $2, updated_at = NOW() WHERE id = $1`
	tag, err := r.pool.Exec(ctx, query, id, hashedPassword)
	if err != nil {
		return fmt.Errorf("user.UpdatePassword: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *pgRepository) UpdateLastLogin(ctx context.Context, id uuid.UUID) error {
	const query = `UPDATE users SET last_login = NOW() WHERE id = $1`
	_, err := r.pool.Exec(ctx, query, id)
	return err
}

func (r *pgRepository) SetVerified(ctx context.Context, id uuid.UUID) error {
	const query = `UPDATE users SET is_verified = TRUE, updated_at = NOW() WHERE id = $1`
	_, err := r.pool.Exec(ctx, query, id)
	return err
}

func (r *pgRepository) List(ctx context.Context, filter ListUsersFilter) (ListUsersResult, error) {
	if filter.Page <= 0 {
		filter.Page = 1
	}
	if filter.PageSize <= 0 || filter.PageSize > 100 {
		filter.PageSize = 20
	}

	args := []any{}
	conditions := []string{"1=1"}
	argIdx := 1

	if filter.Role != nil {
		conditions = append(conditions, fmt.Sprintf("role = $%d", argIdx))
		args = append(args, *filter.Role)
		argIdx++
	}
	if filter.Search != "" {
		conditions = append(conditions, fmt.Sprintf(
			"(full_name ILIKE $%d OR email ILIKE $%d OR username ILIKE $%d)",
			argIdx, argIdx, argIdx,
		))
		args = append(args, "%"+filter.Search+"%")
		argIdx++
	}

	where := strings.Join(conditions, " AND ")
	countQuery := fmt.Sprintf(`SELECT COUNT(*) FROM users WHERE %s`, where)

	var total int64
	if err := r.pool.QueryRow(ctx, countQuery, args...).Scan(&total); err != nil {
		return ListUsersResult{}, err
	}

	offset := (filter.Page - 1) * filter.PageSize
	listArgs := append(args, filter.PageSize, offset)
	listQuery := fmt.Sprintf(`
		SELECT id, email, username, full_name, password, role,
		       avatar_url, bio, is_active, is_verified, last_login,
		       created_at, updated_at
		FROM users WHERE %s
		ORDER BY created_at DESC
		LIMIT $%d OFFSET $%d`, where, argIdx, argIdx+1)

	rows, err := r.pool.Query(ctx, listQuery, listArgs...)
	if err != nil {
		return ListUsersResult{}, err
	}
	defer rows.Close()

	users := make([]User, 0)
	for rows.Next() {
		u := User{}
		if err := rows.Scan(
			&u.ID, &u.Email, &u.Username, &u.FullName, &u.Password, &u.Role,
			&u.AvatarURL, &u.Bio, &u.IsActive, &u.IsVerified, &u.LastLogin,
			&u.CreatedAt, &u.UpdatedAt,
		); err != nil {
			return ListUsersResult{}, err
		}
		users = append(users, u)
	}

	return ListUsersResult{
		Users:      users,
		TotalCount: total,
		Page:       filter.Page,
		PageSize:   filter.PageSize,
	}, nil
}

func (r *pgRepository) Delete(ctx context.Context, id uuid.UUID) error {
	const query = `DELETE FROM users WHERE id = $1`
	tag, err := r.pool.Exec(ctx, query, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *pgRepository) Exists(ctx context.Context, id uuid.UUID) (bool, error) {
	const query = `SELECT EXISTS(SELECT 1 FROM users WHERE id = $1)`
	var exists bool
	return exists, r.pool.QueryRow(ctx, query, id).Scan(&exists)
}
