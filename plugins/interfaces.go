// Package plugins defines the core plugin interfaces for iAssist LMS.
// Every extensible component — activities, block widgets, question types —
// implements one of these interfaces and self-registers with the registry.
package plugins

import (
	"context"
	"net/http"
)

// PluginType classifies what kind of plugin this is.
type PluginType string

const (
	PluginTypeActivity     PluginType = "activity"
	PluginTypeBlock        PluginType = "block"
	PluginTypeQuestionType PluginType = "question_type"
	PluginTypeGrader       PluginType = "grader"
)

// Metadata describes a plugin's identity and capabilities.
type Metadata struct {
	Name        string     // unique machine name, e.g. "quiz", "coding_lab"
	DisplayName string     // human-readable, e.g. "Quiz"
	Description string
	Version     string
	Author      string
	Type        PluginType
	Icon        string // icon class or SVG name for UI
}

// Plugin is the base interface every plugin must implement.
type Plugin interface {
	Meta() Metadata
}

// ─────────────────────────────────────────────────────────────────────────────
// Activity Plugin Interface
// ─────────────────────────────────────────────────────────────────────────────

// SubmissionContext holds data passed to HandleSubmission.
type SubmissionContext struct {
	ActivityID string
	UserID     string
	Payload    map[string]any // request body, decoded
}

// GradeResult is returned by an activity plugin's Grade method.
type GradeResult struct {
	Score    float64
	MaxScore float64
	Feedback string
	Passed   bool
	Extra    map[string]any // plugin-specific data
}

// ActivityPlugin must be implemented by all activity-type plugins (Quiz, Assignment, etc.).
type ActivityPlugin interface {
	Plugin

	// Render returns the HTML fragment for displaying this activity to students.
	Render(ctx context.Context, activityID string, userID string) (string, error)

	// RenderEditor returns the HTML fragment for creating/editing this activity (instructors).
	RenderEditor(ctx context.Context, activityID string) (string, error)

	// HandleSubmission processes a student's submission and returns the attempt ID.
	HandleSubmission(ctx context.Context, sub SubmissionContext) (attemptID string, err error)

	// Grade scores a submission attempt (may be called asynchronously for manual grading).
	Grade(ctx context.Context, attemptID string) (*GradeResult, error)

	// Routes registers additional HTTP routes specific to this plugin under /plugins/{name}/
	Routes() http.Handler
}

// ─────────────────────────────────────────────────────────────────────────────
// Block Plugin Interface
// ─────────────────────────────────────────────────────────────────────────────

// BlockContext provides context to a block renderer.
type BlockContext struct {
	CourseID string
	UserID   string
	PagePath string
}

// BlockPlugin renders sidebar or dashboard widgets.
type BlockPlugin interface {
	Plugin

	// Render returns the HTML for the block widget.
	Render(ctx context.Context, bctx BlockContext) (string, error)
}

// ─────────────────────────────────────────────────────────────────────────────
// Question Type Plugin Interface
// ─────────────────────────────────────────────────────────────────────────────

// QuestionTypePlugin handles rendering and grading of a specific question type.
type QuestionTypePlugin interface {
	Plugin

	// RenderQuestion returns HTML for displaying a question to a student.
	RenderQuestion(ctx context.Context, questionID string) (string, error)

	// RenderEditor returns HTML for creating/editing a question (instructor).
	RenderEditor(ctx context.Context, questionID string) (string, error)

	// Grade evaluates a student's response and returns a score.
	Grade(ctx context.Context, questionID string, response map[string]any) (*GradeResult, error)
}

// ─────────────────────────────────────────────────────────────────────────────
// Event System
// ─────────────────────────────────────────────────────────────────────────────

// EventType is the name of a system event.
type EventType string

const (
	EventCourseCreated    EventType = "course.created"
	EventCourseEnrolled   EventType = "course.enrolled"
	EventQuizSubmitted    EventType = "quiz.submitted"
	EventQuizGraded       EventType = "quiz.graded"
	EventAssignmentGraded EventType = "assignment.graded"
	EventUserRegistered   EventType = "user.registered"
)

// Event carries event data published to subscribers.
type Event struct {
	Type    EventType
	Payload map[string]any
}

// EventSubscriber is implemented by plugins that want to react to system events.
type EventSubscriber interface {
	SubscribedEvents() []EventType
	OnEvent(ctx context.Context, event Event) error
}
