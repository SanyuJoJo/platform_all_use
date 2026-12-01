-- +goose Up
-- +goose StatementBegin
--
-- License 签发服务端表（C-03）
--
-- 该表属于**内部签发系统**，与产品侧 license_license 完全不同：
--   - license_server_issued 存"授权存根"，是重新签发的事实来源；
--   - license_server_audit  存签发侧审计，不进入客户环境。
--
-- 注意：签发服务默认使用独立数据库（LICENSE_SERVER_DB），
-- 本迁移供需要与产品库同库部署的场景使用；独立部署时由服务启动自动建表。
--

CREATE TABLE IF NOT EXISTS license_server_issued (
    id                   INTEGER PRIMARY KEY AUTOINCREMENT,
    license_key          VARCHAR(255) NOT NULL,
    customer             VARCHAR(200) NOT NULL DEFAULT '',
    license_type         VARCHAR(50)  NOT NULL,
    machine_code         VARCHAR(255) NOT NULL DEFAULT '',
    issued_at            DATETIME     NOT NULL,
    not_before           DATETIME     NOT NULL,
    expires_at           DATETIME     NOT NULL,
    grace_days           INTEGER      NOT NULL DEFAULT 0,
    max_services         INTEGER      NOT NULL DEFAULT 0,
    service_quotas       JSON,
    max_users            INTEGER      NOT NULL DEFAULT 0,
    modules              JSON,
    issuer               VARCHAR(100) NOT NULL DEFAULT '',
    revoked              BOOLEAN      NOT NULL DEFAULT 0,
    revoked_at           DATETIME,
    revoke_reason        VARCHAR(255) NOT NULL DEFAULT '',
    activation_code_hash VARCHAR(64)  NOT NULL DEFAULT '',
    last_signature       VARCHAR(512) NOT NULL DEFAULT '',
    created_at           DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at           DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE UNIQUE INDEX IF NOT EXISTS ix_issued_license_key ON license_server_issued (license_key);
CREATE INDEX IF NOT EXISTS ix_issued_expires_at ON license_server_issued (expires_at);
CREATE INDEX IF NOT EXISTS ix_issued_revoked ON license_server_issued (revoked);
CREATE INDEX IF NOT EXISTS ix_issued_activation ON license_server_issued (activation_code_hash);

CREATE TABLE IF NOT EXISTS license_server_audit (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    action      VARCHAR(50)  NOT NULL,
    license_key VARCHAR(255) NOT NULL,
    operator    VARCHAR(100) NOT NULL DEFAULT '',
    detail      TEXT,
    success     BOOLEAN      NOT NULL DEFAULT 1,
    created_at  DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS ix_ls_audit_action ON license_server_audit (action);
CREATE INDEX IF NOT EXISTS ix_ls_audit_key ON license_server_audit (license_key);
CREATE INDEX IF NOT EXISTS ix_ls_audit_created ON license_server_audit (created_at);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS license_server_audit;
DROP TABLE IF EXISTS license_server_issued;
-- +goose StatementEnd
