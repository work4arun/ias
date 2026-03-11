package sandbox

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
)

// ── Service interface ─────────────────────────────────────────────────────────

// Service is the business logic layer for the coding sandbox.
type Service interface {
	// RunCode executes code immediately without persisting (playground mode).
	RunCode(ctx context.Context, req RunRequest) (*RunResponse, error)

	// SubmitCode persists the submission and runs it against test cases.
	SubmitCode(ctx context.Context, in CreateSubmissionInput, testCases []TestCase) (*SubmissionDetail, error)

	// GetSubmission retrieves a submission with its execution result and test results.
	GetSubmission(ctx context.Context, id uuid.UUID) (*SubmissionDetail, error)

	// ListSubmissions returns submissions for a user, optionally filtered by question.
	ListSubmissions(ctx context.Context, userID uuid.UUID, questionID *uuid.UUID) ([]*CodeSubmission, error)

	// GetBestSubmission returns the highest-scoring submission for a user+question.
	GetBestSubmission(ctx context.Context, userID, questionID uuid.UUID) (*CodeSubmission, error)

	// SupportedLanguages returns all available languages.
	SupportedLanguages() []LanguageInfo
}

// ── service ───────────────────────────────────────────────────────────────────

type service struct {
	repo     Repository
	executor Executor
}

// NewService creates a new sandbox Service.
func NewService(repo Repository, executor Executor) Service {
	return &service{repo: repo, executor: executor}
}

// RunCode runs code without persisting (pure playground run).
func (s *service) RunCode(ctx context.Context, req RunRequest) (*RunResponse, error) {
	return s.executor.Run(ctx, req)
}

// SubmitCode persists a new submission, runs it against test cases, and grades it.
func (s *service) SubmitCode(ctx context.Context, in CreateSubmissionInput, testCases []TestCase) (*SubmissionDetail, error) {
	// Persist submission with status=pending
	sub, err := s.repo.CreateSubmission(ctx, in)
	if err != nil {
		return nil, err
	}

	// If no test cases provided, just run the code as-is
	if len(testCases) == 0 {
		req := RunRequest{
			Language:   in.Language,
			SourceCode: in.SourceCode,
		}
		resp, err := s.executor.Run(ctx, req)
		if err != nil {
			resp = &RunResponse{Status: StatusInternalError, Stderr: err.Error()}
		}

		execResult, _ := s.repo.CreateExecutionResult(ctx, sub.ID, resp)
		now := time.Now()
		_ = s.repo.UpdateSubmissionStatus(ctx, sub.ID, resp.Status, 0, 0, 0, &now)
		sub.Status = resp.Status
		sub.GradedAt = &now

		return &SubmissionDetail{
			Submission: sub,
			Execution:  execResult,
		}, nil
	}

	// Run against each test case
	testResults, firstResp, passed, total := s.runTestCases(ctx, in, testCases)

	// Persist test case results
	_ = s.repo.CreateTestCaseResults(ctx, sub.ID, testResults)

	// Persist execution result using the first run's output
	var execResult *ExecutionResult
	if firstResp != nil {
		execResult, _ = s.repo.CreateExecutionResult(ctx, sub.ID, firstResp)
	}

	// Determine final status
	finalStatus := StatusAccepted
	if firstResp != nil && (firstResp.Status == StatusCompileError ||
		firstResp.Status == StatusRuntimeError ||
		firstResp.Status == StatusTimeLimitExceeded) {
		finalStatus = firstResp.Status
	} else if passed < total {
		finalStatus = StatusWrongAnswer
	}

	// Score = (passed / total) * maxScore
	var score float64
	if total > 0 && in.MaxScore > 0 {
		score = (float64(passed) / float64(total)) * in.MaxScore
	}

	now := time.Now()
	_ = s.repo.UpdateSubmissionStatus(ctx, sub.ID, finalStatus, score, passed, total, &now)
	sub.Status = finalStatus
	sub.Score = score
	sub.TestsPassed = passed
	sub.TestsTotal = total
	sub.GradedAt = &now

	return &SubmissionDetail{
		Submission:  sub,
		Execution:   execResult,
		TestResults: testResults,
	}, nil
}

