package sandbox

import (
	"github.com/iassist/lms/pkg/render"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/iassist/lms/internal/auth"
	"github.com/iassist/lms/internal/middleware"
	"github.com/iassist/lms/pkg/response"
)

// Handler handles HTTP for the coding sandbox.
type Handler struct {
	svc  Service
	tmpl render.Template
}

// NewHandler creates a new sandbox Handler.
func NewHandler(svc Service, tmpl render.Template) *Handler {
	return &Handler{svc: svc, tmpl: tmpl}
}

// ── UI Handlers ───────────────────────────────────────────────────────────────

// ShowCodingLab — GET /coding-lab
// Standalone code playground for any logged-in user.
func (h *Handler) ShowCodingLab(w http.ResponseWriter, r *http.Request) {
	claims := middleware.ClaimsFromContext(r.Context())

	lang := Language(r.URL.Query().Get("lang"))
	if _, ok := GetLanguageInfo(lang); !ok {
		lang = LangPython
	}
	li, _ := GetLanguageInfo(lang)

	_ = h.tmpl.ExecuteTemplate(w, "coding_lab.html", pageData(claims, "coding-lab", "Coding Lab", map[string]any{
		"Languages":    SupportedLanguages,
		"ActiveLang":   li,
		"StarterCode":  starterCode(lang),
	}))
}

// ShowCodingProblem — GET /coding/problem/{questionID}
// Problem view with editor and test cases (used from quiz or standalone).
func (h *Handler) ShowCodingProblem(w http.ResponseWriter, r *http.Request) {
	claims := middleware.ClaimsFromContext(r.Context())
	questionID, err := uuid.Parse(chi.URLParam(r, "questionID"))
	if err != nil {
		http.Error(w, "invalid question id", http.StatusBadRequest)
		return
	}

	lang := Language(r.URL.Query().Get("lang"))
	if _, ok := GetLanguageInfo(lang); !ok {
		lang = LangPython
	}
	li, _ := GetLanguageInfo(lang)

	// Load previous best submission code (if any)
	prevCode := starterCode(lang)
	if best, err := h.svc.GetBestSubmission(r.Context(), claims.UserID, questionID); err == nil && best != nil {
		if Language(best.Language) == lang {
			prevCode = best.SourceCode
		}
	}

	// Load submission history
	subs, _ := h.svc.ListSubmissions(r.Context(), claims.UserID, &questionID)

	_ = h.tmpl.ExecuteTemplate(w, "coding_problem.html", pageData(claims, "coding-lab", "Problem", map[string]any{
		"QuestionID":  questionID.String(),
		"Languages":   SupportedLanguages,
		"ActiveLang":  li,
		"StarterCode": prevCode,
		"Submissions": subs,
	}))
}

// ShowMySubmissions — GET /coding/submissions
// Lists all submissions for the logged-in user.
func (h *Handler) ShowMySubmissions(w http.ResponseWriter, r *http.Request) {
	claims := middleware.ClaimsFromContext(r.Context())

	subs, _ := h.svc.ListSubmissions(r.Context(), claims.UserID, nil)

	_ = h.tmpl.ExecuteTemplate(w, "coding_submissions.html", pageData(claims, "coding-lab", "My Submissions", map[string]any{
		"Submissions": subs,
	}))
}

// ── HTMX Action Handlers ──────────────────────────────────────────────────────

// HandleRunCode — POST /coding/run
// Runs code immediately (playground / test run). Returns execution_result partial.
func (h *Handler) HandleRunCode(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	lang := Language(r.FormValue("language"))
	if _, ok := GetLanguageInfo(lang); !ok {
		lang = LangPython
	}

	req := RunRequest{
		Language:   lang,
		SourceCode: r.FormValue("source_code"),
		Stdin:      r.FormValue("stdin"),
	}

	resp, err := h.svc.RunCode(r.Context(), req)
	if err != nil {
		resp = &RunResponse{
			Status: StatusInternalError,
			Stderr: err.Error(),
		}
	}

	_ = h.tmpl.ExecuteTemplate(w, "partials/execution_result.html", map[string]any{
		"Response": resp,
		"Lang":     lang,
	})
}

