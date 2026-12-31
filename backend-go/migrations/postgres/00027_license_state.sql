-- +goose Up
-- +goose StatementBegin
--
-- 客户端授权序号状态：即使 license_license 历史行被删除，也能拒绝旧文件降级。
--

CREATE TABLE IF NOT EXISTS license_state (
    id INTEGER PRIMARY KEY,
    license_id VARCHAR(64) NOT NULL DEFAULT '',
    sequence BIGINT NOT NULL DEFAULT 0,
    updated_at TIMESTAMP NOT NULL
);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS license_state;
-- +goose StatementEnd
