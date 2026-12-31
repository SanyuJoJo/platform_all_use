-- +goose Up
-- +goose StatementBegin
--
-- 签发侧 CRL（吊销列表）版本表。
-- 只存厂商服务端；客户端不运行 CRL 服务。
--

CREATE TABLE IF NOT EXISTS license_server_crl (
    id BIGSERIAL PRIMARY KEY,
    version INTEGER NOT NULL,
    kid VARCHAR(64) NOT NULL DEFAULT '',
    document TEXT NOT NULL,
    signature TEXT NOT NULL,
    generated_at TIMESTAMP NOT NULL,
    next_update TIMESTAMP NOT NULL,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE UNIQUE INDEX IF NOT EXISTS ix_crl_version
    ON license_server_crl (version);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS license_server_crl;
-- +goose StatementEnd
