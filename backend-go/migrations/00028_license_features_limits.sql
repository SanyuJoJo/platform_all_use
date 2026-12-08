-- +goose Up
-- +goose StatementBegin
--
-- 功能开关与扩展限制：features / limits。
--

ALTER TABLE license_license ADD COLUMN features JSON;
ALTER TABLE license_license ADD COLUMN limits JSON;
ALTER TABLE license_server_issued ADD COLUMN features JSON;
ALTER TABLE license_server_issued ADD COLUMN limits JSON;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
SELECT 1;
-- +goose StatementEnd
