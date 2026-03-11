package api

import (
	"net/http"

	"github.com/iassist/lms/plugins/activity/aale/service"
)

// NewRouter builds and returns the AALE HTTP router.
// It is mounted at /plugins/aale/ by the plugin registry.
func NewRouter(svc *service.AdaptiveService) http.Handler {
	h := NewHandler(svc)
	mux := http.NewServeMux()

	// ── Student endpoints ──────────────────────────────────────────────────────
	// GET  /session          → get or create adaptive session
	mux.HandleFunc("GET /session", h.GetOrCreateSession)

	// GET  /next             → select the next CAT item
	mux.HandleFunc("GET /next", h.NextItem)

	// POST /respond          → submit a question response and get the next item
	mux.HandleFunc("POST /respond", h.SubmitResponse)

	// GET  /session/summary  → completed session summary + grade result
	mux.HandleFunc("GET /session/summary", h.SessionSummary)

	return mux
}
