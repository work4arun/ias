package sandbox

import (
	"time"

	"github.com/google/uuid"
)

// ── Language ──────────────────────────────────────────────────────────────────

// Language identifies a supported programming language.
type Language string

const (
	LangPython     Language = "python"
	LangJavaScript Language = "javascript"
	LangTypeScript Language = "typescript"
	LangGo         Language = "go"
	LangJava       Language = "java"
	LangCPP        Language = "cpp"
	LangC          Language = "c"
	LangRust       Language = "rust"
	LangBash       Language = "bash"
)

// LanguageInfo holds display metadata for a language.
type LanguageInfo struct {
	ID         Language
	Label      string
	Extension  string
	MonacoID   string // Monaco editor language ID
	Version    string
	IsCompiled bool
	Color      string // Tailwind color class
}

// SupportedLanguages is the full language catalogue.
var SupportedLanguages = []LanguageInfo{
	{LangPython, "Python 3", "py", "python", "3.11", false, "text-yellow-600"},
	{LangJavaScript, "JavaScript", "js", "javascript", "Node 20", false, "text-yellow-400"},
	{LangTypeScript, "TypeScript", "ts", "typescript", "5.x", false, "text-blue-500"},
	{LangGo, "Go", "go", "go", "1.23", true, "text-cyan-500"},
	{LangJava, "Java", "java", "java", "21", true, "text-orange-500"},
	{LangCPP, "C++", "cpp", "cpp", "17", true, "text-purple-500"},
	{LangC, "C", "c", "c", "17", true, "text-slate-500"},
	{LangRust, "Rust", "rs", "rust", "1.78", true, "text-orange-600"},
	{LangBash, "Bash", "sh", "shell", "5.x", false, "text-green-600"},
}

// GetLanguageInfo returns info for a given language, or a zero value if not found.
func GetLanguageInfo(lang Language) (LanguageInfo, bool) {
	for _, li := range SupportedLanguages {
		if li.ID == lang {
			return li, true
		}
	}
	return LanguageInfo{}, false
}

// ── Execution Status ──────────────────────────────────────────────────────────

// ExecutionStatus represents the outcome of a code run.
type ExecutionStatus string

const (
	StatusPending             ExecutionStatus = "pending"
	StatusRunning             ExecutionStatus = "running"
	StatusAccepted            ExecutionStatus = "accepted"
	StatusWrongAnswer         ExecutionStatus = "wrong_answer"
	StatusCompileError        ExecutionStatus = "compile_error"
	StatusRuntimeError        ExecutionStatus = "runtime_error"
	StatusTimeLimitExceeded   ExecutionStatus = "time_limit_exceeded"
	StatusMemoryLimitExceeded ExecutionStatus = "memory_limit_exceeded"
	StatusInternalError       ExecutionStatus = "internal_error"
)

// IsSuccess returns true if status is Accepted.
func (s ExecutionStatus) IsSuccess() bool { return s == StatusAccepted }

// Label returns a human-readable label.
func (s ExecutionStatus) Label() string {
	labels := map[ExecutionStatus]string{
		StatusPending:             "Pending",
		StatusRunning:             "Running",
		StatusAccepted:            "Accepted",
		StatusWrongAnswer:         "Wrong Answer",
		StatusCompileError:        "Compile Error",
		StatusRuntimeError:        "Runtime Error",
		StatusTimeLimitExceeded:   "Time Limit Exceeded",
		StatusMemoryLimitExceeded: "Memory Limit Exceeded",
		StatusInternalError:       "Internal Error",
	}
	if l, ok := labels[s]; ok {
		return l
	}
	return string(s)
}

// BadgeClass returns a Tailwind badge CSS class.
func (s ExecutionStatus) BadgeClass() string {
	switch s {
	case StatusAccepted:
		return "bg-emerald-100 text-emerald-700"
	case StatusWrongAnswer:
		return "bg-red-100 text-red-700"
	case StatusCompileError:
		return "bg-orange-100 text-orange-700"
	case StatusRuntimeError:
		return "bg-rose-100 text-rose-700"
	case StatusTimeLimitExceeded:
		return "bg-amber-100 text-amber-700"
	case StatusMemoryLimitExceeded:
		return "bg-violet-100 text-violet-700"
	case StatusRunning, StatusPending:
		return "bg-blue-100 text-blue-700"
	default:
		return "bg-slate-100 text-slate-600"
	}
}

// ── Run Request / Response ─────────────────────────────────────────────────────

// RunRequest is the input to a single code execution.
type RunRequest struct {
	Language      Language
	SourceCode    string
	Stdin         string
	TimeLimitMs   int64 // default 5000
	MemoryLimitKB int64 // default 262144 (256 MB)
}

// RunResponse is the raw output of a single code execution.
type RunResponse struct {
	Stdout        string
	Stderr        string
	CompileOutput string
	ExitCode      int
	TimeMs        int64
	MemoryKB      int64
	Status        ExecutionStatus
}

// ── TestCase ──────────────────────────────────────────────────────────────────

// TestCase is a single input/output pair used to grade code.
type TestCase struct {
	Index          int
	Input          string
	ExpectedOutput string
	Hidden         bool // hidden test cases not shown to students
}

// TestCaseResult is the result of running code against one TestCase.
type TestCaseResult struct {
	TestIndex      int
	Input          string
	ExpectedOutput string
	ActualOutput   string
	Passed         bool
	TimeMs         int64
	ErrorMessage   string
}

// ── Persisted Models ──────────────────────────────────────────────────────────

// CodeSubmission is a student's code submission stored in the DB.
type CodeSubmission struct {
	ID             uuid.UUID
	UserID         uuid.UUID
	QuestionID     *uuid.UUID
	QuizAttemptID  *uuid.UUID
	Language       Language
	SourceCode     string
	Status         ExecutionStatus
	Score          float64
	MaxScore       float64
	TestsPassed    int
	TestsTotal     int
	AttemptNumber  int
	SubmittedAt    time.Time
	GradedAt       *time.Time
}

// ExecutionResult is the stored execution output for a submission.
type ExecutionResult struct {
	ID            uuid.UUID
	SubmissionID  uuid.UUID
	Stdout        string
	Stderr        string
	CompileOutput string
	ExitCode      int
	TimeMs        int64
	MemoryKB      int64
	Status        ExecutionStatus
	ExecutedAt    time.Time
}

// SubmissionDetail combines a submission with its execution result and test results.
type SubmissionDetail struct {
	Submission *CodeSubmission
	Execution  *ExecutionResult
	TestResults []TestCaseResult
}

// ── Input types ───────────────────────────────────────────────────────────────

// CreateSubmissionInput is used to persist a new submission.
type CreateSubmissionInput struct {
	UserID        uuid.UUID
	QuestionID    *uuid.UUID
	QuizAttemptID *uuid.UUID
	Language      Language
	SourceCode    string
	MaxScore      float64
}
