package course

import (
	"github.com/iassist/lms/pkg/render"
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/iassist/lms/internal/domain/user"
	"github.com/iassist/lms/internal/domain/quiz"
	"github.com/iassist/lms/internal/middleware"
	"github.com/iassist/lms/pkg/response"
	"github.com/iassist/lms/plugins"
)

// Handler serves HTTP requests for the course domain.
type Handler struct {
	svc      Service
	quizSvc  quiz.Service
	registry *plugins.Registry
	tmpl     render.Template
}

// NewHandler creates a new course HTTP handler.
func NewHandler(svc Service, quizSvc quiz.Service, registry *plugins.Registry, tmpl render.Template) *Handler {
	return &Handler{svc: svc, quizSvc: quizSvc, registry: registry, tmpl: tmpl}
}

// ─────────────────────────────────────────────────────────────────────────────
// REST API handlers
// ─────────────────────────────────────────────────────────────────────────────

// APICreateCourse handles POST /api/v1/courses
func (h *Handler) APICreateCourse(w http.ResponseWriter, r *http.Request) {
	claims := middleware.ClaimsFromContext(r.Context())

	var input CreateCourseInput
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		response.Error(w, http.StatusBadRequest, "invalid request body")
		return
	}

	c, err := h.svc.Create(r.Context(), claims.UserID, input)
	if err != nil {
		response.Error(w, http.StatusInternalServerError, "failed to create course")
		return
	}
	response.JSON(w, http.StatusCreated, c)
}

// APIGetCourse handles GET /api/v1/courses/{id}
func (h *Handler) APIGetCourse(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		response.Error(w, http.StatusBadRequest, "invalid course id")
		return
	}

	c, err := h.svc.GetByID(r.Context(), id)
	if err == ErrNotFound {
		response.Error(w, http.StatusNotFound, "course not found")
		return
	}
	if err != nil {
		response.Error(w, http.StatusInternalServerError, "failed to get course")
		return
	}
	response.JSON(w, http.StatusOK, c)
}

// APIGetCourseStructure handles GET /api/v1/courses/{id}/structure
func (h *Handler) APIGetCourseStructure(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		response.Error(w, http.StatusBadRequest, "invalid course id")
		return
	}

	cs, err := h.svc.GetStructure(r.Context(), id)
	if err == ErrNotFound {
		response.Error(w, http.StatusNotFound, "course not found")
		return
	}
	if err != nil {
		response.Error(w, http.StatusInternalServerError, "failed to load course structure")
		return
	}
	response.JSON(w, http.StatusOK, cs)
}

// APIUpdateCourse handles PATCH /api/v1/courses/{id}
func (h *Handler) APIUpdateCourse(w http.ResponseWriter, r *http.Request) {
	claims := middleware.ClaimsFromContext(r.Context())
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		response.Error(w, http.StatusBadRequest, "invalid course id")
		return
	}

	var input UpdateCourseInput
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		response.Error(w, http.StatusBadRequest, "invalid request body")
		return
	}

	c, err := h.svc.Update(r.Context(), id, claims.UserID, input)
	switch err {
	case nil:
		response.JSON(w, http.StatusOK, c)
	case ErrNotFound:
		response.Error(w, http.StatusNotFound, "course not found")
	case ErrForbidden:
		response.Error(w, http.StatusForbidden, "not authorized to edit this course")
	default:
		response.Error(w, http.StatusInternalServerError, "update failed")
	}
}

// APIDeleteCourse handles DELETE /api/v1/courses/{id}
func (h *Handler) APIDeleteCourse(w http.ResponseWriter, r *http.Request) {
	claims := middleware.ClaimsFromContext(r.Context())
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		response.Error(w, http.StatusBadRequest, "invalid course id")
		return
	}

	switch h.svc.Delete(r.Context(), id, claims.UserID) {
	case nil:
		response.JSON(w, http.StatusOK, map[string]string{"message": "course deleted"})
	case ErrNotFound:
		response.Error(w, http.StatusNotFound, "course not found")
	case ErrForbidden:
		response.Error(w, http.StatusForbidden, "not authorized")
	default:
		response.Error(w, http.StatusInternalServerError, "delete failed")
	}
}

