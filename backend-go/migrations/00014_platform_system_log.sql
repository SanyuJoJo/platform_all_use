-- +goose Up
-- +goose StatementBegin
--
-- 应用系统日志（B-02）
--
-- 仅保存 WARN/ERROR 及以上，由 loghub 异步批量写入；
-- 通过 request_id 与审计日志、访问日志互相跳转。
--
CREATE TABLE IF NOT EXISTS platform_system_log (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    level      VARCHAR(10)  NOT NULL,
    module     VARCHAR(50)  NOT NULL DEFAULT '',
    message    TEXT         NOT NULL DEFAULT '',
    request_id VARCHAR(36)  NOT NULL DEFAULT '',
    user_id    INTEGER,
    method     VARCHAR(10)  NOT NULL DEFAULT '',
    path       VARCHAR(255) NOT NULL DEFAULT '',
    client_ip  VARCHAR(45)  NOT NULL DEFAULT '',
    status     INTEGER      NOT NULL DEFAULT 0,
    error      TEXT         NOT NULL DEFAULT '',
    detail     TEXT         NOT NULL DEFAULT '',
    created_at DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_system_log_level      ON platform_system_log(level);
CREATE INDEX IF NOT EXISTS idx_system_log_module     ON platform_system_log(module);
CREATE INDEX IF NOT EXISTS idx_system_log_request_id ON platform_system_log(request_id);
CREATE INDEX IF NOT EXISTS idx_system_log_user_id    ON platform_system_log(user_id);
CREATE INDEX IF NOT EXISTS idx_system_log_created_at ON platform_system_log(created_at);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS platform_system_log;
-- +goose StatementEnd
