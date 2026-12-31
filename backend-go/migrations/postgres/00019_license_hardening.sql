-- +goose Up
-- +goose StatementBegin
--
-- License 安全加固：
--   1. 保存授权原文/签名，运行时重新验签，改 DB 不能扩权；
--   2. 增加 license_id / nonce / kid / file_sha256，支持唯一性与密钥轮换；
--   3. 新增时钟水位表，回拨系统时间不能续命。
--
-- 所有列都有默认值，存量 v1/v2 授权继续可用。
--

ALTER TABLE license_license ADD COLUMN license_id VARCHAR(64) NOT NULL DEFAULT '';
ALTER TABLE license_license ADD COLUMN nonce VARCHAR(64) NOT NULL DEFAULT '';
ALTER TABLE license_license ADD COLUMN payload_json TEXT;
ALTER TABLE license_license ADD COLUMN signature TEXT;
ALTER TABLE license_license ADD COLUMN kid VARCHAR(64) NOT NULL DEFAULT '';
ALTER TABLE license_license ADD COLUMN format_version INTEGER NOT NULL DEFAULT 1;
ALTER TABLE license_license ADD COLUMN file_sha256 VARCHAR(64) NOT NULL DEFAULT '';
ALTER TABLE license_license ADD COLUMN envelope_text TEXT;
ALTER TABLE license_license ADD COLUMN revoked_at TIMESTAMP;
ALTER TABLE license_license ADD COLUMN revoke_reason VARCHAR(255) NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS ix_license_license_license_id
    ON license_license (license_id);

CREATE TABLE IF NOT EXISTS license_clock_state (
    id INTEGER PRIMARY KEY,
    license_id VARCHAR(64) NOT NULL DEFAULT '',
    watermark_utc TIMESTAMP NOT NULL,
    watermark_source VARCHAR(32) NOT NULL DEFAULT '',
    last_wall_utc TIMESTAMP NOT NULL,
    last_monotonic_ns BIGINT NOT NULL DEFAULT 0,
    boot_id VARCHAR(128) NOT NULL DEFAULT '',
    boot_wall_utc TIMESTAMP,
    last_trusted_utc TIMESTAMP,
    last_token_id VARCHAR(64) NOT NULL DEFAULT '',
    last_token_issued_at TIMESTAMP,
    anomaly_state VARCHAR(32) NOT NULL DEFAULT '',
    anomaly_since TIMESTAMP,
    anomaly_detail TEXT,
    checksum VARCHAR(64) NOT NULL DEFAULT '',
    updated_at TIMESTAMP
);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
-- SQLite 删除列需要重建表；这里只删新增的水位表，保留授权列避免数据丢失。
DROP TABLE IF EXISTS license_clock_state;
-- +goose StatementEnd
