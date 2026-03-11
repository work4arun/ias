package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/iassist/lms/plugins/activity/aale/engine"
	"github.com/iassist/lms/plugins/activity/aale/models"
)

// SessionRepository manages AdaptiveSession and SessionItem persistence.
type SessionRepository struct {
	db *pgxpool.Pool
}

// NewSessionRepository creates a new SessionRepository.
func NewSessionRepository(db *pgxpool.Pool) *SessionRepository {
	return &SessionRepository{db: db}
}

// Create inserts a new AdaptiveSession row.
func (r *SessionRepository) Create(ctx context.Context, in models.CreateSessionInput) (*models.AdaptiveSession, error) {
	id := uuid.New()
	const q = `
		INSERT INTO aale_sessions
			(id, activity_id, user_id, course_id,
			 current_theta, current_theta_se, accumulated_info,
			 items_answered, correct_answers,
			 max_items, min_items, target_se, time_limit_seconds,
			 completed, stop_reason, final_score, max_score,
			 started_at)
		VALUES ($1,$2,$3,$4, $5,$6,$7, $8,$9, $10,$11,$12,$13, false,'',0,0, NOW())
		RETURNING *`

	row := r.db.QueryRow(ctx, q,
		id, in.ActivityID, in.UserID, in.CourseID,
		in.InitialTheta, 1.0, 0.0,
		0, 0,
		in.MaxItems, in.MinItems, in.TargetSE, in.TimeLimitSeconds,
	)
	return scanSession(row)
}

// GetByID fetches a session by its primary key.
func (r *SessionRepository) GetByID(ctx context.Context, sessionID uuid.UUID) (*models.AdaptiveSession, error) {
	const q = `SELECT * FROM aale_sessions WHERE id = $1`
	row := r.db.QueryRow(ctx, q, sessionID)
	session, err := scanSession(row)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil
		}
		return nil, fmt.Errorf("session repo GetByID: %w", err)
	}
	return session, nil
}

// GetActiveByActivityAndUser returns the most recent in-progress session, if any.
func (r *SessionRepository) GetActiveByActivityAndUser(ctx context.Context, activityID, userID uuid.UUID) (*models.AdaptiveSession, error) {
	const q = `
		SELECT * FROM aale_sessions
		WHERE activity_id = $1 AND user_id = $2 AND completed = false
		ORDER BY started_at DESC
		LIMIT 1`
	row := r.db.QueryRow(ctx, q, activityID, userID)
	session, err := scanSession(row)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil
		}
		return nil, fmt.Errorf("session repo GetActive: %w", err)
	}
	return session, nil
}

// UpdateTheta saves a new theta / SE / accumulated info after each item.
func (r *SessionRepository) UpdateTheta(ctx context.Context,
	sessionID uuid.UUID,
	theta, thetaSE, accInfo float64,
	itemsAnswered, correctAnswers int,
) error {
	const q = `
		UPDATE aale_sessions SET
			current_theta    = $2,
			current_theta_se = $3,
			accumulated_info = $4,
			items_answered   = $5,
			correct_answers  = $6
		WHERE id = $1`
	_, err := r.db.Exec(ctx, q, sessionID, theta, thetaSE, accInfo, itemsAnswered, correctAnswers)
	if err != nil {
		return fmt.Errorf("session repo UpdateTheta: %w", err)
	}
	return nil
}

// Complete marks the session as finished and stores the final grade.
func (r *SessionRepository) Complete(ctx context.Context,
	sessionID uuid.UUID,
	reason engine.StopReason,
	finalScore, maxScore float64,
) error {
	now := time.Now()
	const q = `
		UPDATE aale_sessions SET
			completed    = true,
			stop_reason  = $2,
			final_score  = $3,
			max_score    = $4,
			completed_at = $5
		WHERE id = $1`
	_, err := r.db.Exec(ctx, q, sessionID, string(reason), finalScore, maxScore, now)
	if err != nil {
		return fmt.Errorf("session repo Complete: %w", err)
	}
	return nil
}

// ─────────────────────────────────────────────────────────────────────────────
// Session Items
// ─────────────────────────────────────────────────────────────────────────────

