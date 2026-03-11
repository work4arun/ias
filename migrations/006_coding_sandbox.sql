-- +goose Up
-- +goose StatementBegin

-- Supported programming languages enum
DO $$ BEGIN
    CREATE TYPE coding_language AS ENUM (
        'python', 'javascript', 'typescript',
        'go', 'java', 'cpp', 'c', 'rust', 'bash'
    );
EXCEPTION WHEN duplicate_object THEN NULL; END $$;

-- Execution status enum
DO $$ BEGIN
    CREATE TYPE execution_status AS ENUM (
        'pending', 'running', 'accepted',
        'wrong_answer', 'compile_error', 'runtime_error',
        'time_limit_exceeded', 'memory_limit_exceeded', 'internal_error'
    );
EXCEPTION WHEN duplicate_object THEN NULL; END $$;

-- Code submissions: one per student per question (versioned by attempt_number)
CREATE TABLE IF NOT EXISTS code_submissions (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id             UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    question_id         UUID REFERENCES questions(id) ON DELETE SET NULL,
    quiz_attempt_id     UUID REFERENCES quiz_attempts(id) ON DELETE SET NULL,
    language            coding_language NOT NULL,
    source_code         TEXT NOT NULL,
    status              execution_status NOT NULL DEFAULT 'pending',
    score               NUMERIC(6,2) NOT NULL DEFAULT 0,
    max_score           NUMERIC(6,2) NOT NULL DEFAULT 0,
    tests_passed        INT NOT NULL DEFAULT 0,
    tests_total         INT NOT NULL DEFAULT 0,
    attempt_number      INT NOT NULL DEFAULT 1,
    submitted_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    graded_at           TIMESTAMPTZ
);

-- Execution results: one per submission run
CREATE TABLE IF NOT EXISTS execution_results (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    submission_id   UUID NOT NULL REFERENCES code_submissions(id) ON DELETE CASCADE,
    stdout          TEXT NOT NULL DEFAULT '',
    stderr          TEXT NOT NULL DEFAULT '',
    compile_output  TEXT NOT NULL DEFAULT '',
    exit_code       INT NOT NULL DEFAULT 0,
    time_ms         BIGINT NOT NULL DEFAULT 0,
    memory_kb       BIGINT NOT NULL DEFAULT 0,
    status          execution_status NOT NULL DEFAULT 'pending',
    executed_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Test case results: one row per test case per submission
CREATE TABLE IF NOT EXISTS test_case_results (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    submission_id   UUID NOT NULL REFERENCES code_submissions(id) ON DELETE CASCADE,
    test_index      INT NOT NULL,
    input           TEXT NOT NULL DEFAULT '',
    expected_output TEXT NOT NULL DEFAULT '',
    actual_output   TEXT NOT NULL DEFAULT '',
    passed          BOOLEAN NOT NULL DEFAULT FALSE,
    time_ms         BIGINT NOT NULL DEFAULT 0,
    error_message   TEXT NOT NULL DEFAULT '',
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Indexes
CREATE INDEX IF NOT EXISTS idx_code_submissions_user      ON code_submissions(user_id);
CREATE INDEX IF NOT EXISTS idx_code_submissions_question  ON code_submissions(question_id);
CREATE INDEX IF NOT EXISTS idx_code_submissions_attempt   ON code_submissions(quiz_attempt_id);
CREATE INDEX IF NOT EXISTS idx_execution_results_sub      ON execution_results(submission_id);
CREATE INDEX IF NOT EXISTS idx_test_case_results_sub      ON test_case_results(submission_id);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS test_case_results;
DROP TABLE IF EXISTS execution_results;
DROP TABLE IF EXISTS code_submissions;
DROP TYPE IF EXISTS execution_status;
DROP TYPE IF EXISTS coding_language;
-- +goose StatementEnd
