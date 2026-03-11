-- Migration: 0001_aale_tables.sql
-- AALE (Adaptive Assessment & Learning Engine) — database schema
--
-- Tables created:
--   aale_item_calibrations  — IRT parameters per question
--   aale_student_profiles   — per-student (per-course) ability estimates
--   aale_sessions           — one adaptive test session per student per activity
--   aale_session_items      — individual item administrations within a session
--
-- Run with: goose -dir plugins/activity/aale/migrations postgres $DATABASE_URL up

-- +goose Up

-- ─────────────────────────────────────────────────────────────────────────────
-- IRT item calibrations
-- ─────────────────────────────────────────────────────────────────────────────
CREATE TABLE IF NOT EXISTS aale_item_calibrations (
    id           UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    question_id  UUID        NOT NULL UNIQUE
                             REFERENCES questions(id) ON DELETE CASCADE,

    -- 3-PL IRT parameters
    param_a      DOUBLE PRECISION NOT NULL DEFAULT 1.0,  -- discrimination
    param_b      DOUBLE PRECISION NOT NULL DEFAULT 0.0,  -- difficulty
    param_c      DOUBLE PRECISION NOT NULL DEFAULT 0.25, -- pseudo-guessing

    -- Calibration quality
    n_total      INT  NOT NULL DEFAULT 0,   -- total administrations
    n_correct    INT  NOT NULL DEFAULT 0,   -- correct responses
    is_seeded    BOOL NOT NULL DEFAULT TRUE, -- TRUE = default params, not calibrated
    fit_rmsea    DOUBLE PRECISION NOT NULL DEFAULT 0.0,

    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_aale_cal_question ON aale_item_calibrations(question_id);

-- ─────────────────────────────────────────────────────────────────────────────
-- Student ability profiles
-- ─────────────────────────────────────────────────────────────────────────────
CREATE TABLE IF NOT EXISTS aale_student_profiles (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id     UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    course_id   UUID REFERENCES courses(id) ON DELETE CASCADE,  -- NULL = global

    -- Ability estimate
    theta        DOUBLE PRECISION NOT NULL DEFAULT 0.0,
    theta_se     DOUBLE PRECISION NOT NULL DEFAULT 1.0,

    -- Cumulative counters
    total_items_answered INT NOT NULL DEFAULT 0,
    total_correct        INT NOT NULL DEFAULT 0,

    last_session_id UUID,  -- most recent AALE session (denormalised)

    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),

);
CREATE UNIQUE INDEX IF NOT EXISTS uq_aale_profile_user_course 
    ON aale_student_profiles(user_id, COALESCE(course_id, '00000000-0000-0000-0000-000000000000'::UUID));

CREATE INDEX IF NOT EXISTS idx_aale_profile_user   ON aale_student_profiles(user_id);
CREATE INDEX IF NOT EXISTS idx_aale_profile_course ON aale_student_profiles(course_id);

