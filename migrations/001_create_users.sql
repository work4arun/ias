-- +goose Up
-- +goose StatementBegin

CREATE EXTENSION IF NOT EXISTS "uuid-ossp";
CREATE EXTENSION IF NOT EXISTS "pgcrypto";

-- Roles for RBAC
CREATE TYPE user_role AS ENUM ('admin', 'instructor', 'student');

-- Users table
CREATE TABLE IF NOT EXISTS users (
    id          UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    email       TEXT NOT NULL UNIQUE,
    username    TEXT NOT NULL UNIQUE,
    full_name   TEXT NOT NULL,
    password    TEXT NOT NULL,              -- bcrypt hash
    role        user_role NOT NULL DEFAULT 'student',
    avatar_url  TEXT,
    bio         TEXT,
    is_active   BOOLEAN NOT NULL DEFAULT TRUE,
    is_verified BOOLEAN NOT NULL DEFAULT FALSE,
    last_login  TIMESTAMPTZ,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Refresh tokens for JWT rotation
CREATE TABLE IF NOT EXISTS refresh_tokens (
    id         UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    user_id    UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    token      TEXT NOT NULL UNIQUE,
    expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    revoked    BOOLEAN NOT NULL DEFAULT FALSE
);

-- Email verification tokens
CREATE TABLE IF NOT EXISTS verification_tokens (
    id         UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    user_id    UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    token      TEXT NOT NULL UNIQUE,
    token_type TEXT NOT NULL DEFAULT 'email_verification', -- email_verification | password_reset
    expires_at TIMESTAMPTZ NOT NULL,
    used_at    TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Permissions table
CREATE TABLE IF NOT EXISTS permissions (
    id          UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    name        TEXT NOT NULL UNIQUE,
    description TEXT,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Role permissions mapping
CREATE TABLE IF NOT EXISTS role_permissions (
    role       user_role NOT NULL,
    permission_id UUID NOT NULL REFERENCES permissions(id) ON DELETE CASCADE,
    PRIMARY KEY (role, permission_id)
);

-- Indexes
CREATE INDEX idx_users_email ON users(email);
CREATE INDEX idx_users_username ON users(username);
CREATE INDEX idx_users_role ON users(role);
CREATE INDEX idx_refresh_tokens_user_id ON refresh_tokens(user_id);
CREATE INDEX idx_refresh_tokens_token ON refresh_tokens(token);
CREATE INDEX idx_verification_tokens_user_id ON verification_tokens(user_id);
CREATE INDEX idx_verification_tokens_token ON verification_tokens(token);

-- Trigger: auto-update updated_at
CREATE OR REPLACE FUNCTION update_updated_at_column()
RETURNS TRIGGER AS $$
BEGIN
    NEW.updated_at = NOW();
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER set_users_updated_at
    BEFORE UPDATE ON users
    FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

-- Seed default permissions
INSERT INTO permissions (name, description) VALUES
    ('course.create',     'Create new courses'),
    ('course.edit',       'Edit existing courses'),
    ('course.delete',     'Delete courses'),
    ('course.view',       'View course content'),
    ('course.enroll',     'Enroll in courses'),
    ('quiz.create',       'Create quizzes'),
    ('quiz.attempt',      'Attempt quizzes'),
    ('quiz.grade',        'Grade quiz attempts'),
    ('assignment.create', 'Create assignments'),
    ('assignment.submit', 'Submit assignments'),
    ('assignment.grade',  'Grade assignments'),
    ('gradebook.view',    'View gradebook'),
    ('gradebook.edit',    'Edit gradebook entries'),
    ('user.manage',       'Manage users (admin only)'),
    ('plugin.manage',     'Manage plugins (admin only)')
ON CONFLICT (name) DO NOTHING;

-- Assign permissions to roles
INSERT INTO role_permissions (role, permission_id)
SELECT 'admin', id FROM permissions; -- Admin gets all permissions

INSERT INTO role_permissions (role, permission_id)
SELECT 'instructor', id FROM permissions
WHERE name IN (
    'course.create', 'course.edit', 'course.view',
    'quiz.create', 'quiz.grade',
    'assignment.create', 'assignment.grade',
    'gradebook.view', 'gradebook.edit'
);

INSERT INTO role_permissions (role, permission_id)
SELECT 'student', id FROM permissions
WHERE name IN (
    'course.view', 'course.enroll',
    'quiz.attempt',
    'assignment.submit',
    'gradebook.view'
);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TRIGGER IF EXISTS set_users_updated_at ON users;
DROP FUNCTION IF EXISTS update_updated_at_column();
DROP TABLE IF EXISTS role_permissions;
DROP TABLE IF EXISTS permissions;
DROP TABLE IF EXISTS verification_tokens;
DROP TABLE IF EXISTS refresh_tokens;
DROP TABLE IF EXISTS users;
DROP TYPE IF EXISTS user_role;
-- +goose StatementEnd
