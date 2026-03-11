-- +goose Up
-- +goose StatementBegin
ALTER TABLE quizzes ALTER COLUMN activity_id DROP NOT NULL;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE quizzes ALTER COLUMN activity_id SET NOT NULL;
-- +goose StatementEnd
