package quiz

import (
	"github.com/iassist/lms/pkg/render"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/iassist/lms/internal/auth"
	"github.com/iassist/lms/internal/domain/question"
	"github.com/iassist/lms/internal/middleware"
	"github.com/iassist/lms/pkg/response"
)

type Handler struct {
	svc          Service
	questionSvc  question.Service
	tmpl         render.Template
}

func NewHandler(svc Service, questionSvc question.Service, tmpl render.Template) *Handler {
	return &Handler{svc: svc, questionSvc: questionSvc, tmpl: tmpl}
}

// ── Instructor UI handlers ─────────────────────────────────────────────────────

// ShowQuizList — instructor quiz management page.
func (h *Handler) ShowQuizList(w http.ResponseWriter, r *http.Request) {
	claims := mustClaims(r)
	courseID := parseOptionalUUID(r.URL.Query().Get("course_id"))

	f := ListQuizzesFilter{CourseID: courseID, PerPage: 50, Page: 1}
	result, err := h.svc.List(r.Context(), f)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	_ = h.tmpl.ExecuteTemplate(w, "quiz_list.html", pageData(claims, "quiz-list", "Quizzes", map[string]any{
		"Quizzes":    result.Quizzes,
		"TotalCount": result.TotalCount,
	}))
}

// ShowCreateQuiz — quiz builder page (new).
func (h *Handler) ShowCreateQuiz(w http.ResponseWriter, r *http.Request) {
	claims := mustClaims(r)
	courseID := r.URL.Query().Get("course_id")

	data := pageData(claims, "quiz-create", "New Quiz", map[string]any{
		"CourseID":    courseID,
		"ShowResults": []string{"immediate", "after_due", "never"},
	})
	_ = h.tmpl.ExecuteTemplate(w, "quiz_create.html", data)
}

// HandleCreateQuiz — POST handler to create a new quiz.
func (h *Handler) HandleCreateQuiz(w http.ResponseWriter, r *http.Request) {
	claims := mustClaims(r)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	in := CreateQuizInput{
		Title:            r.FormValue("title"),
		Description:      r.FormValue("description"),
		Instructions:     r.FormValue("instructions"),
		TimeLimitMins:    parseInt(r.FormValue("time_limit_mins")),
		MaxAttempts:      parseInt(r.FormValue("max_attempts")),
		PassScore:        parseFloat(r.FormValue("pass_score")),
		ShuffleQuestions: r.FormValue("shuffle_questions") == "1",
		ShuffleOptions:   r.FormValue("shuffle_options") == "1",
		AllowReview:      r.FormValue("allow_review") == "1",
		ShowResults:      ShowResults(r.FormValue("show_results")),
		CreatedBy:        claims.UserID,
	}
	if courseIDStr := r.FormValue("course_id"); courseIDStr != "" {
		id, _ := uuid.Parse(courseIDStr)
		in.CourseID = &id
	}

	quiz, err := h.svc.Create(r.Context(), in)
	if err != nil {
		_ = h.tmpl.ExecuteTemplate(w, "partials/form_error.html", map[string]any{"Error": err.Error()})
		return
	}

	w.Header().Set("HX-Redirect", "/instructor/quizzes/"+quiz.ID.String()+"/edit")
}

// ShowEditQuiz — quiz builder page (existing quiz).
func (h *Handler) ShowEditQuiz(w http.ResponseWriter, r *http.Request) {
	claims := mustClaims(r)
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		http.Error(w, "invalid id", http.StatusBadRequest)
		return
	}

	quiz, err := h.svc.Get(r.Context(), id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}

	qResult, _ := h.questionSvc.List(r.Context(), question.ListQuestionsFilter{})

	data := pageData(claims, "quiz-edit", "Edit Quiz", map[string]any{
		"Quiz":          quiz,
		"BankQuestions": qResult.Questions,
		"ShowResults":   []string{"immediate", "after_due", "never"},
	})
	_ = h.tmpl.ExecuteTemplate(w, "quiz_edit.html", data)
}

