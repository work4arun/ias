-- +goose Up
-- +goose StatementBegin

CREATE TYPE question_type AS ENUM (
    'mcq', 'multiple_answer', 'true_false',
    'short_answer', 'essay', 'coding', 'fill_blank'
);
CREATE TYPE difficulty_level AS ENUM ('easy', 'medium', 'hard', 'expert');
CREATE TYPE quiz_status AS ENUM ('draft', 'active', 'closed', 'archived');
CREATE TYPE attempt_status AS ENUM ('in_progress', 'submitted', 'graded', 'abandoned');

-- Question categories (hierarchical)
CREATE TABLE IF NOT EXISTS question_categories (
    id          UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    name        TEXT NOT NULL,
    description TEXT,
    parent_id   UUID REFERENCES question_categories(id) ON DELETE SET NULL,
    course_id   UUID REFERENCES courses(id) ON DELETE CASCADE, -- NULL = global bank
    created_by  UUID NOT NULL REFERENCES users(id),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Questions
CREATE TABLE IF NOT EXISTS questions (
    id             UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    category_id    UUID REFERENCES question_categories(id) ON DELETE SET NULL,
    question_type  question_type NOT NULL,
    title          TEXT NOT NULL,   -- internal identifier
    body           TEXT NOT NULL,   -- rendered question text (supports Markdown)
    difficulty     difficulty_level NOT NULL DEFAULT 'medium',
    max_score      NUMERIC(10, 2) NOT NULL DEFAULT 1.0,
    tags           TEXT[],
    hint           TEXT,
    explanation    TEXT,           -- shown after submission
    is_public      BOOLEAN NOT NULL DEFAULT FALSE,
    version        INT NOT NULL DEFAULT 1,
    parent_id      UUID REFERENCES questions(id), -- for versioning
    created_by     UUID NOT NULL REFERENCES users(id),
    created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Question options (for MCQ, multiple_answer, true_false)
CREATE TABLE IF NOT EXISTS question_options (
    id          UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    question_id UUID NOT NULL REFERENCES questions(id) ON DELETE CASCADE,
    body        TEXT NOT NULL,
    is_correct  BOOLEAN NOT NULL DEFAULT FALSE,
    position    INT NOT NULL DEFAULT 0,
    feedback    TEXT  -- per-option feedback
);

-- Quizzes
CREATE TABLE IF NOT EXISTS quizzes (
    id               UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    activity_id      UUID NOT NULL REFERENCES activities(id) ON DELETE CASCADE,
    title            TEXT NOT NULL,
    description      TEXT,
    status           quiz_status NOT NULL DEFAULT 'draft',
    time_limit_mins  INT,          -- NULL = no limit
    max_attempts     INT,          -- NULL = unlimited
    pass_score       NUMERIC(5,2), -- percentage to pass
    shuffle_questions BOOLEAN NOT NULL DEFAULT FALSE,
    shuffle_options   BOOLEAN NOT NULL DEFAULT FALSE,
    show_feedback    BOOLEAN NOT NULL DEFAULT TRUE,   -- after submission
    allow_review     BOOLEAN NOT NULL DEFAULT TRUE,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Quiz ↔ Question mapping (supports random pools)
CREATE TABLE IF NOT EXISTS quiz_questions (
    id          UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    quiz_id     UUID NOT NULL REFERENCES quizzes(id) ON DELETE CASCADE,
    question_id UUID NOT NULL REFERENCES questions(id),
    position    INT NOT NULL DEFAULT 0,
    max_score   NUMERIC(10,2),  -- override question default
    UNIQUE(quiz_id, question_id)
);

-- Quiz attempts
CREATE TABLE IF NOT EXISTS quiz_attempts (
    id           UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    quiz_id      UUID NOT NULL REFERENCES quizzes(id) ON DELETE CASCADE,
    user_id      UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    status       attempt_status NOT NULL DEFAULT 'in_progress',
    started_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    submitted_at TIMESTAMPTZ,
    score        NUMERIC(10,2),
    max_score    NUMERIC(10,2),
    time_taken_secs INT,
    graded_at    TIMESTAMPTZ,
    graded_by    UUID REFERENCES users(id)
);

-- Per-question responses within an attempt
CREATE TABLE IF NOT EXISTS attempt_responses (
    id              UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    attempt_id      UUID NOT NULL REFERENCES quiz_attempts(id) ON DELETE CASCADE,
    question_id     UUID NOT NULL REFERENCES questions(id),
    selected_option_ids UUID[],   -- for MCQ/multiple_answer
    text_response   TEXT,         -- for short_answer/essay/coding
    is_correct      BOOLEAN,
    score           NUMERIC(10,2),
    feedback        TEXT,
    answered_at     TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Indexes
CREATE INDEX idx_questions_category ON questions(category_id);
CREATE INDEX idx_questions_type ON questions(question_type);
CREATE INDEX idx_questions_difficulty ON questions(difficulty);
CREATE INDEX idx_questions_created_by ON questions(created_by);
CREATE INDEX idx_quiz_attempts_quiz_user ON quiz_attempts(quiz_id, user_id);
CREATE INDEX idx_attempt_responses_attempt ON attempt_responses(attempt_id);

CREATE TRIGGER set_questions_updated_at
    BEFORE UPDATE ON questions
    FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

CREATE TRIGGER set_quizzes_updated_at
    BEFORE UPDATE ON quizzes
    FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TRIGGER IF EXISTS set_quizzes_updated_at ON quizzes;
DROP TRIGGER IF EXISTS set_questions_updated_at ON questions;
DROP TABLE IF EXISTS attempt_responses;
DROP TABLE IF EXISTS quiz_attempts;
DROP TABLE IF EXISTS quiz_questions;
DROP TABLE IF EXISTS quizzes;
DROP TABLE IF EXISTS question_options;
DROP TABLE IF EXISTS questions;
DROP TABLE IF EXISTS question_categories;
DROP TYPE IF EXISTS attempt_status;
DROP TYPE IF EXISTS quiz_status;
DROP TYPE IF EXISTS difficulty_level;
DROP TYPE IF EXISTS question_type;
-- +goose StatementEnd
