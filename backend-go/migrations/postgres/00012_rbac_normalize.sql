-- +goose Up
-- +goose StatementBegin
--
-- RBAC 权限码归一（A-02）
--
-- 背景：
--   - 历史菜单/路由清单里使用 `auth:*:list`，而 Handler 实际校验 `auth:*:view`，
--     导致“勾选了页面但接口仍 403”。
--   - 模块管理 / 日志审计 / License 三个 C 菜单缺少 perms，
--     角色勾选页面后拿不到对应的 view 权限。
--
-- 本迁移只做“数据修复”，代码侧已统一为 view。
-- 新增的媒体/直播按钮菜单由 menu.EnsureMenuSeedData 在启动时插入，无需在此硬编码。
--

-- ---------------------------------------------------------------------------
-- 1. platform_menu.perms：list -> view
-- ---------------------------------------------------------------------------
UPDATE platform_menu SET perms = 'auth:user:view'        WHERE perms = 'auth:user:list';
UPDATE platform_menu SET perms = 'auth:role:view'        WHERE perms = 'auth:role:list';
UPDATE platform_menu SET perms = 'auth:permission:view'  WHERE perms = 'auth:permission:list';
UPDATE platform_menu SET perms = 'auth:menu:view'        WHERE perms = 'auth:menu:list';
UPDATE platform_menu SET perms = 'auth:route_perm:view'  WHERE perms = 'auth:route_perm:list';

-- ---------------------------------------------------------------------------
-- 2. 补齐缺失的 C 菜单 perms（仅当为空时）
-- ---------------------------------------------------------------------------
UPDATE platform_menu
SET perms = 'module_manager:module:view'
WHERE menu_type = 'C'
  AND module_id = 'module_manager'
  AND (perms IS NULL OR perms = '');

UPDATE platform_menu
SET perms = 'audit_log:log:view'
WHERE menu_type = 'C'
  AND module_id = 'audit_log'
  AND (perms IS NULL OR perms = '');

UPDATE platform_menu
SET perms = 'license:license:view'
WHERE menu_type = 'C'
  AND module_id = 'license'
  AND (perms IS NULL OR perms = '');

-- ---------------------------------------------------------------------------
-- 3. platform_route_permission.permission_code：list -> view
-- ---------------------------------------------------------------------------
UPDATE platform_route_permission SET permission_code = 'auth:user:view'       WHERE permission_code = 'auth:user:list';
UPDATE platform_route_permission SET permission_code = 'auth:role:view'       WHERE permission_code = 'auth:role:list';
UPDATE platform_route_permission SET permission_code = 'auth:permission:view' WHERE permission_code = 'auth:permission:list';
UPDATE platform_route_permission SET permission_code = 'auth:menu:view'       WHERE permission_code = 'auth:menu:list';
UPDATE platform_route_permission SET permission_code = 'auth:route_perm:view' WHERE permission_code = 'auth:route_perm:list';

-- ---------------------------------------------------------------------------
-- 4. auth_permission 字典：list -> view（唯一索引，需先避免冲突）
--
-- 若目标 view 已存在，则直接删除旧的 list 行；否则原地改名。
-- auth_role_permission 为历史表，不参与运行时鉴权；其级联删除可接受。
-- ---------------------------------------------------------------------------
UPDATE auth_permission
SET code = 'auth:user:view', action = 'view'
WHERE code = 'auth:user:list'
  AND NOT EXISTS (SELECT 1 FROM auth_permission p WHERE p.code = 'auth:user:view');
DELETE FROM auth_permission WHERE code = 'auth:user:list';

UPDATE auth_permission
SET code = 'auth:role:view', action = 'view'
WHERE code = 'auth:role:list'
  AND NOT EXISTS (SELECT 1 FROM auth_permission p WHERE p.code = 'auth:role:view');
DELETE FROM auth_permission WHERE code = 'auth:role:list';

UPDATE auth_permission
SET code = 'auth:permission:view', action = 'view'
WHERE code = 'auth:permission:list'
  AND NOT EXISTS (SELECT 1 FROM auth_permission p WHERE p.code = 'auth:permission:view');
DELETE FROM auth_permission WHERE code = 'auth:permission:list';

UPDATE auth_permission
SET code = 'auth:menu:view', action = 'view'
WHERE code = 'auth:menu:list'
  AND NOT EXISTS (SELECT 1 FROM auth_permission p WHERE p.code = 'auth:menu:view');
DELETE FROM auth_permission WHERE code = 'auth:menu:list';

UPDATE auth_permission
SET code = 'auth:route_perm:view', action = 'view'
WHERE code = 'auth:route_perm:list'
  AND NOT EXISTS (SELECT 1 FROM auth_permission p WHERE p.code = 'auth:route_perm:view');
DELETE FROM auth_permission WHERE code = 'auth:route_perm:list';

-- ---------------------------------------------------------------------------
-- 5. crypto 通用 API 权限码归并到 crypto_console:*
--
-- 任务接口与 /crypto/operations 都由证书控制台页面调用，
-- 历史上却使用 crypto:* 权限码，导致勾选页面后仍 403。
-- ---------------------------------------------------------------------------
UPDATE platform_route_permission
SET permission_code = 'crypto_console:operation:execute'
WHERE permission_code = 'crypto:operation:execute';

UPDATE platform_route_permission
SET permission_code = 'crypto_console:task:view'
WHERE permission_code = 'crypto:task:view';

UPDATE platform_route_permission
SET permission_code = 'crypto_console:task:cancel'
WHERE permission_code = 'crypto:task:cancel';

UPDATE auth_permission
SET code = 'crypto_console:operation:execute', module_id = 'crypto_console'
WHERE code = 'crypto:operation:execute'
  AND NOT EXISTS (SELECT 1 FROM auth_permission p WHERE p.code = 'crypto_console:operation:execute');
DELETE FROM auth_permission WHERE code = 'crypto:operation:execute';

-- crypto:task:view/cancel 的 crypto_console:* 版本已存在，直接清理旧码。
DELETE FROM auth_permission WHERE code = 'crypto:task:view';
DELETE FROM auth_permission WHERE code = 'crypto:task:cancel';

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
--
-- 本迁移与代码侧权限码（view）强绑定，回退为 list 会让 Handler 全部 403。
-- 因此 Down 为空操作；如需回退请同时回退代码版本并使用迁移前备份。
--
SELECT 1;
-- +goose StatementEnd
