-- +goose Up
-- +goose StatementBegin
--
-- 离线防降级：同一 license_id 的签发序号。
--

ALTER TABLE license_server_issued ADD COLUMN sequence INTEGER NOT NULL DEFAULT 1;
ALTER TABLE license_license ADD COLUMN sequence INTEGER NOT NULL DEFAULT 0;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
SELECT 1;
-- +goose StatementEnd