// HandleUpdateQuiz — PATCH for quiz settings.
func (h *Handler) HandleUpdateQuiz(w http.ResponseWriter, r *http.Request) {
	claims := mustClaims(r)
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		http.Error(w, "invalid id", http.StatusBadRequest)
		return
	}

	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	in := UpdateQuizInput{}
	if v := r.FormValue("title"); v != "" {
		in.Title = &v
	}
	if v := r.FormValue("description"); v != "" {
		in.Description = &v
	}
	if v := r.FormValue("instructions"); v != "" {
		in.Instructions = &v
	}
	if v := r.FormValue("time_limit_mins"); v != "" {
		n := parseInt(v)
		in.TimeLimitMins = &n
	}
	if v := r.FormValue("max_attempts"); v != "" {
		n := parseInt(v)
		in.MaxAttempts = &n
	}
	if v := r.FormValue("pass_score"); v != "" {
		f := parseFloat(v)
		in.PassScore = &f
	}
	if v := r.FormValue("show_results"); v != "" {
		sr := ShowResults(v)
		in.ShowResults = &sr
	}
	shuffle := r.FormValue("shuffle_questions") == "1"
	in.ShuffleQuestions = &shuffle
	shuffleOpts := r.FormValue("shuffle_options") == "1"
	in.ShuffleOptions = &shuffleOpts
	review := r.FormValue("allow_review") == "1"
	in.AllowReview = &review

	if _, err := h.svc.Update(r.Context(), id, in, claims.UserID); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("HX-Trigger", `{"showToast":{"message":"Quiz saved","type":"success"}}`)
	w.WriteHeader(http.StatusOK)
}

// HandlePublishQuiz — publish a quiz.
func (h *Handler) HandlePublishQuiz(w http.ResponseWriter, r *http.Request) {
	claims := mustClaims(r)
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		http.Error(w, "invalid id", http.StatusBadRequest)
		return
	}

	if _, err := h.svc.Publish(r.Context(), id, claims.UserID); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("HX-Redirect", "/instructor/quizzes/"+id.String()+"/edit")
}

// PartialAddQuestion — HTMX: add a question from the bank to the quiz.
func (h *Handler) PartialAddQuestion(w http.ResponseWriter, r *http.Request) {
	claims := mustClaims(r)
	quizID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		http.Error(w, "invalid quiz id", http.StatusBadRequest)
		return
	}

	questionIDStr := r.URL.Query().Get("question_id")
	questionID, err := uuid.Parse(questionIDStr)
	if err != nil {
		http.Error(w, "invalid question_id", http.StatusBadRequest)
		return
	}

	qq, err := h.svc.AddQuestion(r.Context(), quizID, AddQuestionInput{QuestionID: questionID}, claims.UserID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	_ = h.tmpl.ExecuteTemplate(w, "partials/quiz_question_row.html", qq)
}

// PartialRemoveQuestion — HTMX: remove question from quiz.
func (h *Handler) PartialRemoveQuestion(w http.ResponseWriter, r *http.Request) {
	claims := mustClaims(r)
	quizID, _ := uuid.Parse(chi.URLParam(r, "id"))
	questionID, _ := uuid.Parse(chi.URLParam(r, "qid"))

	if err := h.svc.RemoveQuestion(r.Context(), quizID, questionID, claims.UserID); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	// Return empty body — HTMX will swap the row out
	w.WriteHeader(http.StatusOK)
}

// PartialReorderQuestions — HTMX: reorder from SortableJS POST.
func (h *Handler) PartialReorderQuestions(w http.ResponseWriter, r *http.Request) {
	claims := mustClaims(r)
	quizID, _ := uuid.Parse(chi.URLParam(r, "id"))

	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	var ids []uuid.UUID
	for _, s := range r.Form["question_ids[]"] {
		id, err := uuid.Parse(s)
		if err == nil {
			ids = append(ids, id)
		}
	}

	if err := h.svc.ReorderQuestions(r.Context(), quizID, ReorderQuestionsInput{QuestionIDs: ids}, claims.UserID); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusOK)
}

// ── Student UI handlers ────────────────────────────────────────────────────────

