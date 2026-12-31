-- +goose Up
-- +goose StatementBegin
--
-- 配额原子计数器：用户/服务实例创建时在同一事务内占位，避免并发超卖。
-- limit < 0 表示不限；limit = 0 表示禁用。
--

CREATE TABLE IF NOT EXISTS license_quota_usage (
    dimension VARCHAR(64) PRIMARY KEY,
    used BIGINT NOT NULL DEFAULT 0,
    "limit" BIGINT NOT NULL DEFAULT 0,
    updated_at TIMESTAMP NOT NULL
);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS license_quota_usage;
-- +goose StatementEnd