// HandleSubmitCode — POST /coding/submit
// Persists a submission and runs against test cases. Returns test_results partial.
func (h *Handler) HandleSubmitCode(w http.ResponseWriter, r *http.Request) {
	claims := middleware.ClaimsFromContext(r.Context())

	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	lang := Language(r.FormValue("language"))
	if _, ok := GetLanguageInfo(lang); !ok {
		lang = LangPython
	}

	in := CreateSubmissionInput{
		UserID:     claims.UserID,
		Language:   lang,
		SourceCode: r.FormValue("source_code"),
	}

	// Optional question/attempt links
	if qidStr := r.FormValue("question_id"); qidStr != "" {
		if qid, err := uuid.Parse(qidStr); err == nil {
			in.QuestionID = &qid
		}
	}

	// Parse inline test cases from form (JSON array or empty)
	testCases := parseTestCases(r.FormValue("test_cases"))

	detail, err := h.svc.SubmitCode(r.Context(), in, testCases)
	if err != nil {
		_ = h.tmpl.ExecuteTemplate(w, "partials/form_error.html", map[string]any{"Error": err.Error()})
		return
	}

	w.Header().Set("HX-Trigger", buildToast(detail.Submission.Status))

	_ = h.tmpl.ExecuteTemplate(w, "partials/test_results.html", map[string]any{
		"Detail": detail,
		"Lang":   lang,
	})
}

// HandleGetSubmission — GET /coding/submissions/{id}
// Returns full detail partial for one submission.
func (h *Handler) HandleGetSubmission(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		http.Error(w, "invalid id", http.StatusBadRequest)
		return
	}

	detail, err := h.svc.GetSubmission(r.Context(), id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}

	_ = h.tmpl.ExecuteTemplate(w, "partials/submission_detail.html", map[string]any{
		"Detail": detail,
	})
}

// ── REST API handlers ─────────────────────────────────────────────────────────

// APIRun — POST /api/v1/sandbox/run
// JSON-based code execution endpoint.
func (h *Handler) APIRun(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Language   string `json:"language"`
		SourceCode string `json:"source_code"`
		Stdin      string `json:"stdin"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		response.Error(w, http.StatusBadRequest, "invalid JSON")
		return
	}

	runReq := RunRequest{
		Language:   Language(req.Language),
		SourceCode: req.SourceCode,
		Stdin:      req.Stdin,
	}

	resp, err := h.svc.RunCode(r.Context(), runReq)
	if err != nil {
		response.Error(w, http.StatusInternalServerError, err.Error())
		return
	}
	response.JSON(w, http.StatusOK, resp)
}

// APISubmit — POST /api/v1/sandbox/submit
// JSON-based code submission with optional test cases.
func (h *Handler) APISubmit(w http.ResponseWriter, r *http.Request) {
	claims := middleware.ClaimsFromContext(r.Context())

	var req struct {
		Language   string     `json:"language"`
		SourceCode string     `json:"source_code"`
		QuestionID *string    `json:"question_id"`
		MaxScore   float64    `json:"max_score"`
		TestCases  []TestCase `json:"test_cases"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		response.Error(w, http.StatusBadRequest, "invalid JSON")
		return
	}

	in := CreateSubmissionInput{
		UserID:     claims.UserID,
		Language:   Language(req.Language),
		SourceCode: req.SourceCode,
		MaxScore:   req.MaxScore,
	}
	if req.QuestionID != nil {
		if qid, err := uuid.Parse(*req.QuestionID); err == nil {
			in.QuestionID = &qid
		}
	}

	detail, err := h.svc.SubmitCode(r.Context(), in, req.TestCases)
	if err != nil {
		response.Error(w, http.StatusInternalServerError, err.Error())
		return
	}
	response.JSON(w, http.StatusCreated, detail)
}

// APIGetSubmission — GET /api/v1/sandbox/submissions/{id}
func (h *Handler) APIGetSubmission(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		response.Error(w, http.StatusBadRequest, "invalid id")
		return
	}
	detail, err := h.svc.GetSubmission(r.Context(), id)
	if err != nil {
		response.Error(w, http.StatusNotFound, "not found")
		return
	}
	response.JSON(w, http.StatusOK, detail)
}

