package quiz

import (
	"context"
	"errors"
	"math/rand"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/iassist/lms/internal/domain/question"
)

// ── Errors ────────────────────────────────────────────────────────────────────

var (
	ErrQuizNotFound      = errors.New("quiz not found")
	ErrAttemptNotFound   = errors.New("attempt not found")
	ErrNoAttemptsLeft    = errors.New("no attempts remaining")
	ErrAttemptInProgress = errors.New("attempt already in progress")
	ErrAttemptNotActive  = errors.New("attempt is not active")
	ErrAttemptExpired    = errors.New("attempt has expired")
	ErrQuizNotPublished  = errors.New("quiz is not published")
	ErrNotAttemptOwner   = errors.New("not the owner of this attempt")
)

// ── Service interface ─────────────────────────────────────────────────────────

type Service interface {
	// Quiz management
	Create(ctx context.Context, in CreateQuizInput) (*Quiz, error)
	Get(ctx context.Context, id uuid.UUID) (*Quiz, error)
	Update(ctx context.Context, id uuid.UUID, in UpdateQuizInput, editorID uuid.UUID) (*Quiz, error)
	Delete(ctx context.Context, id uuid.UUID, editorID uuid.UUID) error
	List(ctx context.Context, f ListQuizzesFilter) (*ListQuizzesResult, error)
	Publish(ctx context.Context, id uuid.UUID, editorID uuid.UUID) (*Quiz, error)

	// Question management within a quiz
	AddQuestion(ctx context.Context, quizID uuid.UUID, in AddQuestionInput, editorID uuid.UUID) (*QuizQuestion, error)
	RemoveQuestion(ctx context.Context, quizID, questionID uuid.UUID, editorID uuid.UUID) error
	ReorderQuestions(ctx context.Context, quizID uuid.UUID, in ReorderQuestionsInput, editorID uuid.UUID) error

	// Student attempt lifecycle
	StartAttempt(ctx context.Context, quizID, userID uuid.UUID) (*QuizAttempt, error)
	SaveResponse(ctx context.Context, in SubmitResponseInput, userID uuid.UUID) (*AttemptResponse, error)
	SubmitAttempt(ctx context.Context, in SubmitAttemptInput) (*GradeResult, error)

	// Results
	GetAttempt(ctx context.Context, id uuid.UUID) (*QuizAttempt, error)
	ListAttempts(ctx context.Context, f ListAttemptsFilter) ([]QuizAttempt, error)
	GetQuizAttemptSummary(ctx context.Context, quizID, userID uuid.UUID) ([]QuizAttempt, error)

	LinkToActivity(ctx context.Context, quizID, courseID, activityID uuid.UUID) error
}

// ── service implementation ────────────────────────────────────────────────────

type service struct {
	repo     Repository
	questionRepo question.Repository
}

func NewService(repo Repository, questionRepo question.Repository) Service {
	return &service{repo: repo, questionRepo: questionRepo}
}

// ── Quiz management ───────────────────────────────────────────────────────────

func (s *service) Create(ctx context.Context, in CreateQuizInput) (*Quiz, error) {
	if in.ShowResults == "" {
		in.ShowResults = ShowImmediate
	}
	return s.repo.CreateQuiz(ctx, in)
}

func (s *service) Get(ctx context.Context, id uuid.UUID) (*Quiz, error) {
	q, err := s.repo.GetQuiz(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrQuizNotFound
	}
	return q, err
}

func (s *service) Update(ctx context.Context, id uuid.UUID, in UpdateQuizInput, editorID uuid.UUID) (*Quiz, error) {
	_, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	return s.repo.UpdateQuiz(ctx, id, in)
}

func (s *service) Delete(ctx context.Context, id uuid.UUID, editorID uuid.UUID) error {
	_, err := s.Get(ctx, id)
	if err != nil {
		return err
	}
	return s.repo.DeleteQuiz(ctx, id)
}

func (s *service) List(ctx context.Context, f ListQuizzesFilter) (*ListQuizzesResult, error) {
	if f.PerPage == 0 { f.PerPage = 20 }
	if f.Page == 0    { f.Page = 1 }
	return s.repo.ListQuizzes(ctx, f)
}

func (s *service) Publish(ctx context.Context, id uuid.UUID, editorID uuid.UUID) (*Quiz, error) {
	published := StatusPublished
	return s.repo.UpdateQuiz(ctx, id, UpdateQuizInput{Status: &published})
}

// ── Questions in quiz ─────────────────────────────────────────────────────────

func (s *service) AddQuestion(ctx context.Context, quizID uuid.UUID, in AddQuestionInput, editorID uuid.UUID) (*QuizQuestion, error) {
	if _, err := s.Get(ctx, quizID); err != nil {
		return nil, err
	}
	// Validate question exists
	if _, err := s.questionRepo.GetQuestion(ctx, in.QuestionID); err != nil {
		return nil, errors.New("question not found")
	}
	return s.repo.AddQuestion(ctx, quizID, in)
}

