// Package aale implements the Adaptive Assessment & Learning Engine plugin
// for iAssist LMS.
//
// AALE wraps an ordinary quiz activity with a Computerized Adaptive Testing
// (CAT) layer.  Instead of presenting every question in a fixed order, it
// selects the *next best* question in real time using Item Response Theory
// (IRT) — maximising measurement precision while minimising the number of
// questions a student must answer.
//
// Integration surface:
//   - ActivityPlugin  → registered as "aale" in the plugin registry
//   - EventSubscriber → reacts to quiz.graded to keep ability profiles fresh
//   - BlockPlugin     → sidebar widget showing the student's current θ estimate
//
// Folder layout:
//
//	plugins/activity/aale/
//	├── plugin.go          ← you are here
//	├── engine/
//	│   ├── irt.go         ← 3-PL Item Response Theory maths
//	│   ├── cat.go         ← CAT question-selection algorithm
//	│   ├── ability.go     ← EAP / MLE θ estimation
//	│   └── stopping.go    ← stopping-criteria evaluators
//	├── models/
//	│   ├── profile.go     ← StudentAbilityProfile entity
//	│   ├── session.go     ← AdaptiveSession entity
//	│   └── item_params.go ← IRT item-parameter entity
//	├── repository/
//	│   ├── profile_repo.go
//	│   └── session_repo.go
//	├── service/
//	│   ├── adaptive_service.go
//	│   └── selector.go
//	├── api/
//	│   ├── handlers.go
//	│   └── routes.go
//	├── block/
//	│   └── aale_block.go
//	├── templates/
//	│   └── aale_quiz.html
//	└── migrations/
//	    └── 0001_aale_tables.sql
package aale

import (
	"bytes"
	"context"
	"fmt"
	"html/template"
	"net/http"
	"path/filepath"
	"runtime"

	"github.com/iassist/lms/plugins"
	"github.com/iassist/lms/plugins/activity/aale/api"
	"github.com/iassist/lms/plugins/activity/aale/service"
)

// ─────────────────────────────────────────────────────────────────────────────
// Plugin struct
// ─────────────────────────────────────────────────────────────────────────────

// Plugin is the top-level AALE ActivityPlugin.
// It holds shared dependencies injected at startup and delegates all heavy
// lifting to the service and api sub-packages.
type Plugin struct {
	svc       *service.AdaptiveService
	apiRoutes http.Handler
	tmplDir   string
}

// Compile-time interface assertions.
var (
	_ plugins.ActivityPlugin  = (*Plugin)(nil)
	_ plugins.EventSubscriber = (*Plugin)(nil)
)

// ─────────────────────────────────────────────────────────────────────────────
// Constructor
// ─────────────────────────────────────────────────────────────────────────────

// New creates a new AALE plugin.
//
// deps is passed through to the adaptive service; it must satisfy
// service.Dependencies (defined in service/adaptive_service.go).
func New(deps service.Dependencies) *Plugin {
	svc := service.NewAdaptiveService(deps)

	// Derive template directory relative to this source file so that the plugin
	// is relocatable even when the binary is run from a different CWD.
	_, thisFile, _, _ := runtime.Caller(0)
	tmplDir := filepath.Join(filepath.Dir(thisFile), "templates")

	p := &Plugin{
		svc:     svc,
		tmplDir: tmplDir,
	}
	p.apiRoutes = api.NewRouter(svc)
	return p
}

// ─────────────────────────────────────────────────────────────────────────────
// plugins.Plugin
// ─────────────────────────────────────────────────────────────────────────────

