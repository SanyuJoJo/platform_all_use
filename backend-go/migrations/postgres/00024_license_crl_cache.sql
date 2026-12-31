-- +goose Up
-- +goose StatementBegin
--
-- 产品侧 CRL 缓存：只保存最近一次导入的签名 CRL。
-- 权威数据仍在厂商 License 服务端；离线客户导入后执行吊销。
--

CREATE TABLE IF NOT EXISTS license_crl_cache (
    id INTEGER PRIMARY KEY,
    version INTEGER NOT NULL,
    kid VARCHAR(64) NOT NULL DEFAULT '',
    document TEXT NOT NULL,
    signature TEXT NOT NULL,
    generated_at TIMESTAMP NOT NULL,
    next_update TIMESTAMP NOT NULL,
    fetched_at TIMESTAMP NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS ix_license_crl_version
    ON license_crl_cache (version);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS license_crl_cache;
-- +goose StatementEnd
