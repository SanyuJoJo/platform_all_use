-- +goose Up
-- +goose StatementBegin
--
-- License v2 字段（A-05 License 强制点接入）
--
-- 背景：v2 payload 支持 service_quotas / not_before / grace_days / max_services，
-- 但 license_license 表没有对应列，导致：
--   - 服务数量配额无法落库，CheckServiceQuota 无从判断；
--   - 宽限期与生效时间只能靠 payload 里的时间，重启后丢失。
--
-- 本迁移只做加法，全部给默认值，不影响既有 v1 License。
--

ALTER TABLE license_license ADD COLUMN service_quotas JSON;
ALTER TABLE license_license ADD COLUMN not_before TIMESTAMP;
ALTER TABLE license_license ADD COLUMN grace_days INTEGER NOT NULL DEFAULT 0;
ALTER TABLE license_license ADD COLUMN max_services INTEGER NOT NULL DEFAULT 0;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
--
-- SQLite 删除列需重建表；且回退后代码仍会读写这些列，
-- 因此 Down 为空操作。回退请使用迁移前备份。
--
SELECT 1;
-- +goose StatementEnd
