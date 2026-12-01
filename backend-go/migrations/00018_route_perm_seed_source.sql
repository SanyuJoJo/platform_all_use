-- +goose Up
-- +goose StatementBegin
--
-- 路由清单种子来源标记（E-01）
--
-- 背景：种子原先是"存在即跳过"，代码里删掉的路由会永久留在清单上误导排查。
-- 现在要能安全清理陈旧行，但绝不能删运维手工添加的自定义映射。
--
-- 因此给行加来源标记：
--   seed_source = 'builtin'  由种子写入（可被自动清理）
--   seed_source = ''         运维手工添加（永不自动删除）
--
-- 存量行的默认值为空，不会被清理；首次 upsert 命中种子时会自动补上标记。
--

ALTER TABLE platform_route_permission ADD COLUMN seed_source VARCHAR(20) NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS idx_rp_seed_source ON platform_route_permission(seed_source);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
--
-- SQLite 删除列需重建表；且回退后代码仍会读写该列，
-- 因此 Down 为空操作。回退请使用迁移前备份。
--
SELECT 1;
-- +goose StatementEnd