func (s *service) RemoveQuestion(ctx context.Context, quizID, questionID uuid.UUID, editorID uuid.UUID) error {
	if _, err := s.Get(ctx, quizID); err != nil {
		return err
	}
	return s.repo.RemoveQuestion(ctx, quizID, questionID)
}

func (s *service) ReorderQuestions(ctx context.Context, quizID uuid.UUID, in ReorderQuestionsInput, editorID uuid.UUID) error {
	return s.repo.ReorderQuestions(ctx, quizID, in)
}

// ── Attempt lifecycle ─────────────────────────────────────────────────────────

func (s *service) StartAttempt(ctx context.Context, quizID, userID uuid.UUID) (*QuizAttempt, error) {
	q, err := s.Get(ctx, quizID)
	if err != nil {
		return nil, err
	}
	if q.Status != StatusPublished {
		return nil, ErrQuizNotPublished
	}

	// Check for existing in-progress attempt
	existing, err := s.repo.GetInProgressAttempt(ctx, quizID, userID)
	if err == nil && existing != nil {
		// Resume if not expired
		if existing.ExpiresAt != nil && time.Now().After(*existing.ExpiresAt) {
			_ = s.repo.UpdateAttemptStatus(ctx, existing.ID, AttemptExpired, 0, 0, 0)
		} else {
			return existing, nil
		}
	}

	// Check max attempts
	if q.MaxAttempts > 0 {
		count, err := s.repo.CountAttempts(ctx, quizID, userID)
		if err != nil {
			return nil, err
		}
		if count >= q.MaxAttempts {
			return nil, ErrNoAttemptsLeft
		}
	}

	// Calculate expiry
	var expiresAt *time.Time
	if q.TimeLimitMins > 0 {
		t := time.Now().Add(time.Duration(q.TimeLimitMins) * time.Minute)
		expiresAt = &t
	}

	// Determine attempt number
	count, _ := s.repo.CountAttempts(ctx, quizID, userID)
	return s.repo.CreateAttempt(ctx, quizID, userID, count+1, expiresAt)
}

func (s *service) SaveResponse(ctx context.Context, in SubmitResponseInput, userID uuid.UUID) (*AttemptResponse, error) {
	attempt, err := s.repo.GetAttempt(ctx, in.AttemptID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrAttemptNotFound
	}
	if err != nil {
		return nil, err
	}
	if attempt.UserID != userID {
		return nil, ErrNotAttemptOwner
	}
	if attempt.Status != AttemptInProgress {
		return nil, ErrAttemptNotActive
	}
	if attempt.ExpiresAt != nil && time.Now().After(*attempt.ExpiresAt) {
		_ = s.repo.UpdateAttemptStatus(ctx, attempt.ID, AttemptExpired, 0, 0, 0)
		return nil, ErrAttemptExpired
	}

	return s.repo.UpsertResponse(ctx, AttemptResponse{
		AttemptID:       in.AttemptID,
		QuestionID:      in.QuestionID,
		ResponseText:    in.ResponseText,
		SelectedOptions: in.SelectedOptions,
	})
}

func (s *service) SubmitAttempt(ctx context.Context, in SubmitAttemptInput) (*GradeResult, error) {
	attempt, err := s.repo.GetAttempt(ctx, in.AttemptID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrAttemptNotFound
	}
	if err != nil {
		return nil, err
	}
	if attempt.UserID != in.UserID {
		return nil, ErrNotAttemptOwner
	}
	if attempt.Status != AttemptInProgress {
		return nil, ErrAttemptNotActive
	}

	// Auto-grade responses
	result, err := s.gradeAttempt(ctx, attempt)
	if err != nil {
		return nil, err
	}

	finalStatus := AttemptSubmitted
	if !result.Pending {
		finalStatus = AttemptGraded
	}

	if err := s.repo.UpdateAttemptStatus(ctx, attempt.ID, finalStatus,
		result.Score, result.MaxScore, in.TimeSpent); err != nil {
		return nil, err
	}

	result.AttemptID = attempt.ID
	return result, nil
}

// gradeAttempt auto-grades all responses for a given attempt.
func (s *service) gradeAttempt(ctx context.Context, attempt *QuizAttempt) (*GradeResult, error) {
	quiz, err := s.Get(ctx, attempt.QuizID)
	if err != nil {
		return nil, err
	}

	responses, err := s.repo.GetResponses(ctx, attempt.ID)
	if err != nil {
		return nil, err
	}

	// Build response map
	respByQuestion := map[uuid.UUID]AttemptResponse{}
	for _, r := range responses {
		respByQuestion[r.QuestionID] = r
	}

	var totalScore, maxScore float64
	pending := false

	for _, qq := range quiz.Questions {
		pts := qq.Points
		if pts == 0 {
			pts = qq.MaxScore
		}
		if pts == 0 {
			pts = 1
		}
		maxScore += pts

		resp, answered := respByQuestion[qq.QuestionID]
		if !answered {
			continue
		}

		// Fetch question for grading
		q, err := s.questionRepo.GetQuestion(ctx, qq.QuestionID)
		if err != nil {
			continue
		}

		score, correct, isPending, feedback := gradeResponse(q, resp, pts)
		totalScore += score

		isCorrectBool := correct
		_ = s.repo.UpdateResponseGrade(ctx, resp.ID, isCorrectBool, score, feedback)

		if isPending {
			pending = true
		}
	}

	pct := 0.0
	if maxScore > 0 {
		pct = (totalScore / maxScore) * 100
	}

	passed := false
	if !pending {
		passed = pct >= quiz.PassScore
	}

	return &GradeResult{
		Score:      totalScore,
		MaxScore:   maxScore,
		Percentage: pct,
		Passed:     passed,
		Pending:    pending,
	}, nil
}

