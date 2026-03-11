-- +goose Up
-- Ensure grade_items has all needed columns (idempotent additions)
-- +goose StatementBegin
DO $$ BEGIN
    IF NOT EXISTS (SELECT 1 FROM information_schema.columns
                   WHERE table_name='grade_items' AND column_name='item_type') THEN
        ALTER TABLE grade_items ADD COLUMN item_type VARCHAR(50) NOT NULL DEFAULT 'custom';
    END IF;
    IF NOT EXISTS (SELECT 1 FROM information_schema.columns
                   WHERE table_name='grade_items' AND column_name='weight') THEN
        ALTER TABLE grade_items ADD COLUMN weight NUMERIC(5,2) NOT NULL DEFAULT 0;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM information_schema.columns
                   WHERE table_name='grade_items' AND column_name='max_score') THEN
        ALTER TABLE grade_items ADD COLUMN max_score NUMERIC(8,2) NOT NULL DEFAULT 100;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM information_schema.columns
                   WHERE table_name='grade_items' AND column_name='due_date') THEN
        ALTER TABLE grade_items ADD COLUMN due_date TIMESTAMPTZ;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM information_schema.columns
                   WHERE table_name='grade_items' AND column_name='is_published') THEN
        ALTER TABLE grade_items ADD COLUMN is_published BOOLEAN NOT NULL DEFAULT false;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM information_schema.columns
                   WHERE table_name='grade_items' AND column_name='position') THEN
        ALTER TABLE grade_items ADD COLUMN position INT NOT NULL DEFAULT 0;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM information_schema.columns
                   WHERE table_name='grade_items' AND column_name='description') THEN
        ALTER TABLE grade_items ADD COLUMN description TEXT NOT NULL DEFAULT '';
    END IF;
    IF NOT EXISTS (SELECT 1 FROM information_schema.columns
                   WHERE table_name='grade_items' AND column_name='extra_credit') THEN
        ALTER TABLE grade_items ADD COLUMN extra_credit BOOLEAN NOT NULL DEFAULT false;
    END IF;
END $$;
-- +goose StatementEnd

-- +goose StatementBegin
DO $$ BEGIN
    IF NOT EXISTS (SELECT 1 FROM information_schema.columns
                   WHERE table_name='grades' AND column_name='feedback') THEN
        ALTER TABLE grades ADD COLUMN feedback TEXT NOT NULL DEFAULT '';
    END IF;
    IF NOT EXISTS (SELECT 1 FROM information_schema.columns
                   WHERE table_name='grades' AND column_name='graded_by') THEN
        ALTER TABLE grades ADD COLUMN graded_by UUID REFERENCES users(id) ON DELETE SET NULL;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM information_schema.columns
                   WHERE table_name='grades' AND column_name='graded_at') THEN
        ALTER TABLE grades ADD COLUMN graded_at TIMESTAMPTZ;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM information_schema.columns
                   WHERE table_name='grades' AND column_name='is_published') THEN
        ALTER TABLE grades ADD COLUMN is_published BOOLEAN NOT NULL DEFAULT false;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM information_schema.columns
                   WHERE table_name='grades' AND column_name='submission_id') THEN
        ALTER TABLE grades ADD COLUMN submission_id UUID;
    END IF;
END $$;
-- +goose StatementEnd

-- +goose StatementBegin
DO $$ BEGIN
    IF NOT EXISTS (SELECT 1 FROM information_schema.columns
                   WHERE table_name='assignment_submissions' AND column_name='content') THEN
        ALTER TABLE assignment_submissions ADD COLUMN content TEXT NOT NULL DEFAULT '';
    END IF;
    IF NOT EXISTS (SELECT 1 FROM information_schema.columns
                   WHERE table_name='assignment_submissions' AND column_name='file_url') THEN
        ALTER TABLE assignment_submissions ADD COLUMN file_url TEXT NOT NULL DEFAULT '';
    END IF;
    IF NOT EXISTS (SELECT 1 FROM information_schema.columns
                   WHERE table_name='assignment_submissions' AND column_name='attempt_number') THEN
        ALTER TABLE assignment_submissions ADD COLUMN attempt_number INT NOT NULL DEFAULT 1;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM information_schema.columns
                   WHERE table_name='assignment_submissions' AND column_name='submitted_at') THEN
        ALTER TABLE assignment_submissions ADD COLUMN submitted_at TIMESTAMPTZ;
    END IF;
END $$;
-- +goose StatementEnd

-- Grade item type check constraint
-- +goose StatementBegin
DO $$ BEGIN
    IF NOT EXISTS (SELECT 1 FROM information_schema.table_constraints
                   WHERE table_name='grade_items' AND constraint_name='grade_items_item_type_check') THEN
        ALTER TABLE grade_items ADD CONSTRAINT grade_items_item_type_check
            CHECK (item_type IN ('quiz','assignment','exam','participation','project','custom'));
    END IF;
END $$;
-- +goose StatementEnd

-- Index for fast per-course gradebook queries
CREATE INDEX IF NOT EXISTS idx_grade_items_course ON grade_items(course_id);
CREATE INDEX IF NOT EXISTS idx_grades_grade_item   ON grades(grade_item_id);
CREATE INDEX IF NOT EXISTS idx_grades_user         ON grades(student_id);
CREATE UNIQUE INDEX IF NOT EXISTS idx_grades_unique ON grades(grade_item_id, student_id);
CREATE INDEX IF NOT EXISTS idx_submissions_item     ON assignment_submissions(activity_id);
CREATE INDEX IF NOT EXISTS idx_submissions_user     ON assignment_submissions(student_id);

-- +goose Down
DROP INDEX IF EXISTS idx_grade_items_course;
DROP INDEX IF EXISTS idx_grades_grade_item;
DROP INDEX IF EXISTS idx_grades_user;
DROP INDEX IF EXISTS idx_grades_unique;
DROP INDEX IF EXISTS idx_submissions_item;
DROP INDEX IF EXISTS idx_submissions_user;
