package sandbox

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
)

// ── Executor interface ────────────────────────────────────────────────────────

// Executor runs source code in a sandboxed environment.
type Executor interface {
	Run(ctx context.Context, req RunRequest) (*RunResponse, error)
}

// ── Process Executor ──────────────────────────────────────────────────────────

// ProcessExecutor runs code via OS processes with timeout enforcement.
// On Linux it uses a temporary directory per run, cleaned up automatically.
type ProcessExecutor struct {
	baseDir string // e.g. /tmp/sandbox
}

// NewProcessExecutor creates a ProcessExecutor. baseDir is where temp dirs are created.
func NewProcessExecutor(baseDir string) *ProcessExecutor {
	if baseDir == "" {
		baseDir = "/tmp/iassist-sandbox"
	}
	_ = os.MkdirAll(baseDir, 0o700)
	return &ProcessExecutor{baseDir: baseDir}
}

// Run executes the given code and returns the result.
func (e *ProcessExecutor) Run(ctx context.Context, req RunRequest) (*RunResponse, error) {
	// Defaults
	if req.TimeLimitMs <= 0 {
		req.TimeLimitMs = 5000
	}
	if req.MemoryLimitKB <= 0 {
		req.MemoryLimitKB = 262144 // 256 MB
	}

	// Create isolated temp dir
	runID := uuid.New().String()
	dir := filepath.Join(e.baseDir, runID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("sandbox mkdir: %w", err)
	}
	defer os.RemoveAll(dir) // always clean up

	lc, ok := GetLanguageInfo(req.Language)
	if !ok {
		return &RunResponse{
			Status: StatusInternalError,
			Stderr: fmt.Sprintf("unsupported language: %s", req.Language),
		}, nil
	}

	// ── Write source file ─────────────────────────────────────────────────────
	srcFile := filepath.Join(dir, "solution."+lc.Extension)
	if req.Language == LangJava {
		srcFile = filepath.Join(dir, "Main.java") // Java requires filename = class name
	}
	if err := os.WriteFile(srcFile, []byte(req.SourceCode), 0o600); err != nil {
		return nil, fmt.Errorf("sandbox write: %w", err)
	}

	// Write stdin file
	stdinFile := filepath.Join(dir, "stdin.txt")
	if err := os.WriteFile(stdinFile, []byte(req.Stdin), 0o600); err != nil {
		return nil, fmt.Errorf("sandbox stdin: %w", err)
	}

	// ── Compile (if needed) ───────────────────────────────────────────────────
	if lc.IsCompiled {
		compileResp := e.compile(ctx, req.Language, dir, srcFile, req.TimeLimitMs)
		if compileResp != nil {
			return compileResp, nil // compile error
		}
	}

	// ── Build run command ─────────────────────────────────────────────────────
	runCmd, err := e.buildRunCmd(req.Language, dir, srcFile, stdinFile, req)
	if err != nil {
		return &RunResponse{Status: StatusInternalError, Stderr: err.Error()}, nil
	}

	// ── Execute with timeout ──────────────────────────────────────────────────
	timeCtx, cancel := context.WithTimeout(ctx, time.Duration(req.TimeLimitMs)*time.Millisecond+2*time.Second)
	defer cancel()

	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(timeCtx, "sh", "-c", runCmd)
	cmd.Dir = dir
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	start := time.Now()
	runErr := cmd.Run()
	elapsed := time.Since(start).Milliseconds()

	resp := &RunResponse{
		Stdout:   trimOutput(stdout.String()),
		Stderr:   trimOutput(stderr.String()),
		TimeMs:   elapsed,
		ExitCode: 0,
	}

	if cmd.ProcessState != nil {
		resp.ExitCode = cmd.ProcessState.ExitCode()
	}

	if timeCtx.Err() == context.DeadlineExceeded || elapsed > req.TimeLimitMs {
		resp.Status = StatusTimeLimitExceeded
		return resp, nil
	}

	if runErr != nil {
		resp.Status = StatusRuntimeError
		return resp, nil
	}

	resp.Status = StatusAccepted
	return resp, nil
}

