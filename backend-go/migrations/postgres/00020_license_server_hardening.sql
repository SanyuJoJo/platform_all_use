-- +goose Up
-- +goose StatementBegin
--
-- 签发中心加固：
--   - license_id / nonce：全局唯一与防重放；
--   - 激活码一次性/绑定首台机器；
--   - 保留最近一次授权原文，便于审计与重发。
--

ALTER TABLE license_server_issued ADD COLUMN license_id VARCHAR(64) NOT NULL DEFAULT '';
ALTER TABLE license_server_issued ADD COLUMN nonce VARCHAR(64) NOT NULL DEFAULT '';
ALTER TABLE license_server_issued ADD COLUMN activation_used_at TIMESTAMP;
ALTER TABLE license_server_issued ADD COLUMN activation_used_machine VARCHAR(255) NOT NULL DEFAULT '';
ALTER TABLE license_server_issued ADD COLUMN activation_count INTEGER NOT NULL DEFAULT 0;
ALTER TABLE license_server_issued ADD COLUMN format_version INTEGER NOT NULL DEFAULT 2;
ALTER TABLE license_server_issued ADD COLUMN envelope_text TEXT;
ALTER TABLE license_server_issued ADD COLUMN install_pub TEXT;
ALTER TABLE license_server_issued ADD COLUMN install_id VARCHAR(64) NOT NULL DEFAULT '';

-- 存量记录回填唯一 license_id，避免唯一索引在默认空串上冲突。
UPDATE license_server_issued
SET license_id = 'legacy-' || id
WHERE license_id = '';

CREATE UNIQUE INDEX IF NOT EXISTS uq_issued_license_id
    ON license_server_issued (license_id);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
-- SQLite 删除列需要重建表；保留列避免数据丢失。
SELECT 1;
-- +goose StatementEnd