// APIListCourses handles GET /api/v1/courses
func (h *Handler) APIListCourses(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	page, _ := strconv.Atoi(q.Get("page"))
	pageSize, _ := strconv.Atoi(q.Get("page_size"))
	filter := ListCoursesFilter{
		Search:   q.Get("q"),
		Category: q.Get("category"),
		Page:     page,
		PageSize: pageSize,
	}
	if statusStr := q.Get("status"); statusStr != "" {
		s := Status(statusStr)
		filter.Status = &s
	}

	result, err := h.svc.List(r.Context(), filter)
	if err != nil {
		response.Error(w, http.StatusInternalServerError, "failed to list courses")
		return
	}
	response.Paginated(w, http.StatusOK, result.Courses, result.Page, result.PageSize, result.TotalCount)
}

// APIEnroll handles POST /api/v1/courses/{id}/enroll
func (h *Handler) APIEnroll(w http.ResponseWriter, r *http.Request) {
	claims := middleware.ClaimsFromContext(r.Context())
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		response.Error(w, http.StatusBadRequest, "invalid course id")
		return
	}

	enrollment, err := h.svc.Enroll(r.Context(), id, claims.UserID)
	if err != nil {
		response.Error(w, http.StatusBadRequest, err.Error())
		return
	}
	response.JSON(w, http.StatusCreated, enrollment)
}

// ─────────────────────────────────────────────────────────────────────────────
// UI / HTMX handlers
// ─────────────────────────────────────────────────────────────────────────────

// ShowCourseDetail renders GET /courses/{slug}
func (h *Handler) ShowCourseDetail(w http.ResponseWriter, r *http.Request) {
	slug := chi.URLParam(r, "slug")
	claims := middleware.ClaimsFromContext(r.Context())

	cs, err := h.svc.GetBySlug(r.Context(), slug)
	if err == ErrNotFound {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, "failed to load course", http.StatusInternalServerError)
		return
	}

	structure, _ := h.svc.GetStructure(r.Context(), cs.ID)

	enrolled, _ := h.svc.IsEnrolled(r.Context(), cs.ID, claims.UserID)

	data := map[string]any{
		"PageName":  "course-detail",
		"PageTitle": cs.Title,
		"Course":    cs,
		"Structure": structure,
		"Enrolled":  enrolled,
		"IsOwner":   cs.InstructorID == claims.UserID,
		"User": map[string]any{
			"FullName": claims.Username,
			"Email":    claims.Email,
			"Role":     string(claims.Role),
		},
	}

	if err := h.tmpl.ExecuteTemplate(w, "course_detail.html", data); err != nil {
		http.Error(w, "template error: "+err.Error(), http.StatusInternalServerError)
	}
}

// ShowCreateCourse renders GET /instructor/courses/new
func (h *Handler) ShowCreateCourse(w http.ResponseWriter, r *http.Request) {
	claims := middleware.ClaimsFromContext(r.Context())
	data := map[string]any{
		"PageName":  "manage-courses",
		"PageTitle": "Create Course",
		"User": map[string]any{
			"FullName": claims.Username,
			"Email":    claims.Email,
			"Role":     string(claims.Role),
		},
		"Categories": defaultCategories(),
	}
	if err := h.tmpl.ExecuteTemplate(w, "course_create.html", data); err != nil {
		http.Error(w, "template error: "+err.Error(), http.StatusInternalServerError)
	}
}

// HandleCreateCourse handles POST /instructor/courses/new (HTMX)
func (h *Handler) HandleCreateCourse(w http.ResponseWriter, r *http.Request) {
	claims := middleware.ClaimsFromContext(r.Context())
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}

	isPublic := r.FormValue("is_public") == "on"
	input := CreateCourseInput{
		Title:       r.FormValue("title"),
		Description: r.FormValue("description"),
		ShortDesc:   r.FormValue("short_desc"),
		Category:    r.FormValue("category"),
		IsPublic:    isPublic,
	}

	c, err := h.svc.Create(r.Context(), claims.UserID, input)
	if err != nil {
		data := map[string]any{"Error": "Failed to create course. Please try again."}
		_ = h.tmpl.ExecuteTemplate(w, "partials/form_error.html", data)
		return
	}

	// HTMX redirect to the new course editor
	w.Header().Set("HX-Redirect", "/instructor/courses/"+c.ID.String()+"/edit")
	w.WriteHeader(http.StatusOK)
}