// compile compiles a source file. Returns a RunResponse if there was a compile error, nil on success.
func (e *ProcessExecutor) compile(ctx context.Context, lang Language, dir, srcFile string, timeLimitMs int64) *RunResponse {
	var compileCmd string
	switch lang {
	case LangGo:
		compileCmd = fmt.Sprintf("cd %q && go build -o solution ./...", dir)
	case LangJava:
		compileCmd = fmt.Sprintf("javac %q", srcFile)
	case LangCPP:
		compileCmd = fmt.Sprintf("g++ -std=c++17 -O2 -o %q %q", filepath.Join(dir, "solution"), srcFile)
	case LangC:
		compileCmd = fmt.Sprintf("gcc -std=c17 -O2 -o %q %q", filepath.Join(dir, "solution"), srcFile)
	case LangRust:
		compileCmd = fmt.Sprintf("rustc -o %q %q", filepath.Join(dir, "solution"), srcFile)
	default:
		return nil // interpreted language
	}

	compCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	var compOut bytes.Buffer
	cmd := exec.CommandContext(compCtx, "sh", "-c", compileCmd)
	cmd.Dir = dir
	cmd.Stdout = &compOut
	cmd.Stderr = &compOut

	if err := cmd.Run(); err != nil {
		return &RunResponse{
			CompileOutput: trimOutput(compOut.String()),
			Status:        StatusCompileError,
		}
	}
	return nil
}

// buildRunCmd constructs the shell command to run the compiled/interpreted code.
func (e *ProcessExecutor) buildRunCmd(lang Language, dir, srcFile, stdinFile string, req RunRequest) (string, error) {
	timeSec := (req.TimeLimitMs + 999) / 1000 // ceiling
	stdin := fmt.Sprintf("< %q", stdinFile)

	// ulimit: set memory in KB
	ulimit := fmt.Sprintf("ulimit -v %d 2>/dev/null; ulimit -t %d 2>/dev/null;", req.MemoryLimitKB, timeSec)

	var runExpr string
	switch lang {
	case LangPython:
		runExpr = fmt.Sprintf("timeout %ds python3 %q %s", timeSec, srcFile, stdin)
	case LangJavaScript:
		runExpr = fmt.Sprintf("timeout %ds node %q %s", timeSec, srcFile, stdin)
	case LangTypeScript:
		// Try ts-node first, fall back to npx
		runExpr = fmt.Sprintf("timeout %ds ts-node %q %s 2>/dev/null || timeout %ds npx ts-node %q %s", timeSec, srcFile, stdin, timeSec, srcFile, stdin)
	case LangGo:
		bin := filepath.Join(dir, "solution")
		runExpr = fmt.Sprintf("timeout %ds %q %s", timeSec, bin, stdin)
	case LangJava:
		runExpr = fmt.Sprintf("timeout %ds java -cp %q Main %s", timeSec, dir, stdin)
	case LangCPP, LangC, LangRust:
		bin := filepath.Join(dir, "solution")
		runExpr = fmt.Sprintf("timeout %ds %q %s", timeSec, bin, stdin)
	case LangBash:
		runExpr = fmt.Sprintf("timeout %ds bash %q %s", timeSec, srcFile, stdin)
	default:
		return "", fmt.Errorf("no run command for language %s", lang)
	}

	return ulimit + " " + runExpr, nil
}

// trimOutput caps output to 64 KB to prevent oversized responses.
func trimOutput(s string) string {
	const maxBytes = 65536
	if len(s) > maxBytes {
		return s[:maxBytes] + "\n… (output truncated)"
	}
	return strings.TrimRight(s, "\n")
}

// ── Judge0 Executor (optional external judge) ─────────────────────────────────

// Judge0Executor calls a self-hosted or cloud Judge0 API for code execution.
// Set Judge0URL in config to enable; falls back to ProcessExecutor otherwise.
type Judge0Executor struct {
	apiURL string
	token  string
}

// NewJudge0Executor creates an executor that delegates to a Judge0 API.
func NewJudge0Executor(apiURL, token string) *Judge0Executor {
	return &Judge0Executor{apiURL: apiURL, token: token}
}

// judge0LanguageID maps our Language to Judge0's numeric language IDs.
var judge0LanguageID = map[Language]int{
	LangPython:     71, // Python 3.8.1
	LangJavaScript: 63, // JavaScript (Node.js 12.14.0)
	LangTypeScript: 74, // TypeScript
	LangGo:         60, // Go (1.13.5)
	LangJava:       62, // Java (OpenJDK 13.0.1)
	LangCPP:        54, // C++ (GCC 9.2.0)
	LangC:          50, // C (GCC 9.2.0)
	LangRust:       73, // Rust (1.40.0)
	LangBash:       46, // Bash (5.0.0)
}

// Run submits to Judge0 and polls for the result.
func (j *Judge0Executor) Run(ctx context.Context, req RunRequest) (*RunResponse, error) {
	// NOTE: A full Judge0 integration would POST to /submissions?base64_encoded=false&wait=true
	// and parse the response. This stub returns a placeholder for environments without Judge0.
	// Replace with real HTTP calls if Judge0 is deployed.
	return &RunResponse{
		Status: StatusInternalError,
		Stderr: "Judge0 executor: not configured (set JUDGE0_URL in .env to enable)",
	}, nil
}
