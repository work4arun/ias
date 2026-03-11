// Package service wires together the engine, models, and repository layers
// into the public AALE API consumed by the plugin and HTTP handlers.
package service

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/zap"

	"github.com/iassist/lms/plugins"
	"github.com/iassist/lms/plugins/activity/aale/engine"
	"github.com/iassist/lms/plugins/activity/aale/models"
	"github.com/iassist/lms/plugins/activity/aale/repository"
)

// ─────────────────────────────────────────────────────────────────────────────
// Dependencies
// ─────────────────────────────────────────────────────────────────────────────

// QuestionBankPort defines what the AALE service needs from the question bank.
// Implemented by the question domain's service; defined here as a port to
// maintain clean architecture boundaries.
type QuestionBankPort interface {
	// GetCandidatesByActivity returns question IDs and difficulties available
	// for a given AALE activity ID (linked via the question bank category).
	GetCandidatesByActivity(ctx context.Context, activityID uuid.UUID) ([]QuestionCandidate, error)
	// GetQuestionType returns the question type string (mcq, true_false, etc.).
	GetQuestionType(ctx context.Context, questionID uuid.UUID) (string, error)
}

// QuestionCandidate is a lightweight view of a question for CAT purposes.
type QuestionCandidate struct {
	ID         uuid.UUID
	Difficulty string // easy | medium | hard | expert
	CategoryID uuid.UUID
}

// GradebookPort pushes the final AALE score into the gradebook.
type GradebookPort interface {
	UpsertGrade(ctx context.Context, gradeItemID, userID uuid.UUID, score, maxScore float64, feedback string) error
}

// Dependencies groups all external collaborators needed by AdaptiveService.
type Dependencies struct {
	DB           *pgxpool.Pool
	QuestionBank QuestionBankPort
	Gradebook    GradebookPort
	Logger       *zap.Logger
}

// ─────────────────────────────────────────────────────────────────────────────
// Service
// ─────────────────────────────────────────────────────────────────────────────

// AdaptiveService implements the AALE business logic.
type AdaptiveService struct {
	deps        Dependencies
	sessionRepo *repository.SessionRepository
	profileRepo *repository.ProfileRepository
	eapCfg      engine.EAPConfig
	stopCfg     engine.StoppingConfig
}