// ShowEditCourse renders GET /instructor/courses/{id}/edit
func (h *Handler) ShowEditCourse(w http.ResponseWriter, r *http.Request) {
	claims := middleware.ClaimsFromContext(r.Context())
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		http.Error(w, "invalid id", http.StatusBadRequest)
		return
	}

	structure, err := h.svc.GetStructure(r.Context(), id)
	if err == ErrNotFound {
		http.NotFound(w, r)
		return
	}

	if structure.InstructorID != claims.UserID && string(claims.Role) != string(user.RoleAdmin) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}

	data := map[string]any{
		"PageName":      "manage-courses",
		"PageTitle":     "Edit — " + structure.Title,
		"Course":        structure.Course,
		"Structure":     structure,
		"ActivityTypes": h.registry.ListActivities(),
		"Categories":    defaultCategories(),
		"User": map[string]any{
			"FullName": claims.Username,
			"Email":    claims.Email,
			"Role":     string(claims.Role),
		},
	}
	if err := h.tmpl.ExecuteTemplate(w, "course_edit.html", data); err != nil {
		http.Error(w, "template error: "+err.Error(), http.StatusInternalServerError)
	}
}

// HandleUpdateCourse handles PATCH /instructor/courses/{id} (HTMX)
func (h *Handler) HandleUpdateCourse(w http.ResponseWriter, r *http.Request) {
	claims := middleware.ClaimsFromContext(r.Context())
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		http.Error(w, "invalid id", http.StatusBadRequest)
		return
	}

	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}

	title := r.FormValue("title")
	desc := r.FormValue("description")
	shortDesc := r.FormValue("short_desc")
	category := r.FormValue("category")
	isPublic := r.FormValue("is_public") == "on"

	input := UpdateCourseInput{
		Title:       &title,
		Description: &desc,
		ShortDesc:   &shortDesc,
		Category:    &category,
		IsPublic:    &isPublic,
	}

	_, err = h.svc.Update(r.Context(), id, claims.UserID, input)
	if err != nil {
		data := map[string]any{"Error": "Failed to update course."}
		_ = h.tmpl.ExecuteTemplate(w, "partials/form_error.html", data)
		return
	}

	// HTMX: respond with success toast
	w.Header().Set("HX-Trigger", `{"showToast":"Course saved successfully"}`)
	w.WriteHeader(http.StatusOK)
}

// HandlePublishCourse handles POST /instructor/courses/{id}/publish
func (h *Handler) HandlePublishCourse(w http.ResponseWriter, r *http.Request) {
	claims := middleware.ClaimsFromContext(r.Context())
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		http.Error(w, "invalid id", http.StatusBadRequest)
		return
	}

	published := StatusPublished
	_, err = h.svc.Update(r.Context(), id, claims.UserID, UpdateCourseInput{Status: &published})
	if err != nil {
		response.Error(w, http.StatusInternalServerError, "publish failed")
		return
	}

	// HTMX: re-render the status badge
	w.Header().Set("HX-Trigger", `{"showToast":"Course published!"}`)
	_ = h.tmpl.ExecuteTemplate(w, "partials/course_status_badge.html", map[string]any{
		"Status": string(StatusPublished),
	})
}

// HTMX partial: list courses for the catalogue
func (h *Handler) PartialCoursesList(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	page, _ := strconv.Atoi(q.Get("page"))
	filter := ListCoursesFilter{
		Search:   q.Get("q"),
		Category: q.Get("category"),
		Page:     page,
		PageSize: 12,
	}

	result, err := h.svc.List(r.Context(), filter)
	if err != nil {
		http.Error(w, "failed to load courses", http.StatusInternalServerError)
		return
	}

	data := map[string]any{
		"Courses":    result.Courses,
		"TotalCount": result.TotalCount,
		"Page":       result.Page,
		"PageSize":   result.PageSize,
	}
	if err := h.tmpl.ExecuteTemplate(w, "partials/courses_grid.html", data); err != nil {
		http.Error(w, "template error", http.StatusInternalServerError)
	}
}

