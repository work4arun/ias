// Package repository provides PostgreSQL persistence for AALE plugin data.
package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/iassist/lms/plugins/activity/aale/models"
)

// ProfileRepository manages StudentAbilityProfile persistence.
type ProfileRepository struct {
	db *pgxpool.Pool
}

// NewProfileRepository creates a new ProfileRepository.
func NewProfileRepository(db *pgxpool.Pool) *ProfileRepository {
	return &ProfileRepository{db: db}
}

// Upsert creates or updates the ability profile for a (user, course) pair.
// If CourseID is nil it updates the global profile.
func (r *ProfileRepository) Upsert(ctx context.Context, in models.UpdateProfileInput) (*models.StudentAbilityProfile, error) {
	const q = `
		INSERT INTO aale_student_profiles
			(id, user_id, course_id, theta, theta_se,
			 total_items_answered, total_correct, last_session_id,
			 created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,NOW(),NOW())
		ON CONFLICT (user_id, COALESCE(course_id, '00000000-0000-0000-0000-000000000000'))
		DO UPDATE SET
			theta                 = EXCLUDED.theta,
			theta_se              = EXCLUDED.theta_se,
			total_items_answered  = aale_student_profiles.total_items_answered + EXCLUDED.total_items_answered,
			total_correct         = aale_student_profiles.total_correct        + EXCLUDED.total_correct,
			last_session_id       = EXCLUDED.last_session_id,
			updated_at            = NOW()
		RETURNING *`

	row := r.db.QueryRow(ctx, q,
		uuid.New(), in.UserID, in.CourseID,
		in.Theta, in.ThetaSE,
		in.ItemsAnswered, in.Correct,
		in.SessionID,
	)
	return scanProfile(row)
}

// GetByUserAndCourse retrieves the ability profile for a (user, course) pair.
func (r *ProfileRepository) GetByUserAndCourse(ctx context.Context, userID uuid.UUID, courseID *uuid.UUID) (*models.StudentAbilityProfile, error) {
	const q = `
		SELECT * FROM aale_student_profiles
		WHERE user_id = $1
		  AND COALESCE(course_id, '00000000-0000-0000-0000-000000000000')
		    = COALESCE($2, '00000000-0000-0000-0000-000000000000')`
	row := r.db.QueryRow(ctx, q, userID, courseID)
	profile, err := scanProfile(row)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil // not found
		}
		return nil, fmt.Errorf("profile repo GetByUserAndCourse: %w", err)
	}
	return profile, nil
}

// GetOrCreate returns an existing profile or creates a default one (θ=0).
func (r *ProfileRepository) GetOrCreate(ctx context.Context, userID uuid.UUID, courseID *uuid.UUID) (*models.StudentAbilityProfile, error) {
	profile, err := r.GetByUserAndCourse(ctx, userID, courseID)
	if err != nil {
		return nil, err
	}
	if profile != nil {
		return profile, nil
	}
	// Create default profile
	return r.Upsert(ctx, models.UpdateProfileInput{
		UserID:        userID,
		CourseID:      courseID,
		Theta:         0.0,
		ThetaSE:       1.0,
		ItemsAnswered: 0,
		Correct:       0,
		SessionID:     uuid.Nil,
	})
}

// ListByCourse returns all student profiles for a course, ordered by theta
// descending (highest performing first).  Used for the instructor leaderboard
// block.
func (r *ProfileRepository) ListByCourse(ctx context.Context, courseID uuid.UUID) ([]*models.StudentAbilityProfile, error) {
	const q = `
		SELECT * FROM aale_student_profiles
		WHERE course_id = $1
		ORDER BY theta DESC`
	rows, err := r.db.Query(ctx, q, courseID)
	if err != nil {
		return nil, fmt.Errorf("profile repo ListByCourse: %w", err)
	}
	defer rows.Close()
	return collectProfiles(rows)
}

// ─────────────────────────────────────────────────────────────────────────────
// Calibration helpers
// ─────────────────────────────────────────────────────────────────────────────