// NewAdaptiveService wires up the service.
func NewAdaptiveService(deps Dependencies) *AdaptiveService {
	return &AdaptiveService{
		deps:        deps,
		sessionRepo: repository.NewSessionRepository(deps.DB),
		profileRepo: repository.NewProfileRepository(deps.DB),
		eapCfg:      engine.DefaultEAPConfig(),
		stopCfg:     engine.DefaultStoppingConfig(),
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// Session lifecycle
// ─────────────────────────────────────────────────────────────────────────────

// GetOrCreateSession returns the active (in-progress) session for a
// student/activity pair, or starts a new one if none exists.
func (s *AdaptiveService) GetOrCreateSession(ctx context.Context, activityID, userID string) (*models.AdaptiveSession, error) {
	aID, err := uuid.Parse(activityID)
	if err != nil {
		return nil, fmt.Errorf("aale: invalid activity_id %q: %w", activityID, err)
	}
	uID, err := uuid.Parse(userID)
	if err != nil {
		return nil, fmt.Errorf("aale: invalid user_id %q: %w", userID, err)
	}

	// Reuse existing in-progress session.
	existing, err := s.sessionRepo.GetActiveByActivityAndUser(ctx, aID, uID)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		return existing, nil
	}

	// Seed initial theta from the student's ability profile.
	profile, err := s.profileRepo.GetOrCreate(ctx, uID, nil)
	if err != nil {
		return nil, err
	}

	session, err := s.sessionRepo.Create(ctx, models.CreateSessionInput{
		ActivityID:       aID,
		UserID:           uID,
		MaxItems:         s.stopCfg.MaxItems,
		MinItems:         s.stopCfg.MinItems,
		TargetSE:         s.stopCfg.TargetSE,
		TimeLimitSeconds: s.stopCfg.TimeLimitSeconds,
		InitialTheta:     profile.Theta,
	})
	if err != nil {
		return nil, err
	}

	s.deps.Logger.Info("aale: new adaptive session started",
		zap.String("session_id", session.ID.String()),
		zap.String("user_id", userID),
		zap.Float64("initial_theta", profile.Theta),
	)
	return session, nil
}

// NextItem selects the next question for the student.
//
// It fetches the available item pool, marks already-administered items as
// used, and runs the CAT MFI selector.  Returns a NextItemPayload ready to
// send to the browser.
func (s *AdaptiveService) NextItem(ctx context.Context, sessionID string) (*models.NextItemPayload, error) {
	sID, err := uuid.Parse(sessionID)
	if err != nil {
		return nil, fmt.Errorf("aale NextItem: invalid session_id: %w", err)
	}
	session, err := s.sessionRepo.GetByID(ctx, sID)
	if err != nil || session == nil {
		return nil, fmt.Errorf("aale NextItem: session not found: %w", err)
	}
	if session.Completed {
		return &models.NextItemPayload{
			SessionID: sessionID,
			Completed: true,
			StopReason: string(session.StopReason),
		}, nil
	}

	// Check stopping criteria before selecting the next item.
	usedIDs, err := s.sessionRepo.GetAdministeredQuestionIDs(ctx, sID)
	if err != nil {
		return nil, err
	}
	candidates, err := s.deps.QuestionBank.GetCandidatesByActivity(ctx, session.ActivityID)
	if err != nil {
		return nil, err
	}

	pool := s.buildPool(candidates, usedIDs)
	poolEmpty := true
	for _, c := range pool {
		if !c.Used {
			poolEmpty = false
			break
		}
	}

	state := engine.SessionState{
		ItemsAnswered:   session.ItemsAnswered,
		AccumulatedInfo: session.AccumulatedInfo,
		StartedAt:       session.StartedAt,
		PoolEmpty:       poolEmpty,
	}

	if engine.ShouldStop(s.stopCfg, state) {
		reason := engine.Evaluate(s.stopCfg, state)
		if err := s.finalizeSession(ctx, session, reason); err != nil {
			return nil, err
		}
		return &models.NextItemPayload{
			SessionID: sessionID,
			Completed: true,
			StopReason: string(reason),
			ThetaEstimate:   session.CurrentTheta,
			ProgressPercent: 100,
		}, nil
	}

	chosen, idx := engine.SelectNextItem(session.CurrentTheta, pool)
	if idx < 0 {
		reason := engine.StopReasonPoolExhausted
		if err := s.finalizeSession(ctx, session, reason); err != nil {
			return nil, err
		}
		return &models.NextItemPayload{
			SessionID:  sessionID,
			Completed:  true,
			StopReason: string(reason),
		}, nil
	}

	progress := engine.ProgressPercent(s.stopCfg, state)

	return &models.NextItemPayload{
		SessionID:       sessionID,
		QuestionID:      chosen.ID,
		Position:        session.ItemsAnswered + 1,
		ThetaEstimate:   session.CurrentTheta,
		ProgressPercent: progress,
		ItemsAnswered:   session.ItemsAnswered,
		MaxItems:        session.MaxItems,
		Completed:       false,
	}, nil
}

// RecordResponse saves a student's answer, updates the ability estimate,
// and advances the CAT state.
func (s *AdaptiveService) RecordResponse(ctx context.Context, sessionID, questionID string, response any) error {
	sID, err := uuid.Parse(sessionID)
	if err != nil {
		return fmt.Errorf("aale RecordResponse: %w", err)
	}
	qID, err := uuid.Parse(questionID)
	if err != nil {
		return fmt.Errorf("aale RecordResponse: %w", err)
	}

	session, err := s.sessionRepo.GetByID(ctx, sID)
	if err != nil || session == nil {
		return fmt.Errorf("aale RecordResponse: session not found")
	}
	if session.Completed {
		return fmt.Errorf("aale RecordResponse: session already completed")
	}

	// Determine if the response is correct and compute the score.
	isCorrect, score, maxScore, responseText, selectedOpts, err :=
		s.evaluateResponse(ctx, qID, response)
	if err != nil {
		return fmt.Errorf("aale RecordResponse evaluate: %w", err)
	}

	// Look up (or seed) IRT parameters for this question.
	cal, err := s.profileRepo.GetCalibration(ctx, qID)
	if err != nil {
		return err
	}
	params := s.calibrationToParams(cal)

	// Update ability estimate using EAP.
	// Collect all prior responses for the full posterior.
	priorItems, err := s.sessionRepo.ListItemsBySession(ctx, sID)
	if err != nil {
		return err
	}
	responses := make([]engine.Response, 0, len(priorItems)+1)
	for _, item := range priorItems {
		responses = append(responses, engine.Response{
			Params:  engine.ItemParams{A: item.IRTParamA, B: item.IRTParamB, C: item.IRTParamC},
			Correct: item.IsCorrect,
		})
	}
	responses = append(responses, engine.Response{Params: params, Correct: isCorrect})

	thetaBefore := session.CurrentTheta
	seBefore := session.CurrentThetaSE

	newTheta, newSD := engine.EAP(responses, s.eapCfg)
	newInfo := engine.AccumulatedInformation(newTheta, responses)
	infoGain := engine.FisherInformation(newTheta, params)

	// Persist the session item.
	_, err = s.sessionRepo.RecordItem(ctx, models.RecordItemInput{
		SessionID:   sID,
		QuestionID:  qID,
		Position:    session.ItemsAnswered + 1,
		ThetaBefore: thetaBefore,
		ThetaAfter:  newTheta,
		SEBefore:    seBefore,
		SEAfter:     newSD,
		InfoGain:    infoGain,
		IRTParamA:   params.A,
		IRTParamB:   params.B,
		IRTParamC:   params.C,
		ResponseText:    responseText,
		SelectedOptions: selectedOpts,
		IsCorrect:   isCorrect,
		Score:       score,
		MaxScore:    maxScore,
	})
	if err != nil {
		return fmt.Errorf("aale RecordResponse RecordItem: %w", err)
	}

	// Update running session state.
	newCorrect := session.CorrectAnswers
	if isCorrect {
		newCorrect++
	}
	if err := s.sessionRepo.UpdateTheta(ctx, sID,
		newTheta, newSD, newInfo,
		session.ItemsAnswered+1, newCorrect,
	); err != nil {
		return err
	}

	// Recalibrate the item in the background (non-blocking).
	go s.recalibrateItem(qID, params, isCorrect)

	// Check stopping criteria after recording.
	session.CurrentTheta = newTheta
	session.CurrentThetaSE = newSD
	session.AccumulatedInfo = newInfo
	session.ItemsAnswered++
	session.CorrectAnswers = newCorrect

	state := engine.SessionState{
		ItemsAnswered:   session.ItemsAnswered,
		AccumulatedInfo: session.AccumulatedInfo,
		StartedAt:       session.StartedAt,
	}
	if engine.ShouldStop(s.stopCfg, state) {
		reason := engine.Evaluate(s.stopCfg, state)
		return s.finalizeSession(ctx, session, reason)
	}

	return nil
}

// GradeSession returns the GradeResult for a completed (or in-progress) session.
func (s *AdaptiveService) GradeSession(ctx context.Context, sessionID string) (*plugins.GradeResult, error) {
	sID, err := uuid.Parse(sessionID)
	if err != nil {
		return nil, fmt.Errorf("aale GradeSession: %w", err)
	}
	session, err := s.sessionRepo.GetByID(ctx, sID)
	if err != nil || session == nil {
		return nil, fmt.Errorf("aale GradeSession: session not found")
	}

	score := session.FinalScore
	maxScore := session.MaxScore
	if maxScore == 0 {
		maxScore = 100
	}

	// Express θ as a 0-100 score: map [-4,+4] → [0,100].
	if !session.Completed {
		score = thetaToScore(session.CurrentTheta)
		maxScore = 100
	}

	profile := &models.StudentAbilityProfile{Theta: session.CurrentTheta}

	return &plugins.GradeResult{
		Score:    math.Round(score*10) / 10,
		MaxScore: maxScore,
		Passed:   session.CurrentTheta >= 0,
		Feedback: fmt.Sprintf(
			"Adaptive assessment complete. Ability estimate: θ=%.2f (%s). "+
				"Items answered: %d. Standard error: %.3f.",
			session.CurrentTheta,
			profile.DescriptiveLevel(),
			session.ItemsAnswered,
			session.CurrentThetaSE,
		),
		Extra: map[string]any{
			"theta":          session.CurrentTheta,
			"theta_se":       session.CurrentThetaSE,
			"items_answered": session.ItemsAnswered,
			"stop_reason":    string(session.StopReason),
			"ability_level":  profile.DescriptiveLevel(),
		},
	}, nil
}

// ─────────────────────────────────────────────────────────────────────────────
// Event handlers
// ─────────────────────────────────────────────────────────────────────────────

// OnQuizGraded updates the student's ability profile when any quiz is graded.
// It uses the quiz percentage score as a proxy for θ.
func (s *AdaptiveService) OnQuizGraded(ctx context.Context, payload map[string]any) error {
	userIDStr, _ := payload["user_id"].(string)
	courseIDStr, _ := payload["course_id"].(string)
	percentage, _ := payload["percentage"].(float64)

	if userIDStr == "" {
		return nil
	}
	uID, err := uuid.Parse(userIDStr)
	if err != nil {
		return nil
	}
	var cID *uuid.UUID
	if courseIDStr != "" {
		parsed, err := uuid.Parse(courseIDStr)
		if err == nil {
			cID = &parsed
		}
	}

	// Map quiz percentage [0,100] → θ estimate [-3,+3].
	// This is a rough proxy until a full CAT session is completed.
	thetaProxy := scoreToTheta(percentage)

	profile, err := s.profileRepo.GetOrCreate(ctx, uID, cID)
	if err != nil {
		return err
	}

	// Bayesian update: blend existing estimate with new proxy.
	alpha := 0.3 // learning rate
	newTheta := profile.Theta + alpha*(thetaProxy-profile.Theta)

	_, err = s.profileRepo.Upsert(ctx, models.UpdateProfileInput{
		UserID:        uID,
		CourseID:      cID,
		Theta:         engine.ClampTheta(newTheta),
		ThetaSE:       profile.ThetaSE,
		ItemsAnswered: 0,
		Correct:       0,
	})
	return err
}

// OnCourseEnrolled seeds a default ability profile for a new enrolment.
func (s *AdaptiveService) OnCourseEnrolled(ctx context.Context, payload map[string]any) error {
	userIDStr, _ := payload["user_id"].(string)
	courseIDStr, _ := payload["course_id"].(string)
	if userIDStr == "" || courseIDStr == "" {
		return nil
	}
	uID, err := uuid.Parse(userIDStr)
	if err != nil {
		return nil
	}
	cID, err := uuid.Parse(courseIDStr)
	if err != nil {
		return nil
	}
	_, err = s.profileRepo.GetOrCreate(ctx, uID, &cID)
	return err
}

// ─────────────────────────────────────────────────────────────────────────────
// Internal helpers
// ─────────────────────────────────────────────────────────────────────────────

func (s *AdaptiveService) finalizeSession(ctx context.Context, session *models.AdaptiveSession, reason engine.StopReason) error {
	score := thetaToScore(session.CurrentTheta)
	maxScore := 100.0
	if err := s.sessionRepo.Complete(ctx, session.ID, reason, score, maxScore); err != nil {
		return err
	}

	// Update student ability profile.
	_, err := s.profileRepo.Upsert(ctx, models.UpdateProfileInput{
		UserID:        session.UserID,
		CourseID:      session.CourseID,
		Theta:         session.CurrentTheta,
		ThetaSE:       session.CurrentThetaSE,
		ItemsAnswered: session.ItemsAnswered,
		Correct:       session.CorrectAnswers,
		SessionID:     session.ID,
	})
	if err != nil {
		s.deps.Logger.Warn("aale: failed to update ability profile", zap.Error(err))
	}

	s.deps.Logger.Info("aale: session completed",
		zap.String("session_id", session.ID.String()),
		zap.String("stop_reason", string(reason)),
		zap.Float64("final_theta", session.CurrentTheta),
		zap.Int("items_answered", session.ItemsAnswered),
	)
	return nil
}

// buildPool converts QuestionCandidates into engine.Candidates, marking those
// already administered as used.
func (s *AdaptiveService) buildPool(candidates []QuestionCandidate, usedIDs map[uuid.UUID]bool) []engine.Candidate {
	pool := make([]engine.Candidate, 0, len(candidates))
	for _, c := range candidates {
		params := engine.DefaultItemParamsForDifficulty(c.Difficulty)
		// Try to load calibrated params (best effort; fall back to defaults).
		if cal, err := s.profileRepo.GetCalibration(context.Background(), c.ID); err == nil && cal != nil {
			params = engine.ItemParams{A: cal.ParamA, B: cal.ParamB, C: cal.ParamC}
		}
		pool = append(pool, engine.Candidate{
			ID:     c.ID.String(),
			Params: params,
			Used:   usedIDs[c.ID],
		})
	}
	return pool
}

// calibrationToParams converts a stored ItemCalibration to engine.ItemParams.
// Falls back to medium-difficulty defaults if calibration is nil.
func (s *AdaptiveService) calibrationToParams(cal *models.ItemCalibration) engine.ItemParams {
	if cal == nil {
		return engine.DefaultItemParams()
	}
	return engine.ItemParams{A: cal.ParamA, B: cal.ParamB, C: cal.ParamC}
}

// evaluateResponse determines correctness based on question type.
// Currently supports MCQ (selected options) and text-based questions.
func (s *AdaptiveService) evaluateResponse(
	ctx context.Context,
	questionID uuid.UUID,
	response any,
) (isCorrect bool, score, maxScore float64, responseText string, selectedOpts []string, err error) {
	maxScore = 1.0

	switch r := response.(type) {
	case map[string]any:
		// MCQ: check selected_options
		if opts, ok := r["selected_options"].([]any); ok {
			for _, o := range opts {
				if s, ok := o.(string); ok {
					selectedOpts = append(selectedOpts, s)
				}
			}
		}
		if txt, ok := r["text"].(string); ok {
			responseText = txt
		}
		// Boolean flag from client-side grading (quiz plugin passes is_correct).
		if ic, ok := r["is_correct"].(bool); ok {
			isCorrect = ic
		}
		if sc, ok := r["score"].(float64); ok {
			score = sc
		} else {
			score = 0
			if isCorrect {
				score = maxScore
			}
		}
	case bool:
		isCorrect = r
		if isCorrect {
			score = maxScore
		}
	default:
		// Unknown response type; mark as incorrect.
		score = 0
		isCorrect = false
	}

	return
}

// recalibrateItem updates item parameters based on a new response observation.
func (s *AdaptiveService) recalibrateItem(questionID uuid.UUID, oldParams engine.ItemParams, isCorrect bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	cal, err := s.profileRepo.GetCalibration(ctx, questionID)
	nTotal, nCorrect := 1, 0
	if isCorrect {
		nCorrect = 1
	}
	if err == nil && cal != nil {
		nTotal = cal.NTotal + 1
		if isCorrect {
			nCorrect = cal.NCorrect + 1
		} else {
			nCorrect = cal.NCorrect
		}
	}

	newB := engine.CalibrateB(nTotal, nCorrect, oldParams.C)

	_, _ = s.profileRepo.UpsertCalibration(ctx, models.UpsertCalibrationInput{
		QuestionID: questionID,
		ParamA:     oldParams.A,
		ParamB:     newB,
		ParamC:     oldParams.C,
		NTotal:     nTotal,
		NCorrect:   nCorrect,
		IsSeeded:   false,
	})
}

// thetaToScore maps θ ∈ [-4,+4] to a 0-100 score for gradebook compatibility.
func thetaToScore(theta float64) float64 {
	return (theta + 4.0) / 8.0 * 100
}

// scoreToTheta maps a 0-100 percentage to a θ estimate on [-3,+3].
func scoreToTheta(pct float64) float64 {
	return (pct/100.0)*6.0 - 3.0
}
