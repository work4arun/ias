// Package activity contains built-in activity plugins for iAssist LMS.
package activity

import (
	"context"
	"fmt"
	"net/http"

	"github.com/iassist/lms/plugins"
)

// QuizPlugin is the built-in quiz activity plugin.
type QuizPlugin struct{}

var _ plugins.ActivityPlugin = (*QuizPlugin)(nil)

func (q *QuizPlugin) Meta() plugins.Metadata {
	return plugins.Metadata{
		Name:        "quiz",
		DisplayName: "Quiz",
		Description: "Timed, auto-graded quiz with MCQ, True/False, and Short Answer questions.",
		Version:     "1.0.0",
		Author:      "iAssist Core",
		Type:        plugins.PluginTypeActivity,
		Icon:        "icon-quiz",
	}
}

func (q *QuizPlugin) Render(ctx context.Context, activityID, userID string) (string, error) {
	// In a full implementation this would query the quiz from the DB and render it.
	// Phase 1 returns a placeholder HTML fragment consumed by HTMX.
	return fmt.Sprintf(`
		<div class="quiz-container" id="quiz-%s">
			<div class="quiz-loading">Loading quiz...</div>
		</div>`, activityID), nil
}

func (q *QuizPlugin) RenderEditor(ctx context.Context, activityID string) (string, error) {
	return fmt.Sprintf(`
		<div class="quiz-editor" id="quiz-editor-%s">
			<p>Quiz editor for activity %s</p>
		</div>`, activityID, activityID), nil
}

func (q *QuizPlugin) HandleSubmission(ctx context.Context, sub plugins.SubmissionContext) (string, error) {
	// Phase 1 stub — Phase 5 will implement full attempt recording.
	return fmt.Sprintf("attempt-%s-%s", sub.ActivityID, sub.UserID), nil
}

func (q *QuizPlugin) Grade(ctx context.Context, attemptID string) (*plugins.GradeResult, error) {
	// Phase 1 stub
	return &plugins.GradeResult{
		Score:    0,
		MaxScore: 100,
		Feedback: "Grading in progress",
	}, nil
}

func (q *QuizPlugin) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/attempt", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"message":"quiz attempt endpoint"}`)
	})
	return mux
}

// ─────────────────────────────────────────────────────────────────────────────

// AssignmentPlugin is the built-in assignment activity plugin.
type AssignmentPlugin struct{}

var _ plugins.ActivityPlugin = (*AssignmentPlugin)(nil)

func (a *AssignmentPlugin) Meta() plugins.Metadata {
	return plugins.Metadata{
		Name:        "assignment",
		DisplayName: "Assignment",
		Description: "File upload or text-based assignment with manual or rubric grading.",
		Version:     "1.0.0",
		Author:      "iAssist Core",
		Type:        plugins.PluginTypeActivity,
		Icon:        "icon-assignment",
	}
}

func (a *AssignmentPlugin) Render(ctx context.Context, activityID, userID string) (string, error) {
	return fmt.Sprintf(`<div class="assignment-container" id="assignment-%s"></div>`, activityID), nil
}

func (a *AssignmentPlugin) RenderEditor(ctx context.Context, activityID string) (string, error) {
	return fmt.Sprintf(`<div class="assignment-editor" id="assignment-editor-%s"></div>`, activityID), nil
}

func (a *AssignmentPlugin) HandleSubmission(ctx context.Context, sub plugins.SubmissionContext) (string, error) {
	return fmt.Sprintf("submission-%s-%s", sub.ActivityID, sub.UserID), nil
}

func (a *AssignmentPlugin) Grade(ctx context.Context, attemptID string) (*plugins.GradeResult, error) {
	return &plugins.GradeResult{Feedback: "Pending instructor review"}, nil
}

func (a *AssignmentPlugin) Routes() http.Handler {
	return http.NewServeMux()
}

// ─────────────────────────────────────────────────────────────────────────────

// CodingLabPlugin is the built-in coding challenge activity plugin.
type CodingLabPlugin struct{}

var _ plugins.ActivityPlugin = (*CodingLabPlugin)(nil)

func (c *CodingLabPlugin) Meta() plugins.Metadata {
	return plugins.Metadata{
		Name:        "coding_lab",
		DisplayName: "Coding Lab",
		Description: "Sandboxed coding assessment supporting Python, Go, Java, and C.",
		Version:     "1.0.0",
		Author:      "iAssist Core",
		Type:        plugins.PluginTypeActivity,
		Icon:        "icon-code",
	}
}

func (c *CodingLabPlugin) Render(ctx context.Context, activityID, userID string) (string, error) {
	return fmt.Sprintf(`<div class="coding-lab" id="coding-lab-%s"></div>`, activityID), nil
}

func (c *CodingLabPlugin) RenderEditor(ctx context.Context, activityID string) (string, error) {
	return fmt.Sprintf(`<div class="coding-lab-editor" id="coding-editor-%s"></div>`, activityID), nil
}

func (c *CodingLabPlugin) HandleSubmission(ctx context.Context, sub plugins.SubmissionContext) (string, error) {
	return fmt.Sprintf("code-attempt-%s-%s", sub.ActivityID, sub.UserID), nil
}

func (c *CodingLabPlugin) Grade(ctx context.Context, attemptID string) (*plugins.GradeResult, error) {
	return &plugins.GradeResult{Feedback: "Running test cases..."}, nil
}

func (c *CodingLabPlugin) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/run", func(w http.ResponseWriter, r *http.Request) {
		// Phase 7 will connect to the sandbox executor
		fmt.Fprint(w, `{"status":"sandbox not yet configured"}`)
	})
	return mux
}
