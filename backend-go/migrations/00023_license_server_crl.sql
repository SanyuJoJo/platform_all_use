-- +goose Up
-- +goose StatementBegin
--
-- 签发侧 CRL（吊销列表）版本表。
-- 只存厂商服务端；客户端不运行 CRL 服务。
--

CREATE TABLE IF NOT EXISTS license_server_crl (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    version INTEGER NOT NULL,
    kid VARCHAR(64) NOT NULL DEFAULT '',
    document TEXT NOT NULL,
    signature TEXT NOT NULL,
    generated_at DATETIME NOT NULL,
    next_update DATETIME NOT NULL,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE UNIQUE INDEX IF NOT EXISTS ix_crl_version
    ON license_server_crl (version);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS license_server_crl;
-- +goose StatementEnd
