package gradebook

import (
	"github.com/iassist/lms/pkg/render"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/iassist/lms/internal/auth"
	"github.com/iassist/lms/internal/middleware"
	"github.com/iassist/lms/pkg/response"
)

type Handler struct {
	svc  Service
	tmpl render.Template
}

func NewHandler(svc Service, tmpl render.Template) *Handler {
	return &Handler{svc: svc, tmpl: tmpl}
}

// ── Student UI ────────────────────────────────────────────────────────────────

// ShowStudentGradebook — /gradebook?course_id=...
func (h *Handler) ShowStudentGradebook(w http.ResponseWriter, r *http.Request) {
	claims := mustClaims(r)

	courseIDStr := r.URL.Query().Get("course_id")
	if courseIDStr == "" {
		// Show all courses with grades — redirect or render picker
		_ = h.tmpl.ExecuteTemplate(w, "gradebook.html", pageData(claims, "gradebook", "My Gradebook", map[string]any{
			"NoCourse": true,
		}))
		return
	}

	courseID, err := uuid.Parse(courseIDStr)
	if err != nil {
		http.Error(w, "invalid course_id", http.StatusBadRequest)
		return
	}

	gb, err := h.svc.GetStudentGradebook(r.Context(), courseID, claims.UserID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	_ = h.tmpl.ExecuteTemplate(w, "gradebook.html", pageData(claims, "gradebook", "My Gradebook", map[string]any{
		"Gradebook": gb,
	}))
}

// ShowAssignment — student view of one assignment item.
func (h *Handler) ShowAssignment(w http.ResponseWriter, r *http.Request) {
	claims := mustClaims(r)
	itemID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		http.Error(w, "invalid id", http.StatusBadRequest)
		return
	}

	item, err := h.svc.GetGradeItem(r.Context(), itemID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}

	// Get existing submission if any
	sub, _ := h.svc.GetStudentSubmission(r.Context(), itemID, claims.UserID)

	// Get grade if published
	var grade *Grade
	if g, err := h.svc.GradeStudent(r.Context(), UpsertGradeInput{
		GradeItemID: itemID,
		UserID:      claims.UserID,
	}); err == nil {
		grade = g
	}

	_ = h.tmpl.ExecuteTemplate(w, "assignment_view.html", pageData(claims, "gradebook", item.Title, map[string]any{
		"Item":       item,
		"Submission": sub,
		"Grade":      grade,
		"IsLate":     item.DueDate != nil && time.Now().After(*item.DueDate),
	}))
}

// HandleSubmitAssignment — POST student submission.
func (h *Handler) HandleSubmitAssignment(w http.ResponseWriter, r *http.Request) {
	claims := mustClaims(r)
	itemID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		http.Error(w, "invalid id", http.StatusBadRequest)
		return
	}

	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	sub, err := h.svc.SubmitAssignment(r.Context(), CreateSubmissionInput{
		GradeItemID: itemID,
		UserID:      claims.UserID,
		Content:     r.FormValue("content"),
		FileURL:     r.FormValue("file_url"),
	})
	if err != nil {
		_ = h.tmpl.ExecuteTemplate(w, "partials/form_error.html", map[string]any{"Error": err.Error()})
		return
	}

	w.Header().Set("HX-Trigger", `{"showToast":{"message":"Assignment submitted successfully","type":"success"}}`)
	_ = h.tmpl.ExecuteTemplate(w, "partials/submission_confirmation.html", sub)
}

// ── Instructor UI ──────────────────────────────────────────────────────────────