// UpsertCalibration creates or updates IRT item calibration data.
func (r *ProfileRepository) UpsertCalibration(ctx context.Context, in models.UpsertCalibrationInput) (*models.ItemCalibration, error) {
	const q = `
		INSERT INTO aale_item_calibrations
			(id, question_id, param_a, param_b, param_c,
			 n_total, n_correct, is_seeded, fit_rmsea, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,0,NOW(),NOW())
		ON CONFLICT (question_id) DO UPDATE SET
			param_a    = EXCLUDED.param_a,
			param_b    = EXCLUDED.param_b,
			param_c    = EXCLUDED.param_c,
			n_total    = EXCLUDED.n_total,
			n_correct  = EXCLUDED.n_correct,
			is_seeded  = EXCLUDED.is_seeded,
			updated_at = NOW()
		RETURNING *`

	row := r.db.QueryRow(ctx, q,
		uuid.New(), in.QuestionID,
		in.ParamA, in.ParamB, in.ParamC,
		in.NTotal, in.NCorrect, in.IsSeeded,
	)
	return scanCalibration(row)
}

// GetCalibration fetches the IRT parameters for a question.
func (r *ProfileRepository) GetCalibration(ctx context.Context, questionID uuid.UUID) (*models.ItemCalibration, error) {
	const q = `SELECT * FROM aale_item_calibrations WHERE question_id = $1`
	row := r.db.QueryRow(ctx, q, questionID)
	cal, err := scanCalibration(row)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil
		}
		return nil, fmt.Errorf("profile repo GetCalibration: %w", err)
	}
	return cal, nil
}

// GetCalibrationsByCourse fetches all calibrations for questions belonging to
// a course (via the question bank category link).
func (r *ProfileRepository) GetCalibrationsByCourse(ctx context.Context, courseID uuid.UUID) ([]*models.ItemCalibration, error) {
	const q = `
		SELECT ic.* FROM aale_item_calibrations ic
		JOIN questions q ON q.id = ic.question_id
		JOIN question_categories qc ON qc.id = q.category_id
		WHERE qc.course_id = $1`
	rows, err := r.db.Query(ctx, q, courseID)
	if err != nil {
		return nil, fmt.Errorf("profile repo GetCalibrationsByCourse: %w", err)
	}
	defer rows.Close()
	return collectCalibrations(rows)
}

// ─────────────────────────────────────────────────────────────────────────────
// Row scanners
// ─────────────────────────────────────────────────────────────────────────────

func scanProfile(row pgx.Row) (*models.StudentAbilityProfile, error) {
	var p models.StudentAbilityProfile
	err := row.Scan(
		&p.ID, &p.UserID, &p.CourseID,
		&p.Theta, &p.ThetaSE,
		&p.TotalItemsAnswered, &p.TotalCorrect,
		&p.LastSessionID, &p.CreatedAt, &p.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	return &p, nil
}

func collectProfiles(rows pgx.Rows) ([]*models.StudentAbilityProfile, error) {
	var profiles []*models.StudentAbilityProfile
	for rows.Next() {
		var p models.StudentAbilityProfile
		if err := rows.Scan(
			&p.ID, &p.UserID, &p.CourseID,
			&p.Theta, &p.ThetaSE,
			&p.TotalItemsAnswered, &p.TotalCorrect,
			&p.LastSessionID, &p.CreatedAt, &p.UpdatedAt,
		); err != nil {
			return nil, err
		}
		profiles = append(profiles, &p)
	}
	return profiles, rows.Err()
}

func scanCalibration(row pgx.Row) (*models.ItemCalibration, error) {
	var c models.ItemCalibration
	err := row.Scan(
		&c.ID, &c.QuestionID,
		&c.ParamA, &c.ParamB, &c.ParamC,
		&c.NTotal, &c.NCorrect, &c.IsSeeded, &c.FitRMSEA,
		&c.CreatedAt, &c.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	return &c, nil
}

func collectCalibrations(rows pgx.Rows) ([]*models.ItemCalibration, error) {
	var cals []*models.ItemCalibration
	for rows.Next() {
		var c models.ItemCalibration
		if err := rows.Scan(
			&c.ID, &c.QuestionID,
			&c.ParamA, &c.ParamB, &c.ParamC,
			&c.NTotal, &c.NCorrect, &c.IsSeeded, &c.FitRMSEA,
			&c.CreatedAt, &c.UpdatedAt,
		); err != nil {
			return nil, err
		}
		cals = append(cals, &c)
	}
	return cals, rows.Err()
}

// ensure time package is used (for future timestamp helpers)
var _ = time.Now