func (p *Plugin) Meta() plugins.Metadata {
	return plugins.Metadata{
		Name:        "aale",
		DisplayName: "Adaptive Assessment & Learning Engine",
		Description: "CAT-powered adaptive quiz that selects questions using IRT to precisely estimate student ability (θ) with the fewest items.",
		Version:     "1.0.0",
		Author:      "iAssist Core",
		Type:        plugins.PluginTypeActivity,
		Icon:        "icon-adaptive",
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// plugins.ActivityPlugin
// ─────────────────────────────────────────────────────────────────────────────

// Render returns the HTMX-compatible HTML fragment for the student-facing
// adaptive quiz interface.
func (p *Plugin) Render(ctx context.Context, activityID, userID string) (string, error) {
	session, err := p.svc.GetOrCreateSession(ctx, activityID, userID)
	if err != nil {
		return "", fmt.Errorf("aale render: %w", err)
	}

	data := map[string]any{
		"ActivityID":   activityID,
		"UserID":       userID,
		"SessionID":    session.ID,
		"Theta":        session.CurrentTheta,
		"ItemsAnswered": session.ItemsAnswered,
		"MaxItems":     session.MaxItems,
		"Completed":    session.Completed,
	}

	return p.renderTemplate("aale_quiz.html", data)
}

// RenderEditor returns the instructor configuration form for an AALE activity.
func (p *Plugin) RenderEditor(ctx context.Context, activityID string) (string, error) {
	data := map[string]any{
		"ActivityID": activityID,
	}
	return p.renderTemplate("aale_editor.html", data)
}

// HandleSubmission processes a single question response within an adaptive
// session.  The payload must contain:
//
//	{ "session_id": "...", "question_id": "...", "response": {...} }
//
// It returns the adaptive session ID as the attemptID so that Grade() can
// look it up later.
func (p *Plugin) HandleSubmission(ctx context.Context, sub plugins.SubmissionContext) (string, error) {
	sessionID, ok := sub.Payload["session_id"].(string)
	if !ok || sessionID == "" {
		return "", fmt.Errorf("aale: missing session_id in submission payload")
	}
	questionID, ok := sub.Payload["question_id"].(string)
	if !ok || questionID == "" {
		return "", fmt.Errorf("aale: missing question_id in submission payload")
	}

	response := sub.Payload["response"]

	if err := p.svc.RecordResponse(ctx, sessionID, questionID, response); err != nil {
		return "", fmt.Errorf("aale handle submission: %w", err)
	}

	return sessionID, nil
}

// Grade returns the final ability estimate and score for a completed adaptive
// session.  If the session is still in progress it returns a partial result
// with Pending = true.
func (p *Plugin) Grade(ctx context.Context, attemptID string) (*plugins.GradeResult, error) {
	result, err := p.svc.GradeSession(ctx, attemptID)
	if err != nil {
		return nil, fmt.Errorf("aale grade: %w", err)
	}
	return result, nil
}

// Routes mounts the AALE REST API under /plugins/aale/.
func (p *Plugin) Routes() http.Handler {
	return p.apiRoutes
}

// ─────────────────────────────────────────────────────────────────────────────
// plugins.EventSubscriber
// ─────────────────────────────────────────────────────────────────────────────

// SubscribedEvents lists the system events AALE reacts to.
func (p *Plugin) SubscribedEvents() []plugins.EventType {
	return []plugins.EventType{
		plugins.EventQuizGraded,    // update ability profile after any graded quiz
		plugins.EventCourseEnrolled, // seed an initial ability profile for new enrolments
	}
}

// OnEvent handles incoming system events.
func (p *Plugin) OnEvent(ctx context.Context, event plugins.Event) error {
	switch event.Type {
	case plugins.EventQuizGraded:
		return p.svc.OnQuizGraded(ctx, event.Payload)
	case plugins.EventCourseEnrolled:
		return p.svc.OnCourseEnrolled(ctx, event.Payload)
	}
	return nil
}

// ─────────────────────────────────────────────────────────────────────────────
// Internal helpers
// ─────────────────────────────────────────────────────────────────────────────

func (p *Plugin) renderTemplate(name string, data any) (string, error) {
	tmplPath := filepath.Join(p.tmplDir, name)
	tmpl, err := template.ParseFiles(tmplPath)
	if err != nil {
		// Graceful fallback: return a minimal placeholder so the server doesn't crash
		// if templates haven't been compiled into the binary yet.
		return fmt.Sprintf(`<div class="aale-container" data-plugin="aale">AALE: template %s not found</div>`, name), nil
	}
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		return "", fmt.Errorf("aale template %s: %w", name, err)
	}
	return buf.String(), nil
}