// ShowQuizTake — the student quiz-taking page.
func (h *Handler) ShowQuizTake(w http.ResponseWriter, r *http.Request) {
	claims := mustClaims(r)
	quizID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		http.Error(w, "invalid quiz id", http.StatusBadRequest)
		return
	}

	attempt, err := h.svc.StartAttempt(r.Context(), quizID, claims.UserID)
	if err != nil {
		switch err {
		case ErrNoAttemptsLeft:
			http.Error(w, "No attempts remaining for this quiz.", http.StatusForbidden)
		case ErrQuizNotPublished:
			http.Error(w, "This quiz is not available.", http.StatusForbidden)
		default:
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
		return
	}

	quiz, err := h.svc.Get(r.Context(), quizID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	// Apply shuffle
	questions := quiz.Questions
	if quiz.ShuffleQuestions {
		questions = shuffleQuestions(questions)
	}

	// Load full question details (options) from question bank
	type TakeQuestion struct {
		QuizQuestion
		Question *question.Question
	}
	var takeQuestions []TakeQuestion
	for _, qq := range questions {
		q, err := h.questionSvc.Get(r.Context(), qq.QuestionID)
		if err == nil {
			if quiz.ShuffleOptions && len(q.Options) > 0 {
				shuffledOpts := make([]question.Option, len(q.Options))
				copy(shuffledOpts, q.Options)
				// Simple Fisher-Yates via index
				for i := len(shuffledOpts) - 1; i > 0; i-- {
					j := int(time.Now().UnixNano()) % (i + 1)
					shuffledOpts[i], shuffledOpts[j] = shuffledOpts[j], shuffledOpts[i]
				}
				q.Options = shuffledOpts
			}
			takeQuestions = append(takeQuestions, TakeQuestion{QuizQuestion: qq, Question: q})
		}
	}

	// Build existing response map
	responses, _ := h.svc.GetAttempt(r.Context(), attempt.ID)
	respMap := map[string]AttemptResponse{}
	if responses != nil {
		for _, resp := range responses.Responses {
			respMap[resp.QuestionID.String()] = resp
		}
	}

	var remainSecs *int
	if attempt.ExpiresAt != nil {
		rem := int(time.Until(*attempt.ExpiresAt).Seconds())
		remainSecs = &rem
	}

	data := pageData(claims, "quiz-take", quiz.Title, map[string]any{
		"Quiz":          quiz,
		"Attempt":       attempt,
		"TakeQuestions": takeQuestions,
		"ResponseMap":   respMap,
		"RemainSecs":    remainSecs,
		"TotalCount":    len(takeQuestions),
	})
	_ = h.tmpl.ExecuteTemplate(w, "quiz_take.html", data)
}

// HandleSaveResponse — HTMX: auto-save a single response.
func (h *Handler) HandleSaveResponse(w http.ResponseWriter, r *http.Request) {
	claims := mustClaims(r)
	attemptID, err := uuid.Parse(chi.URLParam(r, "attemptID"))
	if err != nil {
		http.Error(w, "invalid attempt id", http.StatusBadRequest)
		return
	}

	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	questionID, _ := uuid.Parse(r.FormValue("question_id"))
	in := SubmitResponseInput{
		AttemptID:       attemptID,
		QuestionID:      questionID,
		ResponseText:    r.FormValue("response_text"),
		SelectedOptions: r.Form["selected_options[]"],
	}

	if _, err := h.svc.SaveResponse(r.Context(), in, claims.UserID); err != nil {
		w.Header().Set("HX-Trigger", `{"showToast":{"message":"Failed to save answer","type":"error"}}`)
		return
	}

	// Return tiny save indicator
	w.Header().Set("Content-Type", "text/html")
	w.Write([]byte(`<span class="text-xs text-emerald-500 animate-pulse" id="save-indicator">Saved ✓</span>`))
}

// HandleSubmitAttempt — submit entire quiz attempt.
func (h *Handler) HandleSubmitAttempt(w http.ResponseWriter, r *http.Request) {
	claims := mustClaims(r)
	attemptID, err := uuid.Parse(chi.URLParam(r, "attemptID"))
	if err != nil {
		http.Error(w, "invalid attempt id", http.StatusBadRequest)
		return
	}

	timeSpent := parseInt(r.FormValue("time_spent"))

	result, err := h.svc.SubmitAttempt(r.Context(), SubmitAttemptInput{
		AttemptID: attemptID,
		UserID:    claims.UserID,
		TimeSpent: timeSpent,
	})
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	w.Header().Set("HX-Redirect", "/quiz/"+attemptID.String()+"/results")
	_ = result
}

// ShowQuizResults — student results page after submission.
func (h *Handler) ShowQuizResults(w http.ResponseWriter, r *http.Request) {
	claims := mustClaims(r)
	attemptID, err := uuid.Parse(chi.URLParam(r, "attemptID"))
	if err != nil {
		http.Error(w, "invalid attempt id", http.StatusBadRequest)
		return
	}

	attempt, err := h.svc.GetAttempt(r.Context(), attemptID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}

	quiz, err := h.svc.Get(r.Context(), attempt.QuizID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	// Build rich response review — match attempt responses with question details
	type ReviewItem struct {
		QuizQuestion
		Question *question.Question
		Response *AttemptResponse
	}

	var reviewItems []ReviewItem
	respMap := map[uuid.UUID]AttemptResponse{}
	for _, resp := range attempt.Responses {
		respMap[resp.QuestionID] = resp
	}

	for _, qq := range quiz.Questions {
		q, _ := h.questionSvc.Get(r.Context(), qq.QuestionID)
		var resp *AttemptResponse
		if r2, ok := respMap[qq.QuestionID]; ok {
			resp = &r2
		}
		reviewItems = append(reviewItems, ReviewItem{QuizQuestion: qq, Question: q, Response: resp})
	}

	pct := 0.0
	if attempt.MaxScore > 0 {
		pct = (attempt.Score / attempt.MaxScore) * 100
	}

	data := pageData(claims, "quiz-results", "Quiz Results", map[string]any{
		"Quiz":        quiz,
		"Attempt":     attempt,
		"ReviewItems": reviewItems,
		"Percentage":  pct,
		"ShowReview":  quiz.AllowReview && (quiz.ShowResults == ShowImmediate || attempt.Status == AttemptGraded),
	})
	_ = h.tmpl.ExecuteTemplate(w, "quiz_results.html", data)
}

// ShowInstructorAttempts — instructor view of all attempts for a quiz.
func (h *Handler) ShowInstructorAttempts(w http.ResponseWriter, r *http.Request) {
	claims := mustClaims(r)
	quizID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		http.Error(w, "invalid quiz id", http.StatusBadRequest)
		return
	}

	quiz, err := h.svc.Get(r.Context(), quizID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}

	attempts, err := h.svc.ListAttempts(r.Context(), ListAttemptsFilter{QuizID: &quizID, PerPage: 100})
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	data := pageData(claims, "quiz-attempts", "Quiz Attempts", map[string]any{
		"Quiz":     quiz,
		"Attempts": attempts,
	})
	_ = h.tmpl.ExecuteTemplate(w, "quiz_attempts.html", data)
}

// ── REST API handlers ──────────────────────────────────────────────────────────

func (h *Handler) APICreateQuiz(w http.ResponseWriter, r *http.Request) {
	claims := mustClaims(r)
	var in CreateQuizInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		response.Error(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	in.CreatedBy = claims.UserID
	q, err := h.svc.Create(r.Context(), in)
	if err != nil {
		response.Error(w, http.StatusInternalServerError, err.Error())
		return
	}
	response.JSON(w, http.StatusCreated, q)
}

func (h *Handler) APIGetQuiz(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		response.Error(w, http.StatusBadRequest, "invalid id")
		return
	}
	q, err := h.svc.Get(r.Context(), id)
	if err != nil {
		response.Error(w, http.StatusNotFound, err.Error())
		return
	}
	response.JSON(w, http.StatusOK, q)
}

func (h *Handler) APIUpdateQuiz(w http.ResponseWriter, r *http.Request) {
	claims := mustClaims(r)
	id, _ := uuid.Parse(chi.URLParam(r, "id"))
	var in UpdateQuizInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		response.Error(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	q, err := h.svc.Update(r.Context(), id, in, claims.UserID)
	if err != nil {
		response.Error(w, http.StatusBadRequest, err.Error())
		return
	}
	response.JSON(w, http.StatusOK, q)
}

func (h *Handler) APIDeleteQuiz(w http.ResponseWriter, r *http.Request) {
	claims := mustClaims(r)
	id, _ := uuid.Parse(chi.URLParam(r, "id"))
	if err := h.svc.Delete(r.Context(), id, claims.UserID); err != nil {
		response.Error(w, http.StatusBadRequest, err.Error())
		return
	}
	response.JSON(w, http.StatusOK, map[string]string{"deleted": id.String()})
}

func (h *Handler) APIListQuizzes(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := ListQuizzesFilter{
		Search:  q.Get("search"),
		PerPage: 20, Page: 1,
	}
	if courseIDStr := q.Get("course_id"); courseIDStr != "" {
		id, _ := uuid.Parse(courseIDStr)
		f.CourseID = &id
	}
	result, err := h.svc.List(r.Context(), f)
	if err != nil {
		response.Error(w, http.StatusInternalServerError, err.Error())
		return
	}
	response.JSON(w, http.StatusOK, result)
}

func (h *Handler) APIAddQuestion(w http.ResponseWriter, r *http.Request) {
	claims := mustClaims(r)
	quizID, _ := uuid.Parse(chi.URLParam(r, "id"))
	var in AddQuestionInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		response.Error(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	qq, err := h.svc.AddQuestion(r.Context(), quizID, in, claims.UserID)
	if err != nil {
		response.Error(w, http.StatusBadRequest, err.Error())
		return
	}
	response.JSON(w, http.StatusCreated, qq)
}

func (h *Handler) APIRemoveQuestion(w http.ResponseWriter, r *http.Request) {
	claims := mustClaims(r)
	quizID, _ := uuid.Parse(chi.URLParam(r, "id"))
	questionID, _ := uuid.Parse(chi.URLParam(r, "qid"))
	if err := h.svc.RemoveQuestion(r.Context(), quizID, questionID, claims.UserID); err != nil {
		response.Error(w, http.StatusBadRequest, err.Error())
		return
	}
	response.JSON(w, http.StatusOK, map[string]string{"removed": questionID.String()})
}

func (h *Handler) APIStartAttempt(w http.ResponseWriter, r *http.Request) {
	claims := mustClaims(r)
	quizID, _ := uuid.Parse(chi.URLParam(r, "id"))
	attempt, err := h.svc.StartAttempt(r.Context(), quizID, claims.UserID)
	if err != nil {
		status := http.StatusInternalServerError
		if err == ErrNoAttemptsLeft  { status = http.StatusForbidden }
		if err == ErrQuizNotPublished { status = http.StatusForbidden }
		response.Error(w, status, err.Error())
		return
	}
	response.JSON(w, http.StatusCreated, attempt)
}

func (h *Handler) APISubmitAttempt(w http.ResponseWriter, r *http.Request) {
	claims := mustClaims(r)
	attemptID, _ := uuid.Parse(chi.URLParam(r, "attemptID"))
	var in SubmitAttemptInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		response.Error(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	in.AttemptID = attemptID
	in.UserID = claims.UserID
	result, err := h.svc.SubmitAttempt(r.Context(), in)
	if err != nil {
		response.Error(w, http.StatusBadRequest, err.Error())
		return
	}
	response.JSON(w, http.StatusOK, result)
}

func (h *Handler) APISaveResponse(w http.ResponseWriter, r *http.Request) {
	claims := mustClaims(r)
	attemptID, _ := uuid.Parse(chi.URLParam(r, "attemptID"))
	var in SubmitResponseInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		response.Error(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	in.AttemptID = attemptID
	resp, err := h.svc.SaveResponse(r.Context(), in, claims.UserID)
	if err != nil {
		response.Error(w, http.StatusBadRequest, err.Error())
		return
	}
	response.JSON(w, http.StatusOK, resp)
}

func (h *Handler) APIGetAttempt(w http.ResponseWriter, r *http.Request) {
	claims := mustClaims(r)
	attemptID, _ := uuid.Parse(chi.URLParam(r, "attemptID"))
	attempt, err := h.svc.GetAttempt(r.Context(), attemptID)
	if err != nil {
		response.Error(w, http.StatusNotFound, err.Error())
		return
	}
	if attempt.UserID != claims.UserID {
		// Allow instructors/admins to view any attempt
		if !isInstructorOrAdmin(claims) {
			response.Error(w, http.StatusForbidden, "forbidden")
			return
		}
	}
	response.JSON(w, http.StatusOK, attempt)
}

func (h *Handler) APIListAttempts(w http.ResponseWriter, r *http.Request) {
	claims := mustClaims(r)
	quizID, _ := uuid.Parse(chi.URLParam(r, "id"))

	f := ListAttemptsFilter{QuizID: &quizID, PerPage: 100}
	if !isInstructorOrAdmin(claims) {
		f.UserID = &claims.UserID
	}

	attempts, err := h.svc.ListAttempts(r.Context(), f)
	if err != nil {
		response.Error(w, http.StatusInternalServerError, err.Error())
		return
	}
	response.JSON(w, http.StatusOK, map[string]any{"attempts": attempts})
}

// ── Helpers ───────────────────────────────────────────────────────────────────

func mustClaims(r *http.Request) *auth.Claims {
	return middleware.ClaimsFromContext(r.Context())
}

func isInstructorOrAdmin(c *auth.Claims) bool {
	return c != nil && (strings.EqualFold(string(c.Role), "instructor") ||
		strings.EqualFold(string(c.Role), "admin"))
}

func parseOptionalUUID(s string) *uuid.UUID {
	if s == "" {
		return nil
	}
	id, err := uuid.Parse(s)
	if err != nil {
		return nil
	}
	return &id
}

func parseInt(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

func parseFloat(s string) float64 {
	f, _ := strconv.ParseFloat(s, 64)
	return f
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
