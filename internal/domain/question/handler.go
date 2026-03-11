package question

import (
	"github.com/iassist/lms/pkg/render"
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/iassist/lms/internal/middleware"
	"github.com/iassist/lms/pkg/response"
)

// Handler serves HTTP requests for the question bank domain.
type Handler struct {
	svc  Service
	tmpl render.Template
}

func NewHandler(svc Service, tmpl render.Template) *Handler {
	return &Handler{svc: svc, tmpl: tmpl}
}

// ─────────────────────────────────────────────────────────────────────────────
// REST API
// ─────────────────────────────────────────────────────────────────────────────

// APICreateQuestion handles POST /api/v1/questions
func (h *Handler) APICreateQuestion(w http.ResponseWriter, r *http.Request) {
	claims := middleware.ClaimsFromContext(r.Context())

	var input CreateQuestionInput
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		response.Error(w, http.StatusBadRequest, "invalid request body")
		return
	}

	q, err := h.svc.Create(r.Context(), claims.UserID, input)
	if err != nil {
		response.Error(w, http.StatusBadRequest, err.Error())
		return
	}
	response.JSON(w, http.StatusCreated, q)
}

// APIGetQuestion handles GET /api/v1/questions/{id}
func (h *Handler) APIGetQuestion(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		response.Error(w, http.StatusBadRequest, "invalid question id")
		return
	}

	q, err := h.svc.Get(r.Context(), id)
	if err == ErrNotFound {
		response.Error(w, http.StatusNotFound, "question not found")
		return
	}
	if err != nil {
		response.Error(w, http.StatusInternalServerError, "failed to get question")
		return
	}
	response.JSON(w, http.StatusOK, q)
}

// APIUpdateQuestion handles PATCH /api/v1/questions/{id}
func (h *Handler) APIUpdateQuestion(w http.ResponseWriter, r *http.Request) {
	claims := middleware.ClaimsFromContext(r.Context())
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		response.Error(w, http.StatusBadRequest, "invalid question id")
		return
	}

	var input UpdateQuestionInput
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		response.Error(w, http.StatusBadRequest, "invalid request body")
		return
	}

	q, err := h.svc.Update(r.Context(), id, claims.UserID, input)
	if err != nil {
		response.Error(w, http.StatusBadRequest, err.Error())
		return
	}
	response.JSON(w, http.StatusOK, q)
}

// APIDeleteQuestion handles DELETE /api/v1/questions/{id}
func (h *Handler) APIDeleteQuestion(w http.ResponseWriter, r *http.Request) {
	claims := middleware.ClaimsFromContext(r.Context())
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		response.Error(w, http.StatusBadRequest, "invalid question id")
		return
	}

	if err := h.svc.Delete(r.Context(), id, claims.UserID); err != nil {
		response.Error(w, http.StatusBadRequest, err.Error())
		return
	}
	response.JSON(w, http.StatusOK, map[string]string{"message": "question deleted"})
}

// APIListQuestions handles GET /api/v1/questions
func (h *Handler) APIListQuestions(w http.ResponseWriter, r *http.Request) {
	claims := middleware.ClaimsFromContext(r.Context())
	q := r.URL.Query()

	page, _ := strconv.Atoi(q.Get("page"))
	pageSize, _ := strconv.Atoi(q.Get("page_size"))

	filter := ListQuestionsFilter{
		Search:    q.Get("q"),
		Page:      page,
		PageSize:  pageSize,
		CreatedBy: &claims.UserID,
	}
	if qt := q.Get("type"); qt != "" {
		t := QuestionType(qt)
		filter.QuestionType = &t
	}
	if d := q.Get("difficulty"); d != "" {
		diff := Difficulty(d)
		filter.Difficulty = &diff
	}
	if catStr := q.Get("category_id"); catStr != "" {
		catID, err := uuid.Parse(catStr)
		if err == nil {
			filter.CategoryID = &catID
		}
	}

	result, err := h.svc.List(r.Context(), filter)
	if err != nil {
		response.Error(w, http.StatusInternalServerError, "failed to list questions")
		return
	}
	response.Paginated(w, http.StatusOK, result.Questions, result.Page, result.PageSize, result.TotalCount)
}

// APICreateVersion handles POST /api/v1/questions/{id}/version
func (h *Handler) APICreateVersion(w http.ResponseWriter, r *http.Request) {
	claims := middleware.ClaimsFromContext(r.Context())
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		response.Error(w, http.StatusBadRequest, "invalid question id")
		return
	}

	newQ, err := h.svc.CreateVersion(r.Context(), id, claims.UserID)
	if err != nil {
		response.Error(w, http.StatusInternalServerError, "failed to create version")
		return
	}
	response.JSON(w, http.StatusCreated, newQ)
}