// APIListSubmissions — GET /api/v1/sandbox/submissions
func (h *Handler) APIListSubmissions(w http.ResponseWriter, r *http.Request) {
	claims := middleware.ClaimsFromContext(r.Context())

	var questionID *uuid.UUID
	if qidStr := r.URL.Query().Get("question_id"); qidStr != "" {
		if qid, err := uuid.Parse(qidStr); err == nil {
			questionID = &qid
		}
	}

	subs, err := h.svc.ListSubmissions(r.Context(), claims.UserID, questionID)
	if err != nil {
		response.Error(w, http.StatusInternalServerError, err.Error())
		return
	}
	response.JSON(w, http.StatusOK, map[string]any{"submissions": subs})
}

// APILanguages — GET /api/v1/sandbox/languages
func (h *Handler) APILanguages(w http.ResponseWriter, r *http.Request) {
	response.JSON(w, http.StatusOK, map[string]any{
		"languages": h.svc.SupportedLanguages(),
	})
}

// ── Helpers ───────────────────────────────────────────────────────────────────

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

// parseTestCases decodes a JSON array of test cases from a form field.
func parseTestCases(raw string) []TestCase {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var tcs []TestCase
	_ = json.Unmarshal([]byte(raw), &tcs)
	for i := range tcs {
		tcs[i].Index = i
	}
	return tcs
}

// buildToast constructs the HX-Trigger header value for a submission status.
func buildToast(status ExecutionStatus) string {
	var msg, kind string
	switch status {
	case StatusAccepted:
		msg, kind = "All test cases passed!", "success"
	case StatusWrongAnswer:
		msg, kind = "Wrong answer on some test cases", "warning"
	case StatusCompileError:
		msg, kind = "Compilation failed", "error"
	case StatusTimeLimitExceeded:
		msg, kind = "Time limit exceeded", "error"
	default:
		msg, kind = status.Label(), "info"
	}
	return `{"showToast":{"message":"` + msg + `","type":"` + kind + `"}}`
}

// starterCode returns language-specific starter templates.
func starterCode(lang Language) string {
	starters := map[Language]string{
		LangPython: `# Write your solution here
def solution():
    # Read input
    n = int(input())
    print(n)

solution()
`,
		LangJavaScript: `// Write your solution here
const readline = require('readline');
const rl = readline.createInterface({ input: process.stdin });

const lines = [];
rl.on('line', line => lines.push(line));
rl.on('close', () => {
    const n = parseInt(lines[0]);
    console.log(n);
});
`,
		LangGo: `package main

import (
	"bufio"
	"fmt"
	"os"
)

func main() {
	reader := bufio.NewReader(os.Stdin)
	var n int
	fmt.Fscan(reader, &n)
	fmt.Println(n)
}
`,
		LangJava: `import java.util.Scanner;

public class Main {
    public static void main(String[] args) {
        Scanner sc = new Scanner(System.in);
        int n = sc.nextInt();
        System.out.println(n);
    }
}
`,
		LangCPP: `#include <bits/stdc++.h>
using namespace std;

int main() {
    ios::sync_with_stdio(false);
    cin.tie(nullptr);

    int n;
    cin >> n;
    cout << n << "\n";
    return 0;
}
`,
		LangC: `#include <stdio.h>

int main() {
    int n;
    scanf("%d", &n);
    printf("%d\n", n);
    return 0;
}
`,
		LangRust: `use std::io::{self, BufRead};

fn main() {
    let stdin = io::stdin();
    let line = stdin.lock().lines().next().unwrap().unwrap();
    let n: i64 = line.trim().parse().unwrap();
    println!("{}", n);
}
`,
		LangBash: `#!/bin/bash
read n
echo $n
`,
		LangTypeScript: `import * as readline from 'readline';

const rl = readline.createInterface({ input: process.stdin });
const lines: string[] = [];
rl.on('line', (line) => lines.push(line));
rl.on('close', () => {
    const n = parseInt(lines[0]);
    console.log(n);
});
`,
	}

	if code, ok := starters[lang]; ok {
		return code
	}
	return "// Write your solution here\n"
}
