-- +goose Up
-- +goose StatementBegin

-- Add missing columns to quizzes table that the application code expects.
-- The original migration (003) had a simplified schema; this aligns it with the repository queries.

ALTER TABLE quizzes
    ADD COLUMN IF NOT EXISTS course_id      UUID REFERENCES courses(id) ON DELETE CASCADE,
    ADD COLUMN IF NOT EXISTS instructions   TEXT,
    ADD COLUMN IF NOT EXISTS show_results   TEXT NOT NULL DEFAULT 'immediate',
    ADD COLUMN IF NOT EXISTS start_date     TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS end_date       TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS created_by     UUID REFERENCES users(id),
    ADD COLUMN IF NOT EXISTS updated_at     TIMESTAMPTZ NOT NULL DEFAULT NOW();

-- Rename show_feedback → show_results if the old column exists (safe: IF NOT EXISTS handles new cols above)
-- (show_feedback was in original schema; code uses show_results)
DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM information_schema.columns
        WHERE table_name='quizzes' AND column_name='show_feedback'
    ) THEN
        ALTER TABLE quizzes RENAME COLUMN show_feedback TO show_feedback_old;
    END IF;
END$$;

-- Add trigger for updated_at on quizzes if not already present
DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_trigger WHERE tgname = 'set_quizzes_updated_at'
    ) THEN
        CREATE TRIGGER set_quizzes_updated_at
            BEFORE UPDATE ON quizzes
            FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();
    END IF;
END$$;

-- Also add missing columns that quiz_questions table needs (points vs max_score)
ALTER TABLE quiz_questions
    ADD COLUMN IF NOT EXISTS points NUMERIC(10,2);

-- quiz_attempts: add missing columns expected by the repository
ALTER TABLE quiz_attempts
    ADD COLUMN IF NOT EXISTS attempt_number  INT NOT NULL DEFAULT 1,
    ADD COLUMN IF NOT EXISTS passed          BOOLEAN,
    ADD COLUMN IF NOT EXISTS time_spent_secs INT,
    ADD COLUMN IF NOT EXISTS expires_at      TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW();

-- attempt_responses: add missing columns
ALTER TABLE attempt_responses
    ADD COLUMN IF NOT EXISTS response_text   TEXT,
    ADD COLUMN IF NOT EXISTS selected_options JSONB DEFAULT '[]'::jsonb,
    ADD COLUMN IF NOT EXISTS is_correct      BOOLEAN,
    ADD COLUMN IF NOT EXISTS score           NUMERIC(10,2),
    ADD COLUMN IF NOT EXISTS feedback        TEXT;

-- Unique constraint on attempt_responses (attempt_id, question_id) for upsert
DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint WHERE conname = 'uq_attempt_responses'
    ) THEN
        ALTER TABLE attempt_responses
            ADD CONSTRAINT uq_attempt_responses UNIQUE (attempt_id, question_id);
    END IF;
END$$;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
-- Reversing this migration is intentionally a no-op to avoid data loss.
-- +goose StatementEnd