// PartialInstructorCoursesList handles GET /partials/instructor-courses-table (HTMX tab filter)
func (h *Handler) PartialInstructorCoursesList(w http.ResponseWriter, r *http.Request) {
	claims := middleware.ClaimsFromContext(r.Context())
	tab := r.URL.Query().Get("tab")

	filter := ListCoursesFilter{
		InstructorID: &claims.UserID,
		Page:         1,
		PageSize:     50,
	}
	switch tab {
	case "draft":
		s := StatusDraft
		filter.Status = &s
	case "published":
		s := StatusPublished
		filter.Status = &s
	case "archived":
		s := StatusArchived
		filter.Status = &s
	}

	result, _ := h.svc.List(r.Context(), filter)
	_ = h.tmpl.ExecuteTemplate(w, "partials/instructor_courses_table.html", map[string]any{
		"Courses": result.Courses,
	})
}

// PartialAddSection handles POST /instructor/courses/{id}/sections (HTMX)
func (h *Handler) PartialAddSection(w http.ResponseWriter, r *http.Request) {
	claims := middleware.ClaimsFromContext(r.Context())
	courseID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		http.Error(w, "invalid id", http.StatusBadRequest)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}

	section, err := h.svc.CreateSection(r.Context(), courseID, claims.UserID, r.FormValue("title"))
	if err != nil {
		http.Error(w, "failed to create section", http.StatusInternalServerError)
		return
	}

	// Return the new section row partial
	data := map[string]any{
		"Section":       section,
		"ActivityTypes": h.registry.ListActivities(),
		"CourseID":      courseID,
	}
	_ = h.tmpl.ExecuteTemplate(w, "partials/section_row.html", data)
}