// gradeResponse grades a single response and returns (score, isCorrect, isPending, feedback).
func gradeResponse(q *question.Question, resp AttemptResponse, maxPts float64) (float64, bool, bool, string) {
	switch q.QuestionType {
	case question.TypeMCQ:
		// Find the correct option
		for _, opt := range q.Options {
			if opt.IsCorrect {
				for _, selID := range resp.SelectedOptions {
					if selID == opt.ID.String() {
					if opt.Feedback != nil {
						return maxPts, true, false, *opt.Feedback
					}
					return maxPts, true, false, ""
					}
				}
			}
		}
		return 0, false, false, ""

	case question.TypeMultipleAnswer:
		correctIDs := map[string]bool{}
		for _, opt := range q.Options {
			if opt.IsCorrect {
				correctIDs[opt.ID.String()] = true
			}
		}
		selectedSet := map[string]bool{}
		for _, id := range resp.SelectedOptions {
			selectedSet[id] = true
		}
		if len(selectedSet) != len(correctIDs) {
			return 0, false, false, ""
		}
		for id := range correctIDs {
			if !selectedSet[id] {
				return 0, false, false, ""
			}
		}
		return maxPts, true, false, ""

	case question.TypeTrueFalse:
		for _, opt := range q.Options {
			if opt.IsCorrect {
				for _, selID := range resp.SelectedOptions {
					if selID == opt.ID.String() {
						return maxPts, true, false, ""
					}
				}
			}
		}
		return 0, false, false, ""

	case question.TypeShortAnswer:
		// Options hold accepted answers in Body; match any line
		for _, opt := range q.Options {
			for _, accepted := range strings.Split(opt.Body, "\n") {
				if strings.EqualFold(strings.TrimSpace(accepted), strings.TrimSpace(resp.ResponseText)) {
					return maxPts, true, false, ""
				}
			}
		}
		return 0, false, false, ""

	case question.TypeFillBlank:
		// Each option corresponds to one blank; resp.SelectedOptions holds blank answers by index
		allCorrect := true
		for i, opt := range q.Options {
			var studentAns string
			if i < len(resp.SelectedOptions) {
				studentAns = resp.SelectedOptions[i]
			}
			matched := false
			for _, accepted := range strings.Split(opt.Body, "|") {
				if strings.EqualFold(strings.TrimSpace(accepted), strings.TrimSpace(studentAns)) {
					matched = true
					break
				}
			}
			if !matched {
				allCorrect = false
				break
			}
		}
		if allCorrect {
			return maxPts, true, false, ""
		}
		return 0, false, false, ""

	case question.TypeEssay, question.TypeCoding:
		// Manual / execution grading pending
		return 0, false, true, ""

	default:
		return 0, false, false, ""
	}
}

// ── Shuffle helpers ────────────────────────────────────────────────────────────

func shuffleQuestions(qs []QuizQuestion) []QuizQuestion {
	r := rand.New(rand.NewSource(time.Now().UnixNano()))
	out := make([]QuizQuestion, len(qs))
	copy(out, qs)
	r.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
	return out
}

// ── Other queries ─────────────────────────────────────────────────────────────

func (s *service) GetAttempt(ctx context.Context, id uuid.UUID) (*QuizAttempt, error) {
	a, err := s.repo.GetAttempt(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrAttemptNotFound
	}
	return a, err
}

func (s *service) ListAttempts(ctx context.Context, f ListAttemptsFilter) ([]QuizAttempt, error) {
	return s.repo.ListAttempts(ctx, f)
}

func (s *service) GetQuizAttemptSummary(ctx context.Context, quizID, userID uuid.UUID) ([]QuizAttempt, error) {
	return s.repo.ListAttempts(ctx, ListAttemptsFilter{
		QuizID:  &quizID,
		UserID:  &userID,
		PerPage: 20,
	})
}

func (s *service) LinkToActivity(ctx context.Context, quizID, courseID, activityID uuid.UUID) error {
	return s.repo.LinkToActivity(ctx, quizID, courseID, activityID)
}

// keep shuffleQuestions in scope (used conditionally during take)
var _ = shuffleQuestions
