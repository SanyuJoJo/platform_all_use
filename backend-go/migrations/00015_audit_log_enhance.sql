-- +goose Up
-- +goose StatementBegin
--
-- 审计日志字段增强（B-03）
--
-- 目标：回答“谁、何时、对什么、改了什么、结果如何、耗时多少”。
--   - resource_name ：可读资源名（比 resource_id 更利于排查）；
--   - before/after  ：高风险字段快照（JSON），密码/私钥类已脱敏；
--   - result        ：结果摘要，如 "200 OK" / "403 Forbidden"；
--   - duration_ms   ：请求耗时（毫秒）。
--
ALTER TABLE audit_log_operation ADD COLUMN resource_name VARCHAR(200);
ALTER TABLE audit_log_operation ADD COLUMN before TEXT;
ALTER TABLE audit_log_operation ADD COLUMN after TEXT;
ALTER TABLE audit_log_operation ADD COLUMN result TEXT;
ALTER TABLE audit_log_operation ADD COLUMN duration_ms INTEGER;

CREATE INDEX IF NOT EXISTS ix_audit_log_operation_request_id
    ON audit_log_operation (request_id);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
--
-- SQLite 删除列需要重建表；且回退后代码仍按新字段读写，
-- 因此 Down 为空操作。回退请使用迁移前备份。
--
SELECT 1;
-- +goose StatementEnd