-- ─────────────────────────────────────────────────────────────────────────────
-- Adaptive sessions
-- ─────────────────────────────────────────────────────────────────────────────
CREATE TABLE IF NOT EXISTS aale_sessions (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    activity_id UUID NOT NULL,  -- references activities(id) — no FK to avoid circular deps
    user_id     UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    course_id   UUID REFERENCES courses(id) ON DELETE SET NULL,

    -- Live CAT state
    current_theta    DOUBLE PRECISION NOT NULL DEFAULT 0.0,
    current_theta_se DOUBLE PRECISION NOT NULL DEFAULT 1.0,
    accumulated_info DOUBLE PRECISION NOT NULL DEFAULT 0.0,
    items_answered   INT              NOT NULL DEFAULT 0,
    correct_answers  INT              NOT NULL DEFAULT 0,

    -- Frozen configuration (snapshot at session start)
    max_items          INT              NOT NULL DEFAULT 20,
    min_items          INT              NOT NULL DEFAULT 5,
    target_se          DOUBLE PRECISION NOT NULL DEFAULT 0.30,
    time_limit_seconds INT              NOT NULL DEFAULT 0,

    -- Outcome
    completed   BOOL             NOT NULL DEFAULT FALSE,
    stop_reason VARCHAR(64)      NOT NULL DEFAULT '',
    final_score DOUBLE PRECISION NOT NULL DEFAULT 0.0,
    max_score   DOUBLE PRECISION NOT NULL DEFAULT 100.0,

    started_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    completed_at TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_aale_session_activity_user
    ON aale_sessions(activity_id, user_id);
CREATE INDEX IF NOT EXISTS idx_aale_session_user
    ON aale_sessions(user_id);
CREATE INDEX IF NOT EXISTS idx_aale_session_active
    ON aale_sessions(activity_id, user_id, completed)
    WHERE completed = FALSE;

-- ─────────────────────────────────────────────────────────────────────────────
-- Session items (individual administered questions)
-- ─────────────────────────────────────────────────────────────────────────────
CREATE TABLE IF NOT EXISTS aale_session_items (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    session_id  UUID NOT NULL REFERENCES aale_sessions(id) ON DELETE CASCADE,
    question_id UUID NOT NULL,

    -- Ordering
    position    INT NOT NULL,

    -- Ability estimate delta
    theta_before DOUBLE PRECISION NOT NULL DEFAULT 0.0,
    theta_after  DOUBLE PRECISION NOT NULL DEFAULT 0.0,
    se_before    DOUBLE PRECISION NOT NULL DEFAULT 1.0,
    se_after     DOUBLE PRECISION NOT NULL DEFAULT 1.0,
    info_gain    DOUBLE PRECISION NOT NULL DEFAULT 0.0,

    -- IRT parameter snapshot (preserves historical data across recalibrations)
    irt_param_a DOUBLE PRECISION NOT NULL DEFAULT 1.0,
    irt_param_b DOUBLE PRECISION NOT NULL DEFAULT 0.0,
    irt_param_c DOUBLE PRECISION NOT NULL DEFAULT 0.25,

    -- Response data
    response_text    TEXT,
    selected_options JSONB DEFAULT '[]'::JSONB,
    is_correct       BOOL             NOT NULL DEFAULT FALSE,
    score            DOUBLE PRECISION NOT NULL DEFAULT 0.0,
    max_score        DOUBLE PRECISION NOT NULL DEFAULT 1.0,

    answered_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    UNIQUE (session_id, question_id)  -- prevent duplicate items in same session
);

CREATE INDEX IF NOT EXISTS idx_aale_item_session  ON aale_session_items(session_id);
CREATE INDEX IF NOT EXISTS idx_aale_item_question ON aale_session_items(question_id);

-- ─────────────────────────────────────────────────────────────────────────────
-- Utility: auto-update updated_at timestamps
-- ─────────────────────────────────────────────────────────────────────────────
CREATE OR REPLACE FUNCTION aale_set_updated_at()
RETURNS TRIGGER LANGUAGE plpgsql AS $$
BEGIN NEW.updated_at = NOW(); RETURN NEW; END;
$$;

DO $$ BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_trigger WHERE tgname = 'trg_aale_cal_updated_at'
    ) THEN
        CREATE TRIGGER trg_aale_cal_updated_at
            BEFORE UPDATE ON aale_item_calibrations
            FOR EACH ROW EXECUTE FUNCTION aale_set_updated_at();
    END IF;
END $$;

DO $$ BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_trigger WHERE tgname = 'trg_aale_profile_updated_at'
    ) THEN
        CREATE TRIGGER trg_aale_profile_updated_at
            BEFORE UPDATE ON aale_student_profiles
            FOR EACH ROW EXECUTE FUNCTION aale_set_updated_at();
    END IF;
END $$;

-- +goose Down

DROP TRIGGER IF EXISTS trg_aale_profile_updated_at ON aale_student_profiles;
DROP TRIGGER IF EXISTS trg_aale_cal_updated_at     ON aale_item_calibrations;
DROP FUNCTION IF EXISTS aale_set_updated_at();

DROP TABLE IF EXISTS aale_session_items;
DROP TABLE IF EXISTS aale_sessions;
DROP TABLE IF EXISTS aale_student_profiles;
DROP TABLE IF EXISTS aale_item_calibrations;