// APIListCategories handles GET /api/v1/question-categories
func (h *Handler) APIListCategories(w http.ResponseWriter, r *http.Request) {
	var courseID *uuid.UUID
	if cStr := r.URL.Query().Get("course_id"); cStr != "" {
		id, err := uuid.Parse(cStr)
		if err == nil {
			courseID = &id
		}
	}
	cats, err := h.svc.ListCategories(r.Context(), courseID)
	if err != nil {
		response.Error(w, http.StatusInternalServerError, "failed to list categories")
		return
	}
	response.JSON(w, http.StatusOK, cats)
}

// APICreateCategory handles POST /api/v1/question-categories
func (h *Handler) APICreateCategory(w http.ResponseWriter, r *http.Request) {
	claims := middleware.ClaimsFromContext(r.Context())
	var input CreateCategoryInput
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		response.Error(w, http.StatusBadRequest, "invalid request body")
		return
	}
	cat, err := h.svc.CreateCategory(r.Context(), claims.UserID, input)
	if err != nil {
		response.Error(w, http.StatusInternalServerError, "failed to create category")
		return
	}
	response.JSON(w, http.StatusCreated, cat)
}

// ─────────────────────────────────────────────────────────────────────────────
// UI / HTMX handlers
// ─────────────────────────────────────────────────────────────────────────────

// ShowQuestionBank renders GET /instructor/question-bank
func (h *Handler) ShowQuestionBank(w http.ResponseWriter, r *http.Request) {
	claims := middleware.ClaimsFromContext(r.Context())

	categories, _ := h.svc.ListCategories(r.Context(), nil)

	filter := ListQuestionsFilter{
		Page:      1,
		PageSize:  20,
		CreatedBy: &claims.UserID,
	}
	result, _ := h.svc.List(r.Context(), filter)

	data := map[string]any{
		"PageName":      "question-bank",
		"PageTitle":     "Question Bank",
		"Categories":    categories,
		"Questions":     result.Questions,
		"TotalCount":    result.TotalCount,
		"QuestionTypes": AllQuestionTypes(),
		"Difficulties":  AllDifficulties(),
		"User": map[string]any{
			"FullName": claims.Username,
			"Email":    claims.Email,
			"Role":     string(claims.Role),
		},
	}
	if err := h.tmpl.ExecuteTemplate(w, "question_bank.html", data); err != nil {
		http.Error(w, "template error: "+err.Error(), http.StatusInternalServerError)
	}
}

// ShowCreateQuestion renders GET /instructor/question-bank/new
func (h *Handler) ShowCreateQuestion(w http.ResponseWriter, r *http.Request) {
	claims := middleware.ClaimsFromContext(r.Context())
	categories, _ := h.svc.ListCategories(r.Context(), nil)

	data := map[string]any{
		"PageName":      "question-bank",
		"PageTitle":     "New Question",
		"Categories":    categories,
		"QuestionTypes": AllQuestionTypes(),
		"Difficulties":  AllDifficulties(),
		"DefaultType":   string(TypeMCQ),
		"User": map[string]any{
			"FullName": claims.Username,
			"Email":    claims.Email,
			"Role":     string(claims.Role),
		},
	}
	if err := h.tmpl.ExecuteTemplate(w, "question_create.html", data); err != nil {
		http.Error(w, "template error: "+err.Error(), http.StatusInternalServerError)
	}
}

// HandleCreateQuestion handles POST /instructor/question-bank/new (HTMX)
func (h *Handler) HandleCreateQuestion(w http.ResponseWriter, r *http.Request) {
	claims := middleware.ClaimsFromContext(r.Context())
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}

	maxScore, _ := strconv.ParseFloat(r.FormValue("max_score"), 64)
	if maxScore <= 0 {
		maxScore = 1.0
	}
	isPublic := r.FormValue("is_public") == "on"

	input := CreateQuestionInput{
		QuestionType: QuestionType(r.FormValue("question_type")),
		Title:        r.FormValue("title"),
		Body:         r.FormValue("body"),
		Difficulty:   Difficulty(r.FormValue("difficulty")),
		MaxScore:     maxScore,
		IsPublic:     isPublic,
	}

	if hint := r.FormValue("hint"); hint != "" {
		input.Hint = &hint
	}
	if explanation := r.FormValue("explanation"); explanation != "" {
		input.Explanation = &explanation
	}
	if catStr := r.FormValue("category_id"); catStr != "" {
		catID, err := uuid.Parse(catStr)
		if err == nil {
			input.CategoryID = &catID
		}
	}

	// Parse options for MCQ / multiple_answer / true_false
	switch input.QuestionType {
	case TypeMCQ, TypeMultipleAnswer, TypeTrueFalse:
		bodies := r.Form["option_body[]"]
		corrects := r.Form["option_correct[]"]
		correctSet := make(map[string]bool)
		for _, c := range corrects {
			correctSet[c] = true
		}
		for i, body := range bodies {
			if body == "" {
				continue
			}
			input.Options = append(input.Options, CreateOptionInput{
				Body:      body,
				IsCorrect: correctSet[strconv.Itoa(i)],
				Position:  i,
			})
		}
	}

	// Parse tags
	if tagsRaw := r.FormValue("tags"); tagsRaw != "" {
		for _, t := range splitTags(tagsRaw) {
			input.Tags = append(input.Tags, t)
		}
	}

	q, err := h.svc.Create(r.Context(), claims.UserID, input)
	if err != nil {
		data := map[string]any{"Error": "Failed to save question: " + err.Error()}
		_ = h.tmpl.ExecuteTemplate(w, "partials/form_error.html", data)
		return
	}

	// HTMX: redirect to question bank with success
	w.Header().Set("HX-Redirect", "/instructor/question-bank?created="+q.ID.String())
	w.WriteHeader(http.StatusOK)
}

