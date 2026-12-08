-- +goose Up
-- +goose StatementBegin
--
-- 产品侧 License 审计：导入、时钟、CRL、配额拒绝、模块拒绝等。
-- 与 auth 审计分开，便于授权问题单独检索。
--

CREATE TABLE IF NOT EXISTS license_audit (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    event VARCHAR(50) NOT NULL,
    result VARCHAR(20) NOT NULL DEFAULT '',
    license_key VARCHAR(255) NOT NULL DEFAULT '',
    module_id VARCHAR(64) NOT NULL DEFAULT '',
    service VARCHAR(64) NOT NULL DEFAULT '',
    operator VARCHAR(100) NOT NULL DEFAULT '',
    ip VARCHAR(64) NOT NULL DEFAULT '',
    detail TEXT,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS ix_license_audit_event ON license_audit (event);
CREATE INDEX IF NOT EXISTS ix_license_audit_license_key ON license_audit (license_key);
CREATE INDEX IF NOT EXISTS ix_license_audit_created_at ON license_audit (created_at);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS license_audit;
-- +goose StatementEnd