// PartialUpdateSection handles PATCH /instructor/courses/{id}/sections/{sectionID} (HTMX inline rename)
func (h *Handler) PartialUpdateSection(w http.ResponseWriter, r *http.Request) {
	courseID, _ := uuid.Parse(chi.URLParam(r, "id"))
	sectionID, err := uuid.Parse(chi.URLParam(r, "sectionID"))
	if err != nil {
		http.Error(w, "invalid section id", http.StatusBadRequest)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	if err := h.svc.UpdateSection(r.Context(), courseID, sectionID, r.FormValue("title")); err != nil {
		http.Error(w, "failed to update section", http.StatusInternalServerError)
		return
	}
	// Re-render the section row
	structure, _ := h.svc.GetStructure(r.Context(), courseID)
	for _, sec := range structure.Sections {
		if sec.ID == sectionID {
			_ = h.tmpl.ExecuteTemplate(w, "partials/section_row.html", map[string]any{
				"Section":       sec,
				"ActivityTypes": h.registry.ListActivities(),
				"CourseID":      courseID,
			})
			return
		}
	}
	w.WriteHeader(http.StatusOK)
}

// PartialDeleteSection handles DELETE /instructor/courses/{id}/sections/{sectionID} (HTMX)
func (h *Handler) PartialDeleteSection(w http.ResponseWriter, r *http.Request) {
	courseID, _ := uuid.Parse(chi.URLParam(r, "id"))
	sectionID, err := uuid.Parse(chi.URLParam(r, "sectionID"))
	if err != nil {
		http.Error(w, "invalid section id", http.StatusBadRequest)
		return
	}
	if err := h.svc.DeleteSection(r.Context(), courseID, sectionID); err != nil {
		http.Error(w, "failed to delete section", http.StatusInternalServerError)
		return
	}
	// HTMX outerHTML swap with empty — section is removed
	w.WriteHeader(http.StatusOK)
}

// PartialAddActivityForm returns the inline form to add an activity to a section.
func (h *Handler) PartialAddActivityForm(w http.ResponseWriter, r *http.Request) {
	courseID := chi.URLParam(r, "id")
	sectionID := chi.URLParam(r, "sectionID")

	// Fetch available quizzes for this instructor
	quizzesResult, err := h.quizSvc.List(r.Context(), quiz.ListQuizzesFilter{
		Page:    1,
		PerPage: 100,
		Status:  nil, // show all draft/published quizzes
	})
	if err != nil {
		http.Error(w, "failed to load quizzes", http.StatusInternalServerError)
		return
	}

	// Also filter quizzes that are not yet linked to an activity (optional, but better UX)
	availableQuizzes := make([]quiz.Quiz, 0)
	for _, q := range quizzesResult.Quizzes {
		if q.ActivityID == nil {
			availableQuizzes = append(availableQuizzes, q)
		}
	}

	data := map[string]any{
		"CourseID":      courseID,
		"SectionID":     sectionID,
		"Quizzes":       availableQuizzes,
		"ActivityTypes": h.registry.ListActivities(),
	}

	w.Header().Set("Content-Type", "text/html")
	_ = h.tmpl.ExecuteTemplate(w, "partials/activity_new_form.html", data)
}

// PartialAddActivity handles POST /instructor/courses/{id}/sections/{sectionID}/activities (HTMX)
func (h *Handler) PartialAddActivity(w http.ResponseWriter, r *http.Request) {
	courseUUID, _ := uuid.Parse(chi.URLParam(r, "id"))
	sectionUUID, err := uuid.Parse(chi.URLParam(r, "sectionID"))
	if err != nil {
		http.Error(w, "invalid section id", http.StatusBadRequest)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}

	actType := r.FormValue("activity_type")
	if actType == "" {
		actType = "lesson"
	}
	title := r.FormValue("title")
	if title == "" {
		title = "New " + actType
	}

	activity, err := h.svc.CreateActivity(r.Context(), courseUUID, sectionUUID, actType, title)
	if err != nil {
		http.Error(w, "failed to create activity: "+err.Error(), http.StatusInternalServerError)
		return
	}

	// If it's a quiz and an existing quiz ID was selected, link it
	if actType == "quiz" {
		if quizIDStr := r.FormValue("quiz_id"); quizIDStr != "" {
			quizID, err := uuid.Parse(quizIDStr)
			if err == nil {
				_ = h.quizSvc.LinkToActivity(r.Context(), quizID, courseUUID, activity.ID)
			}
		}
	}

	// Return the activity row partial
	_ = h.tmpl.ExecuteTemplate(w, "partials/activity_row.html", map[string]any{
		"Activity": activity,
		"CourseID": courseUUID,
	})
}

// PartialDeleteActivity handles DELETE /instructor/courses/{id}/activities/{activityID} (HTMX)
func (h *Handler) PartialDeleteActivity(w http.ResponseWriter, r *http.Request) {
	activityID, err := uuid.Parse(chi.URLParam(r, "activityID"))
	if err != nil {
		http.Error(w, "invalid activity id", http.StatusBadRequest)
		return
	}
	if err := h.svc.DeleteActivity(r.Context(), activityID); err != nil {
		http.Error(w, "failed to delete activity", http.StatusInternalServerError)
		return
	}
	// Return empty — HTMX outerHTML swap removes the row
	w.WriteHeader(http.StatusOK)
}

// PartialEnroll handles POST /courses/{id}/enroll (HTMX button)
func (h *Handler) PartialEnroll(w http.ResponseWriter, r *http.Request) {
	claims := middleware.ClaimsFromContext(r.Context())
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		http.Error(w, "invalid id", http.StatusBadRequest)
		return
	}

	_, err = h.svc.Enroll(r.Context(), id, claims.UserID)
	if err != nil {
		// Already enrolled or error — render updated button
		_ = h.tmpl.ExecuteTemplate(w, "partials/enroll_button.html", map[string]any{
			"Enrolled": true,
			"Error":    err.Error(),
		})
		return
	}

	_ = h.tmpl.ExecuteTemplate(w, "partials/enroll_button.html", map[string]any{
		"Enrolled": true,
	})
}

// ─────────────────────────────────────────────────────────────────────────────
// Helpers
// ─────────────────────────────────────────────────────────────────────────────

func defaultCategories() []string {
	return []string{
		"Programming", "Data Science", "Design",
		"Mathematics", "Business", "Science",
		"Language", "Arts", "Engineering", "Other",
	}
}