// ShowEditQuestion renders GET /instructor/question-bank/{id}/edit
func (h *Handler) ShowEditQuestion(w http.ResponseWriter, r *http.Request) {
	claims := middleware.ClaimsFromContext(r.Context())
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		http.Error(w, "invalid id", http.StatusBadRequest)
		return
	}

	q, err := h.svc.Get(r.Context(), id)
	if err == ErrNotFound {
		http.NotFound(w, r)
		return
	}

	categories, _ := h.svc.ListCategories(r.Context(), nil)

	data := map[string]any{
		"PageName":      "question-bank",
		"PageTitle":     "Edit Question",
		"Question":      q,
		"Categories":    categories,
		"QuestionTypes": AllQuestionTypes(),
		"Difficulties":  AllDifficulties(),
		"User": map[string]any{
			"FullName": claims.Username,
			"Email":    claims.Email,
			"Role":     string(claims.Role),
		},
	}
	if err := h.tmpl.ExecuteTemplate(w, "question_create.html", data); err != nil {
		http.Error(w, "template error: "+err.Error(), http.StatusInternalServerError)
	}
}

// PartialQuestionTypeForm returns the dynamic form section for a given question type (HTMX swap).
func (h *Handler) PartialQuestionTypeForm(w http.ResponseWriter, r *http.Request) {
	qType := QuestionType(chi.URLParam(r, "type"))
	templateName := questionTypeTemplateName(qType)

	_ = h.tmpl.ExecuteTemplate(w, templateName, map[string]any{
		"Type": qType,
	})
}

// PartialQuestionsList returns the question list partial for HTMX filtering.
func (h *Handler) PartialQuestionsList(w http.ResponseWriter, r *http.Request) {
	claims := middleware.ClaimsFromContext(r.Context())
	q := r.URL.Query()

	page, _ := strconv.Atoi(q.Get("page"))
	filter := ListQuestionsFilter{
		Search:    q.Get("q"),
		Page:      page,
		PageSize:  20,
		CreatedBy: &claims.UserID,
	}
	if qt := q.Get("type"); qt != "" {
		t := QuestionType(qt)
		filter.QuestionType = &t
	}
	if d := q.Get("difficulty"); d != "" {
		diff := Difficulty(d)
		filter.Difficulty = &diff
	}

	result, _ := h.svc.List(r.Context(), filter)
	_ = h.tmpl.ExecuteTemplate(w, "partials/questions_list.html", map[string]any{
		"Questions":  result.Questions,
		"TotalCount": result.TotalCount,
	})
}

// ─────────────────────────────────────────────────────────────────────────────
// Helpers
// ─────────────────────────────────────────────────────────────────────────────

func questionTypeTemplateName(t QuestionType) string {
	names := map[QuestionType]string{
		TypeMCQ:            "partials/qtype_mcq.html",
		TypeMultipleAnswer: "partials/qtype_multiple_answer.html",
		TypeTrueFalse:      "partials/qtype_true_false.html",
		TypeShortAnswer:    "partials/qtype_short_answer.html",
		TypeEssay:          "partials/qtype_essay.html",
		TypeCoding:         "partials/qtype_coding.html",
		TypeFillBlank:      "partials/qtype_fill_blank.html",
	}
	if n, ok := names[t]; ok {
		return n
	}
	return "partials/qtype_mcq.html"
}

func splitTags(raw string) []string {
	var tags []string
	for _, t := range splitComma(raw) {
		t = trimSpace(t)
		if t != "" {
			tags = append(tags, t)
		}
	}
	return tags
}

func splitComma(s string) []string {
	var parts []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == ',' {
			parts = append(parts, s[start:i])
			start = i + 1
		}
	}
	parts = append(parts, s[start:])
	return parts
}

func trimSpace(s string) string {
	start, end := 0, len(s)
	for start < end && (s[start] == ' ' || s[start] == '\t' || s[start] == '\n') {
		start++
	}
	for end > start && (s[end-1] == ' ' || s[end-1] == '\t' || s[end-1] == '\n') {
		end--
	}
	return s[start:end]
}
