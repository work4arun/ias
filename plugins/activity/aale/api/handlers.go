// Package api exposes the AALE plugin's HTTP endpoints.
//
// All routes are mounted under /plugins/aale/ by the plugin registry.
//
// Endpoints
// ─────────
//
//	GET  /plugins/aale/session          → get or create session for current user + activity
//	GET  /plugins/aale/next             → get next question (HTMX fragment or JSON)
//	POST /plugins/aale/respond          → submit a question response
//	GET  /plugins/aale/session/summary  → completed session summary
//	GET  /plugins/aale/profile          → student ability profile
//	GET  /plugins/aale/diagnostics      → item pool diagnostics (instructor only)
//	GET  /plugins/aale/calibrations     → list item calibrations (instructor only)
package api

import (
	"encoding/json"
	"net/http"

	"github.com/iassist/lms/plugins/activity/aale/service"
)

// Handler holds the HTTP handler dependencies.
type Handler struct {
	svc *service.AdaptiveService
}

// NewHandler creates a Handler.
func NewHandler(svc *service.AdaptiveService) *Handler {
	return &Handler{svc: svc}
}

// ─────────────────────────────────────────────────────────────────────────────
// Session
// ─────────────────────────────────────────────────────────────────────────────

// GetOrCreateSession returns the active session or starts a new one.
//
// Query params: activity_id, user_id
func (h *Handler) GetOrCreateSession(w http.ResponseWriter, r *http.Request) {
	activityID := r.URL.Query().Get("activity_id")
	userID := r.URL.Query().Get("user_id")
	if activityID == "" || userID == "" {
		writeError(w, http.StatusBadRequest, "activity_id and user_id are required")
		return
	}

	session, err := h.svc.GetOrCreateSession(r.Context(), activityID, userID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, session)
}

// ─────────────────────────────────────────────────────────────────────────────
// CAT navigation
// ─────────────────────────────────────────────────────────────────────────────

// NextItem selects and returns the next question for an adaptive session.
//
// Query params: session_id
//
// The response is JSON (NextItemPayload).  When using HTMX, the client can
// use hx-get on this endpoint and have the returned question_id trigger a
// secondary fetch to the question renderer.
func (h *Handler) NextItem(w http.ResponseWriter, r *http.Request) {
	sessionID := r.URL.Query().Get("session_id")
	if sessionID == "" {
		writeError(w, http.StatusBadRequest, "session_id is required")
		return
	}

	payload, err := h.svc.NextItem(r.Context(), sessionID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, payload)
}

// ─────────────────────────────────────────────────────────────────────────────
// Response submission
// ─────────────────────────────────────────────────────────────────────────────

// SubmitResponse records a student's answer and advances the CAT state.
//
// Body (JSON):
//
//	{
//	  "session_id":   "uuid",
//	  "question_id":  "uuid",
//	  "response": {
//	    "selected_options": ["opt-uuid-1"],   // for MCQ
//	    "text": "...",                         // for short answer
//	    "is_correct": true,                   // client-evaluated (quiz plugin)
//	    "score": 1.0
//	  }
//	}
func (h *Handler) SubmitResponse(w http.ResponseWriter, r *http.Request) {
	var body struct {
		SessionID  string         `json:"session_id"`
		QuestionID string         `json:"question_id"`
		Response   map[string]any `json:"response"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body: "+err.Error())
		return
	}
	if body.SessionID == "" || body.QuestionID == "" {
		writeError(w, http.StatusBadRequest, "session_id and question_id are required")
		return
	}

	if err := h.svc.RecordResponse(r.Context(), body.SessionID, body.QuestionID, body.Response); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	// After recording, return the next item payload so the browser can
	// immediately request the next question without a round trip.
	next, err := h.svc.NextItem(r.Context(), body.SessionID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, next)
}

// ─────────────────────────────────────────────────────────────────────────────
// Session summary
// ─────────────────────────────────────────────────────────────────────────────

// SessionSummary returns the full result of a completed session.
//
// Query params: session_id
func (h *Handler) SessionSummary(w http.ResponseWriter, r *http.Request) {
	sessionID := r.URL.Query().Get("session_id")
	if sessionID == "" {
		writeError(w, http.StatusBadRequest, "session_id is required")
		return
	}
	result, err := h.svc.GradeSession(r.Context(), sessionID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// ─────────────────────────────────────────────────────────────────────────────
// Utility helpers
// ─────────────────────────────────────────────────────────────────────────────

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