// runTestCases runs code against each test case and returns results.
func (s *service) runTestCases(ctx context.Context, in CreateSubmissionInput, testCases []TestCase) ([]TestCaseResult, *RunResponse, int, int) {
	var results []TestCaseResult
	var firstResp *RunResponse
	passed := 0

	for _, tc := range testCases {
		req := RunRequest{
			Language:   in.Language,
			SourceCode: in.SourceCode,
			Stdin:      tc.Input,
		}

		resp, err := s.executor.Run(ctx, req)
		if err != nil {
			resp = &RunResponse{Status: StatusInternalError, Stderr: err.Error()}
		}

		if firstResp == nil {
			firstResp = resp
		}

		// Early exit on compile error — no point running remaining test cases
		if resp.Status == StatusCompileError {
			results = append(results, TestCaseResult{
				TestIndex:      tc.Index,
				Input:          tc.Input,
				ExpectedOutput: tc.ExpectedOutput,
				ActualOutput:   "",
				Passed:         false,
				TimeMs:         resp.TimeMs,
				ErrorMessage:   resp.CompileOutput,
			})
			// Fill remaining with compile-error results
			for i := tc.Index + 1; i < len(testCases); i++ {
				results = append(results, TestCaseResult{
					TestIndex:    testCases[i].Index,
					Input:        testCases[i].Input,
					Passed:       false,
					ErrorMessage: "compile error",
				})
			}
			break
		}

		actualOutput := resp.Stdout
		expectedOutput := tc.ExpectedOutput
		isPassed := normalizeOutput(actualOutput) == normalizeOutput(expectedOutput)
		if isPassed {
			passed++
		}

		errMsg := ""
		if resp.Status == StatusRuntimeError {
			errMsg = resp.Stderr
		} else if resp.Status == StatusTimeLimitExceeded {
			errMsg = "Time limit exceeded"
		}

		results = append(results, TestCaseResult{
			TestIndex:      tc.Index,
			Input:          tc.Input,
			ExpectedOutput: expectedOutput,
			ActualOutput:   actualOutput,
			Passed:         isPassed,
			TimeMs:         resp.TimeMs,
			ErrorMessage:   errMsg,
		})
	}

	return results, firstResp, passed, len(testCases)
}

// normalizeOutput trims whitespace and normalizes line endings for comparison.
func normalizeOutput(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.TrimSpace(s)
	return s
}

// GetSubmission returns full detail for a submission.
func (s *service) GetSubmission(ctx context.Context, id uuid.UUID) (*SubmissionDetail, error) {
	sub, err := s.repo.GetSubmission(ctx, id)
	if err != nil {
		return nil, err
	}

	detail := &SubmissionDetail{Submission: sub}

	execResult, _ := s.repo.GetExecutionResult(ctx, id)
	detail.Execution = execResult

	testResults, _ := s.repo.GetTestCaseResults(ctx, id)
	detail.TestResults = testResults

	return detail, nil
}

// ListSubmissions returns submissions for a user.
func (s *service) ListSubmissions(ctx context.Context, userID uuid.UUID, questionID *uuid.UUID) ([]*CodeSubmission, error) {
	return s.repo.ListSubmissions(ctx, userID, questionID)
}

// GetBestSubmission returns the best submission for a user+question pair.
func (s *service) GetBestSubmission(ctx context.Context, userID, questionID uuid.UUID) (*CodeSubmission, error) {
	return s.repo.GetBestSubmission(ctx, userID, questionID)
}

// SupportedLanguages returns the full language list.
func (s *service) SupportedLanguages() []LanguageInfo {
	return SupportedLanguages
}