// RecordItem inserts a SessionItem row.
func (r *SessionRepository) RecordItem(ctx context.Context, in models.RecordItemInput) (*models.SessionItem, error) {
	id := uuid.New()

	optsJSON, err := json.Marshal(in.SelectedOptions)
	if err != nil {
		optsJSON = []byte("[]")
	}

	const q = `
		INSERT INTO aale_session_items
			(id, session_id, question_id, position,
			 theta_before, theta_after, se_before, se_after, info_gain,
			 irt_param_a, irt_param_b, irt_param_c,
			 response_text, selected_options, is_correct, score, max_score,
			 answered_at)
		VALUES ($1,$2,$3,$4, $5,$6,$7,$8,$9, $10,$11,$12, $13,$14,$15,$16,$17, NOW())
		RETURNING *`

	row := r.db.QueryRow(ctx, q,
		id, in.SessionID, in.QuestionID, in.Position,
		in.ThetaBefore, in.ThetaAfter, in.SEBefore, in.SEAfter, in.InfoGain,
		in.IRTParamA, in.IRTParamB, in.IRTParamC,
		in.ResponseText, optsJSON, in.IsCorrect, in.Score, in.MaxScore,
	)
	return scanSessionItem(row)
}

// ListItemsBySession returns all items for a session in position order.
func (r *SessionRepository) ListItemsBySession(ctx context.Context, sessionID uuid.UUID) ([]models.SessionItem, error) {
	const q = `
		SELECT * FROM aale_session_items
		WHERE session_id = $1
		ORDER BY position ASC`
	rows, err := r.db.Query(ctx, q, sessionID)
	if err != nil {
		return nil, fmt.Errorf("session repo ListItems: %w", err)
	}
	defer rows.Close()
	return collectSessionItems(rows)
}

// GetAdministeredQuestionIDs returns the set of question IDs already used in
// this session (for deduplication in CAT selection).
func (r *SessionRepository) GetAdministeredQuestionIDs(ctx context.Context, sessionID uuid.UUID) (map[uuid.UUID]bool, error) {
	const q = `SELECT question_id FROM aale_session_items WHERE session_id = $1`
	rows, err := r.db.Query(ctx, q, sessionID)
	if err != nil {
		return nil, fmt.Errorf("session repo GetAdministered: %w", err)
	}
	defer rows.Close()
	used := make(map[uuid.UUID]bool)
	for rows.Next() {
		var qid uuid.UUID
		if err := rows.Scan(&qid); err != nil {
			return nil, err
		}
		used[qid] = true
	}
	return used, rows.Err()
}

// ─────────────────────────────────────────────────────────────────────────────
// Row scanners
// ─────────────────────────────────────────────────────────────────────────────

func scanSession(row pgx.Row) (*models.AdaptiveSession, error) {
	var s models.AdaptiveSession
	var stopReason string
	err := row.Scan(
		&s.ID, &s.ActivityID, &s.UserID, &s.CourseID,
		&s.CurrentTheta, &s.CurrentThetaSE, &s.AccumulatedInfo,
		&s.ItemsAnswered, &s.CorrectAnswers,
		&s.MaxItems, &s.MinItems, &s.TargetSE, &s.TimeLimitSeconds,
		&s.Completed, &stopReason, &s.FinalScore, &s.MaxScore,
		&s.StartedAt, &s.CompletedAt,
	)
	if err != nil {
		return nil, err
	}
	s.StopReason = engine.StopReason(stopReason)
	return &s, nil
}

func scanSessionItem(row pgx.Row) (*models.SessionItem, error) {
	var si models.SessionItem
	var optsJSON []byte
	err := row.Scan(
		&si.ID, &si.SessionID, &si.QuestionID, &si.Position,
		&si.ThetaBefore, &si.ThetaAfter, &si.SEBefore, &si.SEAfter, &si.InfoGain,
		&si.IRTParamA, &si.IRTParamB, &si.IRTParamC,
		&si.ResponseText, &optsJSON, &si.IsCorrect, &si.Score, &si.MaxScore,
		&si.AnsweredAt,
	)
	if err != nil {
		return nil, err
	}
	if len(optsJSON) > 0 {
		_ = json.Unmarshal(optsJSON, &si.SelectedOptions)
	}
	return &si, nil
}

func collectSessionItems(rows pgx.Rows) ([]models.SessionItem, error) {
	var items []models.SessionItem
	for rows.Next() {
		var si models.SessionItem
		var optsJSON []byte
		if err := rows.Scan(
			&si.ID, &si.SessionID, &si.QuestionID, &si.Position,
			&si.ThetaBefore, &si.ThetaAfter, &si.SEBefore, &si.SEAfter, &si.InfoGain,
			&si.IRTParamA, &si.IRTParamB, &si.IRTParamC,
			&si.ResponseText, &optsJSON, &si.IsCorrect, &si.Score, &si.MaxScore,
			&si.AnsweredAt,
		); err != nil {
			return nil, err
		}
		if len(optsJSON) > 0 {
			_ = json.Unmarshal(optsJSON, &si.SelectedOptions)
		}
		items = append(items, si)
	}
	return items, rows.Err()
}
