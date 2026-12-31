-- +goose Up
-- +goose StatementBegin
--
-- 超管显式标记（A-03）
--
-- 背景：
--   旧实现通过 username == "admin" 或角色 code in (admin, super_admin)
--   判定超管，导致无法真正撤销某个账号的超管权限。
--   v1.1 起只认 auth_user.is_super_admin。
--
-- 兼容：
--   升级时把现有 admin 账号置为超管；之后运维可自由开关，
--   种子不会在重启时覆盖该标记。
--

ALTER TABLE auth_user ADD COLUMN is_super_admin BOOLEAN NOT NULL DEFAULT FALSE;

UPDATE auth_user SET is_super_admin = TRUE WHERE username = 'admin';

CREATE INDEX IF NOT EXISTS idx_auth_user_is_super_admin ON auth_user(is_super_admin);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
--
-- SQLite 删除列需要重建表，且回退后代码仍按 is_super_admin 判定，
-- 因此 Down 为空操作；回退请使用迁移前备份。
--
SELECT 1;
-- +goose StatementEnd