// ShowInstructorGradebook — full class gradebook matrix.
func (h *Handler) ShowInstructorGradebook(w http.ResponseWriter, r *http.Request) {
	claims := mustClaims(r)
	courseID, err := uuid.Parse(chi.URLParam(r, "courseID"))
	if err != nil {
		http.Error(w, "invalid course_id", http.StatusBadRequest)
		return
	}

	gb, err := h.svc.GetInstructorGradebook(r.Context(), courseID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	_ = h.tmpl.ExecuteTemplate(w, "instructor_gradebook.html", pageData(claims, "gradebook", "Class Gradebook", map[string]any{
		"Gradebook": gb,
		"CourseID":  courseID.String(),
	}))
}

// ShowGradeItemManage — manage a grade item (settings + submission list).
func (h *Handler) ShowGradeItemManage(w http.ResponseWriter, r *http.Request) {
	claims := mustClaims(r)
	itemID, _ := uuid.Parse(chi.URLParam(r, "id"))

	item, err := h.svc.GetGradeItem(r.Context(), itemID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}

	subs, _ := h.svc.ListSubmissions(r.Context(), itemID)

	_ = h.tmpl.ExecuteTemplate(w, "grade_item_manage.html", pageData(claims, "gradebook", item.Title+" — Grading", map[string]any{
		"Item":        item,
		"Submissions": subs,
	}))
}

// HandleCreateGradeItem — POST new grade item.
func (h *Handler) HandleCreateGradeItem(w http.ResponseWriter, r *http.Request) {
	claims := mustClaims(r)
	courseID, err := uuid.Parse(chi.URLParam(r, "courseID"))
	if err != nil {
		http.Error(w, "invalid course_id", http.StatusBadRequest)
		return
	}

	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	in := CreateGradeItemInput{
		CourseID:    courseID,
		Title:       r.FormValue("title"),
		Description: r.FormValue("description"),
		ItemType:    ItemType(r.FormValue("item_type")),
		Weight:      parseFloat(r.FormValue("weight")),
		MaxScore:    parseFloat(r.FormValue("max_score")),
		IsPublished: r.FormValue("is_published") == "1",
		ExtraCredit: r.FormValue("extra_credit") == "1",
	}
	if ds := r.FormValue("due_date"); ds != "" {
		if t, err := time.Parse("2006-01-02T15:04", ds); err == nil {
			in.DueDate = &t
		}
	}
	_ = claims

	item, err := h.svc.CreateGradeItem(r.Context(), in)
	if err != nil {
		_ = h.tmpl.ExecuteTemplate(w, "partials/form_error.html", map[string]any{"Error": err.Error()})
		return
	}

	w.Header().Set("HX-Trigger", `{"showToast":{"message":"Grade item created","type":"success"}}`)
	_ = h.tmpl.ExecuteTemplate(w, "partials/grade_item_row.html", item)
}

// HandleUpdateGradeItem — PATCH grade item settings.
func (h *Handler) HandleUpdateGradeItem(w http.ResponseWriter, r *http.Request) {
	itemID, _ := uuid.Parse(chi.URLParam(r, "id"))

	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	in := UpdateGradeItemInput{}
	if v := r.FormValue("title"); v != "" { in.Title = &v }
	if v := r.FormValue("description"); v != "" { in.Description = &v }
	if v := r.FormValue("weight"); v != "" { f := parseFloat(v); in.Weight = &f }
	if v := r.FormValue("max_score"); v != "" { f := parseFloat(v); in.MaxScore = &f }
	published := r.FormValue("is_published") == "1"
	in.IsPublished = &published

	if _, err := h.svc.UpdateGradeItem(r.Context(), itemID, in); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("HX-Trigger", `{"showToast":{"message":"Saved","type":"success"}}`)
	w.WriteHeader(http.StatusOK)
}

// HandleGradeStudent — HTMX POST to grade one student on a grade item.
func (h *Handler) HandleGradeStudent(w http.ResponseWriter, r *http.Request) {
	claims := mustClaims(r)
	itemID, _ := uuid.Parse(chi.URLParam(r, "id"))

	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	studentID, err := uuid.Parse(r.FormValue("student_id"))
	if err != nil {
		http.Error(w, "invalid student_id", http.StatusBadRequest)
		return
	}

	grade, err := h.svc.GradeStudent(r.Context(), UpsertGradeInput{
		GradeItemID: itemID,
		UserID:      studentID,
		Score:       parseFloat(r.FormValue("score")),
		Feedback:    r.FormValue("feedback"),
		IsPublished: r.FormValue("is_published") == "1",
		GradedBy:    claims.UserID,
	})
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	// Return updated cell
	_ = h.tmpl.ExecuteTemplate(w, "partials/grade_cell.html", grade)
}

// HandleGradeSubmission — grade a specific submission.
func (h *Handler) HandleGradeSubmission(w http.ResponseWriter, r *http.Request) {
	claims := mustClaims(r)
	subID, _ := uuid.Parse(chi.URLParam(r, "subID"))

	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	grade, err := h.svc.GradeSubmission(r.Context(), GradeSubmissionInput{
		SubmissionID: subID,
		Score:        parseFloat(r.FormValue("score")),
		Feedback:     r.FormValue("feedback"),
		IsPublished:  r.FormValue("is_published") == "1",
		GradedBy:     claims.UserID,
	})
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	w.Header().Set("HX-Trigger", `{"showToast":{"message":"Grade saved","type":"success"}}`)
	_ = h.tmpl.ExecuteTemplate(w, "partials/grade_cell.html", grade)
}

// HandlePublishGrades — publish all grades for a grade item.
func (h *Handler) HandlePublishGrades(w http.ResponseWriter, r *http.Request) {
	itemID, _ := uuid.Parse(chi.URLParam(r, "id"))
	if err := h.svc.PublishGrades(r.Context(), itemID); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("HX-Trigger", `{"showToast":{"message":"Grades published to students","type":"success"}}`)
	w.WriteHeader(http.StatusOK)
}

// ── REST API handlers ──────────────────────────────────────────────────────────

func (h *Handler) APIListGradeItems(w http.ResponseWriter, r *http.Request) {
	courseID, err := uuid.Parse(r.URL.Query().Get("course_id"))
	if err != nil {
		response.Error(w, http.StatusBadRequest, "course_id required")
		return
	}
	publishedOnly := r.URL.Query().Get("published") == "true"
	items, err := h.svc.ListGradeItems(r.Context(), courseID, publishedOnly)
	if err != nil {
		response.Error(w, http.StatusInternalServerError, err.Error())
		return
	}
	response.JSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *Handler) APICreateGradeItem(w http.ResponseWriter, r *http.Request) {
	var in CreateGradeItemInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		response.Error(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	item, err := h.svc.CreateGradeItem(r.Context(), in)
	if err != nil {
		response.Error(w, http.StatusInternalServerError, err.Error())
		return
	}
	response.JSON(w, http.StatusCreated, item)
}

func (h *Handler) APIUpdateGradeItem(w http.ResponseWriter, r *http.Request) {
	id, _ := uuid.Parse(chi.URLParam(r, "id"))
	var in UpdateGradeItemInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		response.Error(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	item, err := h.svc.UpdateGradeItem(r.Context(), id, in)
	if err != nil {
		response.Error(w, http.StatusBadRequest, err.Error())
		return
	}
	response.JSON(w, http.StatusOK, item)
}

func (h *Handler) APIDeleteGradeItem(w http.ResponseWriter, r *http.Request) {
	id, _ := uuid.Parse(chi.URLParam(r, "id"))
	if err := h.svc.DeleteGradeItem(r.Context(), id); err != nil {
		response.Error(w, http.StatusBadRequest, err.Error())
		return
	}
	response.JSON(w, http.StatusOK, map[string]string{"deleted": id.String()})
}

func (h *Handler) APIGetStudentGradebook(w http.ResponseWriter, r *http.Request) {
	claims := mustClaims(r)
	courseID, err := uuid.Parse(r.URL.Query().Get("course_id"))
	if err != nil {
		response.Error(w, http.StatusBadRequest, "course_id required")
		return
	}
	gb, err := h.svc.GetStudentGradebook(r.Context(), courseID, claims.UserID)
	if err != nil {
		response.Error(w, http.StatusInternalServerError, err.Error())
		return
	}
	response.JSON(w, http.StatusOK, gb)
}

func (h *Handler) APIGetInstructorGradebook(w http.ResponseWriter, r *http.Request) {
	courseID, _ := uuid.Parse(chi.URLParam(r, "courseID"))
	gb, err := h.svc.GetInstructorGradebook(r.Context(), courseID)
	if err != nil {
		response.Error(w, http.StatusInternalServerError, err.Error())
		return
	}
	response.JSON(w, http.StatusOK, gb)
}

func (h *Handler) APIGradeStudent(w http.ResponseWriter, r *http.Request) {
	claims := mustClaims(r)
	var in UpsertGradeInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		response.Error(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	in.GradedBy = claims.UserID
	grade, err := h.svc.GradeStudent(r.Context(), in)
	if err != nil {
		response.Error(w, http.StatusBadRequest, err.Error())
		return
	}
	response.JSON(w, http.StatusOK, grade)
}

func (h *Handler) APISumbitAssignment(w http.ResponseWriter, r *http.Request) {
	claims := mustClaims(r)
	var in CreateSubmissionInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		response.Error(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	in.UserID = claims.UserID
	sub, err := h.svc.SubmitAssignment(r.Context(), in)
	if err != nil {
		response.Error(w, http.StatusBadRequest, err.Error())
		return
	}
	response.JSON(w, http.StatusCreated, sub)
}

func (h *Handler) APIListSubmissions(w http.ResponseWriter, r *http.Request) {
	itemID, _ := uuid.Parse(chi.URLParam(r, "id"))
	subs, err := h.svc.ListSubmissions(r.Context(), itemID)
	if err != nil {
		response.Error(w, http.StatusInternalServerError, err.Error())
		return
	}
	response.JSON(w, http.StatusOK, map[string]any{"submissions": subs})
}

// ── Helpers ───────────────────────────────────────────────────────────────────

func mustClaims(r *http.Request) *auth.Claims {
	return middleware.ClaimsFromContext(r.Context())
}

func pageData(claims *auth.Claims, pageName, pageTitle string, extra map[string]any) map[string]any {
	data := map[string]any{
		"PageName":  pageName,
		"PageTitle": pageTitle,
	}
	if claims != nil {
		data["User"] = map[string]any{
			"FullName": claims.Username,
			"Email":    claims.Email,
			"Role":     string(claims.Role),
		}
	}
	for k, v := range extra {
		data[k] = v
	}
	return data
}

func parseFloat(s string) float64 {
	if s == "" { return 0 }
	var f float64
	_, _ = fmt.Sscanf(s, "%f", &f)
	return f
}

func isInstructorOrAdmin(c *auth.Claims) bool {
	return c != nil && (strings.EqualFold(string(c.Role), "instructor") ||
		strings.EqualFold(string(c.Role), "admin"))
}
