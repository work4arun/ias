-- +goose Up
-- +goose StatementBegin

CREATE TYPE submission_status AS ENUM ('draft', 'submitted', 'late', 'graded', 'returned');

-- Grade items (one per gradable activity)
CREATE TABLE IF NOT EXISTS grade_items (
    id            UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    course_id     UUID NOT NULL REFERENCES courses(id) ON DELETE CASCADE,
    activity_id   UUID REFERENCES activities(id) ON DELETE SET NULL,
    title         TEXT NOT NULL,
    max_score     NUMERIC(10,2) NOT NULL DEFAULT 100,
    weight        NUMERIC(5,2) NOT NULL DEFAULT 1.0,
    category      TEXT,
    is_extra      BOOLEAN NOT NULL DEFAULT FALSE,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Student grades (one per student per grade_item)
CREATE TABLE IF NOT EXISTS grades (
    id            UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    grade_item_id UUID NOT NULL REFERENCES grade_items(id) ON DELETE CASCADE,
    student_id    UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    score         NUMERIC(10,2),
    letter_grade  TEXT,
    feedback      TEXT,
    graded_by     UUID REFERENCES users(id),
    graded_at     TIMESTAMPTZ,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE(grade_item_id, student_id)
);

-- Assignment submissions
CREATE TABLE IF NOT EXISTS assignment_submissions (
    id           UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    activity_id  UUID NOT NULL REFERENCES activities(id) ON DELETE CASCADE,
    student_id   UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    status       submission_status NOT NULL DEFAULT 'draft',
    content      TEXT,           -- text submission
    file_urls    TEXT[],         -- file uploads
    submitted_at TIMESTAMPTZ,
    score        NUMERIC(10,2),
    feedback     TEXT,
    graded_by    UUID REFERENCES users(id),
    graded_at    TIMESTAMPTZ,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Indexes
CREATE INDEX idx_grades_student_id ON grades(student_id);
CREATE INDEX idx_grades_grade_item_id ON grades(grade_item_id);
CREATE INDEX idx_grade_items_course_id ON grade_items(course_id);
CREATE INDEX idx_submissions_student_activity ON assignment_submissions(student_id, activity_id);

CREATE TRIGGER set_grades_updated_at
    BEFORE UPDATE ON grades
    FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

CREATE TRIGGER set_submissions_updated_at
    BEFORE UPDATE ON assignment_submissions
    FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TRIGGER IF EXISTS set_grades_updated_at ON grades;
DROP TRIGGER IF EXISTS set_submissions_updated_at ON assignment_submissions;
DROP TABLE IF EXISTS assignment_submissions;
DROP TABLE IF EXISTS grades;
DROP TABLE IF EXISTS grade_items;
DROP TYPE IF EXISTS submission_status;
-- +goose StatementEnd
