-- +goose Up
-- +goose StatementBegin

CREATE TYPE course_status AS ENUM ('draft', 'published', 'archived');
CREATE TYPE activity_type AS ENUM ('quiz', 'assignment', 'coding_lab', 'resource', 'video', 'peer_review', 'external_tool');
CREATE TYPE enrollment_status AS ENUM ('active', 'completed', 'dropped', 'pending');

-- Courses
CREATE TABLE IF NOT EXISTS courses (
    id            UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    title         TEXT NOT NULL,
    slug          TEXT NOT NULL UNIQUE,
    description   TEXT,
    short_desc    TEXT,
    thumbnail_url TEXT,
    status        course_status NOT NULL DEFAULT 'draft',
    instructor_id UUID NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    category      TEXT,
    tags          TEXT[],
    start_date    TIMESTAMPTZ,
    end_date      TIMESTAMPTZ,
    max_students  INT,
    is_public     BOOLEAN NOT NULL DEFAULT FALSE,
    settings      JSONB NOT NULL DEFAULT '{}',  -- plugin-extensible settings
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Course Sections (top-level groupings within a course)
CREATE TABLE IF NOT EXISTS sections (
    id          UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    course_id   UUID NOT NULL REFERENCES courses(id) ON DELETE CASCADE,
    title       TEXT NOT NULL,
    description TEXT,
    position    INT NOT NULL DEFAULT 0,
    is_visible  BOOLEAN NOT NULL DEFAULT TRUE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Subsections (nested groupings within a section)
CREATE TABLE IF NOT EXISTS subsections (
    id          UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    section_id  UUID NOT NULL REFERENCES sections(id) ON DELETE CASCADE,
    title       TEXT NOT NULL,
    description TEXT,
    position    INT NOT NULL DEFAULT 0,
    is_visible  BOOLEAN NOT NULL DEFAULT TRUE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Activities (leaf nodes — the actual learning items)
CREATE TABLE IF NOT EXISTS activities (
    id             UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    subsection_id  UUID REFERENCES subsections(id) ON DELETE CASCADE,
    section_id     UUID REFERENCES sections(id) ON DELETE CASCADE,  -- direct section attachment
    course_id      UUID NOT NULL REFERENCES courses(id) ON DELETE CASCADE,
    title          TEXT NOT NULL,
    activity_type  activity_type NOT NULL,
    plugin_name    TEXT NOT NULL,    -- which plugin handles this activity
    position       INT NOT NULL DEFAULT 0,
    is_visible     BOOLEAN NOT NULL DEFAULT TRUE,
    opens_at       TIMESTAMPTZ,
    closes_at      TIMESTAMPTZ,
    max_score      NUMERIC(10, 2) NOT NULL DEFAULT 100,
    weight         NUMERIC(5, 2) NOT NULL DEFAULT 1.0,  -- for grade weighting
    settings       JSONB NOT NULL DEFAULT '{}',          -- plugin-specific config
    created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Enrollments
CREATE TABLE IF NOT EXISTS enrollments (
    id          UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    course_id   UUID NOT NULL REFERENCES courses(id) ON DELETE CASCADE,
    user_id     UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    status      enrollment_status NOT NULL DEFAULT 'active',
    enrolled_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    completed_at TIMESTAMPTZ,
    progress    NUMERIC(5, 2) NOT NULL DEFAULT 0.0,  -- 0-100%
    UNIQUE(course_id, user_id)
);

-- Announcements
CREATE TABLE IF NOT EXISTS announcements (
    id         UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    course_id  UUID NOT NULL REFERENCES courses(id) ON DELETE CASCADE,
    author_id  UUID NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    title      TEXT NOT NULL,
    body       TEXT NOT NULL,
    is_pinned  BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Triggers
CREATE TRIGGER set_courses_updated_at
    BEFORE UPDATE ON courses
    FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

CREATE TRIGGER set_sections_updated_at
    BEFORE UPDATE ON sections
    FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

CREATE TRIGGER set_activities_updated_at
    BEFORE UPDATE ON activities
    FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

-- Indexes
CREATE INDEX idx_courses_instructor_id ON courses(instructor_id);
CREATE INDEX idx_courses_status ON courses(status);
CREATE INDEX idx_courses_slug ON courses(slug);
CREATE INDEX idx_sections_course_id ON sections(course_id);
CREATE INDEX idx_subsections_section_id ON subsections(section_id);
CREATE INDEX idx_activities_course_id ON activities(course_id);
CREATE INDEX idx_activities_subsection_id ON activities(subsection_id);
CREATE INDEX idx_enrollments_user_id ON enrollments(user_id);
CREATE INDEX idx_enrollments_course_id ON enrollments(course_id);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TRIGGER IF EXISTS set_courses_updated_at ON courses;
DROP TRIGGER IF EXISTS set_sections_updated_at ON sections;
DROP TRIGGER IF EXISTS set_activities_updated_at ON activities;
DROP TABLE IF EXISTS announcements;
DROP TABLE IF EXISTS enrollments;
DROP TABLE IF EXISTS activities;
DROP TABLE IF EXISTS subsections;
DROP TABLE IF EXISTS sections;
DROP TABLE IF EXISTS courses;
DROP TYPE IF EXISTS enrollment_status;
DROP TYPE IF EXISTS activity_type;
DROP TYPE IF EXISTS course_status;
-- +goose StatementEnd
