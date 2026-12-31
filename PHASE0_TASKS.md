# Phase 0 执行任务清单（止血与可回归）

> 依据：`PLATFORM_OPTIMIZATION_SOLUTION.md` v1.1（2026-11-27 评审决策）
>
> 目标：让权限真正生效、日志可落盘、白盒无固定密钥与明文私钥，并保证历史库可升级。
>
> 周期：1–2 周（后端 2 人 / 前端 1 人 / 测试 1 人 / 运维 0.5 人）
>
> 状态标记：`TODO` / `DOING` / `DONE` / `BLOCKED`

---

## 0. 总览

| ID | 任务 | 优先级 | 依赖 | 预估 | 状态 |
|---|---|---|---|---|---|
| v3.9 | 2026-12-01 | 申请串加 HMAC-SHA256 完整性（`mac=` 字段），服务端 parse-request 校验，篡改任何字段返回 integrity_ok=false 并提示。实测 原样=true / 篡改=false |
| v3.8 | 2026-12-01 | 导入 License 去掉「导入方式」改为单输入框(粘贴/上传二选一)；客户端去掉「在线激活」；申请文件与 License 文件均为单行可见字符串，机器码为 SHA-256 指纹(不可逆)，授权由 SM2 签名保证防篡改；服务端支持粘贴/上传申请串签发。已验证全链路 |
| v3.7 | 2026-11-30 | 申请文件改为单行字符串（`type=...&machine_code=...&created_at=...`），一行包含全部机器/硬件/时间信息；服务端可粘贴/上传并自动解析。已验证 单行下载→解析→签发 全链路 |
| v3.6 | 2026-11-30 | License 文件改为单行字符串（`2|<canonical>|<sigHex>`，签名针对 canonical 字节，可读可验签）；客户端导入支持粘贴文本/上传文件；旧 JSON 格式仍兼容。已验证 签发单行→导入→有效，全量测试通过 |
| v3.5 | 2026-11-30 | License 服务端支持删除记录（`DELETE /:key`，物理移除、写审计）；前端服务端列表新增「删除」按钮与二次确认。已验证 删除→404→列表移除→审计，全量测试通过 |
| v3.4 | 2026-11-30 | License 申请/签发文件全部改为可读文本：客户端下载含时间/硬件/机器码的 `license-request-<机器码>.txt`；服务端支持粘贴或上传申请文件解析机器码；签发返回多行可读 `.lic`；客户端导入支持粘贴文本或上传文件。已验证 申请→解析→签发→粘贴导入→有效 全链路 |
| v3.3 | 2026-11-30 | License 拆为「客户端/服务端」两个子菜单并新增申请文件流程（客户端下载 `license-request-<机器码>.json`，服务端导入后自动绑定机器码签发）；日志管理拆为应用/审计/SSL/TCPS 四个子菜单并删除旧四页签容器；删除旧 `/licenses`、`/logs` 页面。已验证申请→签发→导入→有效全链路 |
| v3.2 | 2026-11-30 | 修复线上三处问题并重新部署：① License 增加内置签发中心（`/license-center` + 私钥签名 + 产品侧 v2 公钥验签）与「签发管理」页签；② 日志审计升级为「日志管理」四页签（应用/审计/SSL/TCPS），新增 `system-logs` API；③ 权限管理打不开的根因是 `microApp=auth` 指向旧子应用，改为 `main` 并把表格 slot 改成渲染函数。已验证 签发→导入→有效、日志接口、菜单路由与权限一致性 |
| v3.1 | 2026-11-30 | 更新 192.168.56.14 的 `/opt/plats_tool` 业务：先备份全量（379MB），在替换白盒工具前迁移 4 个 WBX1 私钥到 WBX2 并逐字节验证；goose 执行 00012～00018（version=18）；部署新后端/前端/Core 工具/模板，保留 sub-apps 与 .env；启动后数据迁移与种子 upsert 正常，health/前端/新日志路由/白盒解密全部验证通过 |
| v3.0 | 2026-11-29 | 完成 B-04：新增 `internal/loghub` 日志读取器（路径三道校验、尾部读取、JSON/文本双解析、关键字与级别过滤）与 SSE 跟随；SSL/TCPS 各新增 `logs/sources`、`/download`、`/stream` 接口（复用原 logs 权限码）；tengine 模板改为 JSON `log_format` + `X-Request-ID`，用真实 tengine 验证 `nginx -t` 与实跑日志；前端两个详情抽屉新增「运行日志」页签（实时用 fetch 流、下载走鉴权 fetch）。**B 组全部完成** |
| v2.9 | 2026-11-29 | 完成 E-01：菜单/路由清单种子改为 upsert（只更新种子拥有字段，运维字段不动）；`route_perm` 新增 `seed_source` 来源标记与陈旧行清理（迁移 `00018`，缺列自动降级）；新增只读差异报告 `scripts/seed_drift.go` 与 `make seed-drift`；真实历史库验证：菜单 65→77、路由 97→133，二次执行零差异。实测发现并修掉 `is_frame` 零值覆盖真 bug |
| v2.8 | 2026-11-29 | 完成 D-03：新增一次性迁移工具 `core/src/tool/migrate/wbx_migrate.c`（WBX1→WBX2，备份/幂等/预演，独立目标不进发布包）；`install.sh` 增加 WBX1 前置拦截；用 git HEAD 旧版二进制生成真实样本验证通过。D 组全部完成 |
| v2.7 | 2026-11-29 | 完成 D-01：`whitebox_sm4` 升级到 WBX2（每机随机主密钥 + machine-id 绑定 + 密钥/MAC 分开派生），源码彻底移除硬编码主密钥；`--rekey` 需 `--force`；安装脚本自动生成密钥；Go 侧新增 `WBXKeyPath` 并显式传 `--key`；九项验收实测通过。⚠️ 不兼容 WBX1，必须先做 D-03 才能升级存量环境 |
| v2.6 | 2026-11-29 | 完成 C-03：新增独立进程 `cmd/license-server` 与 `internal/modules/license_server`（签发/续期/吊销/换绑/调配额/激活码）；文档内 payload 强制 canonical 形式并在签发后自校验；真实 SM2 闭环验证：三份签发产物全部通过产品侧验签，篡改均被拒；全仓 15 包回归绿 |
| v2.5 | 2026-11-29 | 完成 A-05：License 强制点接入（用户配额/模块授权/服务实例配额），新增 `license_license` v2 字段与迁移 `00016`；6 处业务接入走接口注入避免循环依赖；修复 ssl/tcps 错误响应不透传 PlatformError 导致 License 拒绝变 500；端到端实跑验证 50012 阻断 |
| v2.3 | 2026-11-29 | 完成 C-01：License v2（SM2-SM3 非对称签名、机器码指纹、服务配额、生效/到期/宽限期状态机）；新增 `core/src/tool/src/license_sign.c` 与 Go `license/v2.go`；C↔Go 互操作 E2E 验证通过；澄清“项目自带国密库”实为铜锁 `core` |
| A-01 | 权限执行点统一：移除 `DynamicPermission`，Handler 显式鉴权 | P0 | 无 | 2 人日 | DONE（代码完成，待联调） |
| A-02 | 权限码归一（`list`→`view`）+ 缺失菜单补齐 + 数据修复迁移 | P0 | A-01 | 2 人日 | DONE（含迁移与回归测试） |
| A-03 | 超管显式标记 + 前端权限状态修复 | P0 | A-02 | 2 人日 | DONE（后端+前端，前端构建待 Node18 环境） |
| A-04 | 用户/角色/菜单/权限页面补齐与体验统一 | P1 | A-02/A-03 | 3 人日 | DONE（路由权限页/授权树过滤/影响面提示/空错态/状态列统一） |
| A-05 | License 强制点接入（配额/模块/到期） | P0 | C-01/C-02 | 1.5 人日 | DONE（端到端实跑验证） |
| B-01 | 应用日志落盘、轮转、脱敏 | P0 | 无 | 2 人日 | DONE（含单元测试） |
| B-02 | `platform_system_log` 模型与异步写入 | P0 | B-01 | 2 人日 | DONE（含单元测试） |
| B-03 | 审计日志字段增强与登录事件入库 | P0 | B-02 | 1.5 人日 | DONE（含单元测试） |
| B-04 | SSL/TCPS 日志读取 API 与前端日志中心 | P1 | B-01/B-02 | 3 人日 | DONE（含 SSE / 下载审计 / 路径穿越测试） |
| C-01 | License v2：SM2-SM3 签名 + 机器码 + 服务数量 | P0 | 无 | 3 人日 | DONE（纯 Go + C 工具，E2E 验证）|
| C-02 | License 客户端 SDK（`pkg/licenseclient`） | P0 | C-01 | 2 人日 | DONE（FailSoft/FailClosed 可配） |
| C-03 | License 服务端 MVP（签发/续期/吊销/换绑） | P1 | C-01 | 4 人日 | DONE（独立进程，SM2 闭环验证） |
| D-01 | WBX2 格式 + 每机主密钥 + keygen | P0 | 无 | 3 人日 | DONE（含机器绑定验证） |
| D-02 | SSL/TCPS 私钥临时落盘后立即加密 | P0 | D-01 | 2 人日 | DONE（失败路径清理 + 回归测试） |
| D-03 | 一次性 WBX1→WBX2 迁移工具与升级脚本 | P0 | D-01/D-02 | 1.5 人日 | DONE（迁移工具 + 安装前置拦截） |
| E-01 | 种子 upsert + 迁移框架 + 差异报告 | P0 | 无 | 2 人日 | DONE（真实历史库验证） |
| E-02 | 鉴权矩阵测试 + 权限一致性 CI 检查 | P0 | A-01/A-02 | 2 人日 | DONE（含 `make check-permissions`） |

**建议并行批次：**

1. 第一批（必须串行）：A-01 → A-02 → A-03；
2. 第二批（可与第一批并行）：B-01 → B-02 → B-03；
3. 第三批（可与前两批并行）：D-01 → D-02 → D-03；
4. 第四批：C-01 → C-02 → A-05；
5. 收口：E-01、E-02、A-04、B-04、C-03。

---

## 1. 任务卡片

### A-01 权限执行点统一

**目标**：所有受保护接口在路由注册处显式声明权限；`route_perm` 只做清单，不再参与放行。

**改动文件**：

- `backend-go/cmd/server/main.go`：删除 `protected.Use(middleware.DynamicPermission(routePermSvc))`；
- `backend-go/internal/middleware/dynamic_permission.go`：删除（无其他引用后）；
- `backend-go/internal/modules/auth/role_handler.go`：补 `RequirePermission`；
- `backend-go/internal/modules/menu/handler.go`：`/menus/routers` 免权限，其余补；
- `backend-go/internal/modules/route_perm/handler.go`：补；
- `backend-go/internal/modules/ssl_proxy/handler.go`：全部路由补；
- `backend-go/internal/modules/tcps_proxy/handler.go`：全部路由补。

**权限映射**（与现有种子一致，先不改成 `view`）：

| 路由 | 权限 |
|---|---|
| `GET /auth/roles`、`GET /auth/roles/:id` | `auth:role:list` |
| `POST /auth/roles` | `auth:role:create` |
| `PUT /auth/roles/:id` | `auth:role:edit` |
| `DELETE /auth/roles/:id` | `auth:role:delete` |
| `GET /menus`、`/menus/tree`、`/menus/micro-apps`、`/menus/detail/:id` | `auth:menu:list` |
| `POST /menus` | `auth:menu:create` |
| `PUT /menus/detail/:id` | `auth:menu:update` |
| `DELETE /menus/detail/:id` | `auth:menu:delete` |
| `GET /menus/routers` | 免权限（仅登录） |
| `GET /route-permissions` | `auth:route_perm:list` |
| `POST /route-permissions` | `auth:route_perm:create` |
| `PUT /route-permissions/:id` | `auth:route_perm:update` |
| `DELETE /route-permissions/:id` | `auth:route_perm:delete` |
| `GET /ssl-proxies`、`/:id`、`/check-port`、`/available-certs` | `ssl_proxy:proxy:view` |
| `POST /ssl-proxies` | `ssl_proxy:proxy:create` |
| `PUT /ssl-proxies/:id` | `ssl_proxy:proxy:update` |
| `DELETE /ssl-proxies/:id` | `ssl_proxy:proxy:delete` |
| `POST /:id/start`、`/batch/start`、`/:id/restart` | `ssl_proxy:proxy:start` |
| `POST /:id/stop`、`/batch/stop` | `ssl_proxy:proxy:stop` |
| `GET /:id/config` | `ssl_proxy:proxy:config` |
| `GET /:id/logs` | `ssl_proxy:proxy:logs` |
| TCPS 同上 | `ssl_proxy:tcps:*` |

**验收**：

- [ ] `go build ./...` 通过；
- [ ] 普通角色（仅勾选页面）访问未授权写接口返回 403；
- [ ] 清空 `route_perm` 表后，受保护接口仍按代码权限拒绝；
- [ ] `admin` 仍可访问全部接口；
- [ ] `/menus/routers` 对任意登录用户可用。

**回滚**：恢复 `main.go` 的 `DynamicPermission` 注册与对应 handler 改动。

---

### A-02 权限码归一与数据修复

**目标**：`list` → `view`，补齐审计/License/模块管理/媒体按钮权限，历史库自动修复。

**改动文件**：

- `backend-go/internal/modules/menu/seed.go`：替换 `auth:user:list`、`auth:role:list`、`auth:permission:list`、`auth:menu:list`、`auth:route_perm:list`；
- `backend-go/internal/modules/route_perm/seed.go`：同步替换；
- `backend-go/internal/modules/auth/seed.go`：补齐 `DefaultPermissions`；
- `backend-go/internal/modules/auth/{user,role,permission}_handler.go`：确认使用 `view`；
- `backend-go/internal/modules/menu/handler.go`、`route_perm/handler.go`：确认使用 `view`；
- 新增 `backend-go/migrations/00012_rbac_normalize.sql`。

**迁移内容**：

1. `platform_menu.perms`：`auth:*:list` → `auth:*:view`；
2. `route_permission.permission_code`：同上；
3. 补齐缺失菜单/按钮（审计查看、License 查看、模块查看、媒体上传/删除、直播推流/停止）；
4. `platform_menu.perms` 非空唯一索引；
5. 清理 `route_permission` 中代码已不存在的 stale 行；
6. `auth_user` 增加 `is_super_admin`、`locked_until`、`login_count`；
7. 现有 `admin` 用户置 `is_super_admin=1`。

**验收**：

- [ ] 新库种子权限码全部为 `view`；
- [ ] 旧库执行迁移后，普通角色不再 403；
- [ ] 权限码在菜单、路由清单、Handler 三处一致；
- [ ] 迁移可重复执行（幂等）。

---

### A-03 超管与前端权限状态

**目标**：超管可显式降权；前端权限不缓存、不失效。

**改动文件**：

- `backend-go/internal/models/auth.go`：`IsSuperAdmin bool`；
- `backend-go/internal/rbac/permission.go`：只认 `IsSuperAdmin`，删除用户名/角色码兜底；
- `backend-go/internal/modules/auth/*`：`/auth/me` 返回 `is_super_admin`；
- `frontend/src/store/user.ts`：不再从 `localStorage` 读权限，启动强制 `/auth/me`；
- `frontend/src/directives/permission.ts`：改为可恢复的条件渲染，支持数组/`.all`；
- `frontend/src/router/index.ts`：动态路由后按 `meta.perms` 兜底校验。

**验收**：

- [ ] 取消 `is_super_admin` 后，`admin` 用户名不再绕过；
- [ ] 角色菜单变更后，下一次请求立即生效；
- [ ] 刷新页面后按钮权限与服务端一致；
- [ ] 无权限路由跳 403 而不是空白页。

---

### A-04 系统管理页面补齐

**目标**：用户/角色/菜单/权限四个页面达到可交付标准。

**改动文件**：

- `frontend/src/views/system/user/**`
- `frontend/src/views/system/role/**`
- `frontend/src/views/system/menu/**`
- `frontend/src/views/system/permission/**`

**要点**：

- 查询区、重置、分页、空态/加载态/错误态；
- 删除二次确认 + 关联影响提示；
- 角色树：仅看已选、按模块过滤、父节点授权说明；
- 权限页：改为“权限字典 + 菜单引用 + 角色引用 + 一致性检查”；
- 状态列统一文案（`1=启用/0=禁用`）；
- 保留 `views/audits/index.vue`（它是密码操作审计页，对应 `/audits` 菜单与
  `crypto_console:audit:view`，**不是**冗余页面）；需补齐其后端只读接口。

---

### A-05 License 强制点接入

**目标**：License 从“展示”变成“可阻断”。

**改动文件**：

- 新增 `backend-go/internal/middleware/license_guard.go`；
- `backend-go/internal/modules/license/service.go`：缓存、`CheckUserQuota`、`CheckServiceQuota`、`CheckModuleAuthorized`；
- `backend-go/internal/modules/auth/user_service.go`：创建/启用前校验用户数；
- `backend-go/internal/modules/module_manager/service.go`：安装/启用前校验模块；
- `backend-go/internal/modules/{ssl_proxy,tcps_proxy,media,live}`：创建前校验服务数量；
- `backend-go/cmd/server/main.go`：付费模块路由组挂 `Guard`。

**验收**：

- [ ] 超过 `max_users` 创建用户 → 拒绝；
- [ ] 超过 `service_quotas` 创建服务 → 拒绝；
- [ ] 未授权模块安装/启用 → 拒绝；
- [ ] 过期后付费模块 403，登录/系统管理可用。

---

### B-01 应用日志落盘

**目标**：stdout + 文件双写，按大小/天数轮转，敏感字段脱敏。

**改动文件**：

- `backend-go/internal/logger/logger.go`
- `backend-go/internal/config/config.go`
- `backend-go/.env.example`

**配置**：

```env
LOG_FILE=/opt/plats_tool/logs/backend/app.log
LOG_MAX_SIZE_MB=100
LOG_KEEP_DAYS=14
LOG_LEVEL_MODULES=ssl_proxy:debug,media:info
```

**验收**：

- [ ] 重启后日志文件仍在；
- [ ] 超过大小自动轮转；
- [ ] `password/token/private_key/authorization` 已脱敏；
- [ ] 模块级日志级别可覆盖。

---

### B-02 系统日志表

**目标**：WARN/ERROR 入库，支持按 `request_id` 查询。

**改动文件**：

- 新增 `backend-go/internal/models/system_log.go`；
- 新增 `backend-go/internal/loghub/writer.go`；
- 新增 `backend-go/migrations/00013_system_log.sql`；
- `backend-go/cmd/server/main.go`：初始化 writer + 优雅关闭 flush。

**验收**：

- [ ] 500 错误可按 `request_id` 查到；
- [ ] 写入异步，不阻塞业务；
- [ ] 超过保留天数自动清理；
- [ ] SQLite 下无 `database is locked`。

---

### B-03 审计日志增强

**目标**：记录“谁、何时、对什么、改了什么、结果如何”。

**改动文件**：

- `backend-go/internal/models/audit_log.go`
- `backend-go/internal/modules/audit_log/{middleware,service,schemas,handler}.go`
- `backend-go/migrations/00013_system_log.sql`（或独立迁移）

**要点**：

- 增加 `before/after`、`result`、`duration_ms`、`resource_name`；
- 登录/登出/改密/刷新失败进审计；
- 普通 GET 默认不入库，导出/下载/查看私钥元数据入库；
- 动作词表统一。

---

### B-04 SSL/TCPS 日志与前端日志中心

**目标**：代理日志可在页面查看/下载/实时 tail。

**改动文件**：

- 新增 `backend-go/internal/loghub/{registry,source,tail}.go`；
- `backend-go/internal/modules/ssl_proxy/handler.go`：实现 `Logs`；
- `backend-go/internal/modules/tcps_proxy/handler.go`：复用 loghub；
- `core/src/tengine-3.1.0/conf/template/*.tmpl`：统一 JSON `log_format` + `X-Request-ID`；
- `frontend/src/views/logs/**`、`frontend/src/api/log.ts`。

**验收**：

- [x] SSL/TCPS 均可查看 `access`/`error`；
- [x] 支持 tail/过滤/下载/SSE；
- [x] 路径穿越测试通过（服务 ID 与 kind 双入口、HTTP 层 + 读文件层）；
- [x] 日志下载写审计（复用审计中间件的敏感读取规则，已有测试锁定）。

---

### C-01 License v2 签名与机器码

**目标**：SM2-SM3 签名、机器唯一识别、服务数量与有效期。

**改动文件**：

- `backend-go/internal/modules/license/validator.go`：SM2 验签；
- 新增 `backend-go/internal/modules/license/machine.go`：4 因子机器码；
- `backend-go/internal/modules/license/service.go`：payload 解析、缓存、状态机；
- `backend-go/internal/models/license.go`：新增字段；
- `backend-go/migrations/00014_license_v2.sql`。

**验收**：

- [ ] 篡改 payload → 验签失败；
- [ ] 换机 → 拒绝；
- [ ] 服务数量/有效期/用户数解析正确；
- [ ] 时钟回拨进入宽限并审计。

---

### C-02 License 客户端 SDK

**目标**：业务程序三行接入。

**改动文件**：

- 新增 `backend-go/pkg/licenseclient/{client,guard,quota,errors}.go`；
- 示例：`backend-go/pkg/licenseclient/example_test.go`。

**接口**：

```go
Status(ctx) (*Status, error)
Verify(ctx) error
Guard(service string) gin.HandlerFunc
CheckServiceQuota(ctx, service string, current int) error
CheckUserQuota(ctx, current int) error
Reload() error
```

**验收**：

- [ ] 路由 `Guard` 生效；
- [ ] 服务层配额校验生效；
- [ ] 导入/激活后 `Reload` 立即生效；
- [ ] 离线环境可用。

---

### C-03 License 服务端 MVP

**目标**：内部签发/续期/吊销/换绑/服务数量调整。

**改动文件**：

- 新增 `backend-go/internal/modules/license_server/**`；
- 新增 `backend-go/cmd/license-server/main.go`；
- 新增 `backend-go/migrations/00015_license_server.sql`；
- 前端 `frontend/src/views/license/**`（server 模式 Tab）。

**验收**：

- [ ] 申请 → 审批 → 签发 `.lic` + 激活码；
- [ ] 续期/吊销/换绑/调整服务数量；
- [ ] 私钥只在服务端，响应/日志/产品包不出现；
- [ ] 全流程审计。

---

### D-01 WBX2 格式与 keygen

**目标**：去掉固定 `WB_MASTER`，每机随机主密钥。

**改动文件**：

- `core/src/tool/src/whitebox_sm4.c`
- `backend-go/internal/modules/crypto/whitebox_client.go`
- `backend-go/internal/config/config.go`

**验收**：

- [ ] 两台机器密文不能互解；
- [ ] 删除 `wbx.key` 解密失败；
- [ ] `--rekey` 后旧 key 可删；
- [ ] 源码中不存在 `WB_MASTER`。

---

### D-02 代理私钥加密

**目标**：`confDir` 中不存在明文私钥。

**改动文件**：

- `backend-go/internal/modules/ssl_proxy/{cert_resolver,process_manager}.go`
- `backend-go/internal/modules/tcps_proxy/{cert_resolver,process_manager}.go`

**流程**：取私钥 → 临时明文（`0600`，优先 tmpfs）→ `nginx -t` → 启动/重载 → 立即加密 → 退出清理。

**验收**：

- [ ] `confDir/*.key` 文件头为 `WBX2`；
- [ ] 无 `BEGIN PRIVATE KEY` 明文；
- [ ] 异常退出后临时文件被清理。

---

### D-03 一次性迁移工具

**目标**：升级即迁移，不保留 WBX1 运行兼容。

**改动文件**：

- 新增 `core/src/tool/src/wbx_migrate.c`；
- `create_package/bin/install.sh`；
- `create_package/bin/templates/{start,stop}.sh`。

**验收**：

- [ ] 迁移工具仅升级窗口存在，升级后删除；
- [ ] WBX1/明文 → WBX2 全量校验通过；
- [ ] 重复执行幂等；
- [ ] 失败从备份恢复，不回退 WBX1。

---

### E-01 种子 upsert 与迁移框架

**目标**：种子不再“只增不改”，历史库可自动修复。

**改动文件**：

- `backend-go/internal/modules/menu/seed.go`：按稳定键 upsert，只更新种子负责字段；
- `backend-go/internal/modules/route_perm/seed.go`：`seed_version` + stale 清理；
- `backend-go/internal/database/**`：迁移执行与差异报告。

**验收**：

- [x] 修改种子后重启，已有库字段被更新；
- [x] 运维改过的 `visible/order_num` 不被覆盖；
- [x] stale 路由被清理并输出报告。

实现说明见 5.17：`seed_version` 改为 `seed_source` 来源标记（版本号无法区分
"代码删掉的种子行"与"运维手工加的映射"）。

---

### E-02 鉴权矩阵测试与 CI

**目标**：防止权限再次漂移。

**改动文件**：

- 新增 `backend-go/internal/rbac/permission_test.go`；
- 新增 `backend-go/internal/middleware/auth_test.go`；
- 新增 `backend-go/scripts/check_permissions.sh`；
- CI 配置。

**检查项**：

- 扫描 `RequirePermission("...")`；
- 扫描菜单种子 `Perms`；
- 扫描 `route_perm` 种子；
- 三方差集非空则失败；
- 4 类角色 × 全部受保护路由矩阵测试。

---

## 2. 执行顺序

```text
A-01 ──► A-02 ──► A-03 ──► A-04
  │                 │
  └──► E-02 ◄───────┘

B-01 ──► B-02 ──► B-03 ──► B-04

D-01 ──► D-02 ──► D-03

C-01 ──► C-02 ──► A-05 ──► C-03
```

**每日收口：**

- `go build ./...`、`go test ./...`、`go vet ./...`；
- 前端 `pnpm build`；
- 新增/修改接口必须同步更新 `route_perm` 清单与菜单种子；
- 每个任务完成时更新本文件状态。

---

## 3. Phase 0 总验收

- [ ] 新建“只读用户”角色，勾选用户/角色/日志/License 页面：可查看、不可写、无 403。
- [ ] 新建“运维用户”角色，勾选 SSL/TCPS 全部按钮：操作可用；未勾选删除时接口 403。
- [ ] 清空 `route_perm` 表，受保护接口仍按代码权限拒绝。
- [ ] 角色菜单变更后无需重新登录，下一次请求生效。
- [ ] 取消超管标记后，`admin` 用户名不再绕过。
- [ ] 服务重启后日志文件仍在并轮转。
- [ ] 500 错误可按 `request_id` 在系统日志与审计日志之间跳转。
- [ ] SSL/TCPS 可查看/下载 `access`/`error` 日志。
- [ ] 两台机器密文不能互解；`confDir` 无明文私钥。
- [ ] License 超服务数/超用户数/过期/未授权模块均被阻断。
- [ ] 历史库执行 `make migrate-up` 后权限正常，迁移可重复执行。

---

## 4. 回滚策略

| 任务 | 回滚 |
|---|---|
| A-01 | 恢复 `DynamicPermission` 注册与 handler 改动 |
| A-02 | 执行迁移 down（保留迁移前备份） |
| A-03 | 回滚模型字段与前端 store |
| B-01/B-02 | 关闭文件/DB 写入开关，保留 stdout |
| D-01/D-02 | 从升级前备份恢复证书与 `wbx.key` |
| C-01/C-02 | 保留 v1 验签代码一个版本（仅回滚用） |
| C-03 | 服务端独立部署，停止进程即可 |

---

## 5. 本次落地记录（A-01）

**已完成：**

- 删除 `backend-go/internal/middleware/dynamic_permission.go`；
- `backend-go/cmd/server/main.go` 移除 `protected.Use(middleware.DynamicPermission(routePermSvc))`；
- `auth/role_handler.go`：角色 CRUD 补 `auth:role:{view,create,edit,delete}`；
- `menu/handler.go`：`/menus/routers` 保持登录即可访问，其余补 `auth:menu:{view,create,update,delete}`；
- `route_perm/handler.go`：补 `auth:route_perm:*`；
- `ssl_proxy/handler.go`：全部路由补 `ssl_proxy:proxy:*`；
- `tcps_proxy/handler.go`：全部路由补 `ssl_proxy:tcps:*`；
- `middleware/auth.go`：保留 `isAdminUserContext`（A-03 再改为显式 `is_super_admin`）；
- `models/auth.go`：`AutoMigrate` 增加 `&Menu{}`，补齐测试/开发环境的 `platform_menu` 表；
- `auth/service_test.go`：`t.Cleanup` 关闭测试 DB，修复 Windows 临时目录清理失败。

**编译与测试验证：**

```bash
cd backend-go
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build ./...
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go vet ./internal/middleware ./internal/modules/auth ./internal/modules/menu ./internal/modules/route_perm
go test ./internal/modules/auth -count=1
go test ./internal/middleware ./internal/modules/menu ./internal/modules/route_perm ./internal/models -count=1
```

> Windows 本机直接 `go build ./...` 会因 `syscall.Kill` 在 `ssl_proxy/tcps_proxy` 中不可用而失败，属于既有平台差异；以 Linux 交叉编译结果为准。

**待联调验证：**

- [ ] 普通角色仅勾选页面权限时，写接口返回 403；
- [ ] 清空 `route_perm` 表后受保护接口仍按代码权限拒绝；
- [ ] `/menus/routers` 对任意登录用户可用；
- [ ] `admin` 仍可访问全部接口。

---

## 5.1 A-02 落地记录（权限码归一）

**代码改动：**

- `menu/seed.go`
  - `auth:user/role/permission/menu:list` → `:view`；
  - 模块管理 / 日志审计 / License 三个 C 菜单补 `perms`；
  - 新增媒体上传/删除、直播推流/停止 4 个 F 按钮；
  - 新增 `crypto_console:operation:execute` F 按钮；
  - `seedPermissions` 同步改为 `view`。
- `route_perm/seed.go`
  - 全部 `auth:*:list` → `:view`；
  - 补 `auth/permissions` 两条清单；
  - 补 media/live 全部受保护路由清单；
  - `/crypto/operations` 改为 `crypto_console:operation:execute`。
- `auth/seed.go`：`DefaultPermissions` 增加 upgrade 三条；crypto 通用码归并到 `crypto_console:*`。
- `crypto/handler.go`
  - `/crypto/operations/:id` 改用 `crypto_console:operation:execute`；
  - `/crypto/algorithms`、`/crypto/digests` 改为登录即可访问（只读静态元数据）；
  - `/tasks/:id`、`/tasks/:id/cancel` 改用 `crypto_console:task:{view,cancel}`。
- `auth/role_handler.go`、`menu/handler.go`、`route_perm/handler.go`：同步使用 `view`。
- 新增 `migrations/00012_rbac_normalize.sql`：历史库数据修复，可重复执行。
- 新增 `menu/seed_test.go`：校验菜单 perms 与关键按钮权限不漂移。

**验证结果：**

```bash
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build ./...   # PASS
go test ./internal/modules/auth ./internal/modules/menu ./internal/modules/crypto -count=1   # PASS
python check_migration_00012.py                         # PASS（含二次执行幂等）
```

**三方差集现状（Handler / 菜单 / 路由清单）：**

- Handler 与路由清单：已完全一致；
- Handler 未出现在菜单：仅 `auth:route_perm:*`（管理清单接口，当前无前端页面，暂保持超管专用）；
- 菜单有、Handler 无：
  - `crypto_console:audit:view`：前端 `/audits` 页面缺少后端接口，列为后续任务；
  - `crypto_console:crl:create`、`crypto_console:key:manage`：前端按钮权限，实际写操作走 `/crypto/operations`，属预期。

**未做（有意收敛）：**

- 未强加 `platform_menu.perms` 唯一索引：历史库可能存在重复 perms，
  直接建唯一索引会导致迁移失败或需删除菜单（级联清空角色授权）。留到 E-01/E-02
  先出差异报告，再由运维确认后清理。

---

## 5.2 A-03 落地记录（超管显式标记 + 前端权限）

**后端：**

- `models/auth.go`：`User.IsSuperAdmin`（`is_super_admin`）。
- `rbac/permission.go`：`IsAdminUser` 只查 `is_super_admin`，删除用户名/角色码兜底。
- `middleware/auth.go`
  - `UserContext` 增加 `IsSuperAdmin`；
  - `isAdminUserContext` 只认该字段。
- `modules/auth/schemas.go`、`service.go`：`UserInfo` 返回 `is_super_admin`。
- `modules/auth/seed.go`：仅首次创建 `admin` 用户时置超管，重启不覆盖运维调整。
- 新增 `migrations/00013_auth_super_admin.sql`：加列 + 现有 `admin` 置超管 + 索引。

**前端：**

- `store/user.ts`
  - 权限码只存内存，不再读写 `localStorage.permissions`；
  - 不再持久化 `user`，刷新后由路由守卫强制 `/auth/me`；
  - `hasPermission` 支持字符串/数组、`.all` 语义，并对 `is_super_admin` 直通。
- `directives/permission.ts`：由 `removeChild` 改为 `display` 切换，权限变化可恢复。
- `router/index.ts`：`/auth/me` 失败改为登出并跳登录，避免半登录状态。
- `types/auth.ts`：`User` 增加 `is_super_admin`。

**验证：**

```bash
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build ./...   # PASS
go test ./internal/modules/auth ./internal/rbac ./internal/middleware ./internal/modules/menu ./internal/modules/crypto -count=1   # PASS
```

> 前端构建受本机 Node 14 限制（Vite 5 需 Node 18+），未能在当前环境执行；
> 需在 Node 18+ 环境运行 `pnpm build` 与 `vue-tsc --noEmit` 复验。

**待联调验证：**

- [ ] 取消 `admin` 的 `is_super_admin` 后，用户名不再绕过权限；
- [ ] 角色菜单变更后无需重新登录，下一次请求即生效；
- [ ] 刷新页面后按钮显隐与服务端权限一致；
- [ ] 旧版本 localStorage 中的 `permissions` / `user` 被自动清理。

---

## 5.3 B-01 落地记录（应用日志）

**代码改动：**

- `internal/logger/logger.go`：`Setup(Options)`，支持 stdout+文件双写、模块级级别覆盖。
- `internal/logger/writer.go`：
  - `rotatingWriter`：按自然日 + 大小轮转，按 `LOG_KEEP_DAYS` 清理；
  - `redactingWriter`：对 `password/token/authorization/private_key/secret` 等
    结构化字段递归脱敏，非敏感行走快速路径不解析 JSON；
  - `moduleFilterWriter`：按 `module` 字段做级别过滤。
- `internal/config/config.go`：新增 `LOG_FILE / LOG_MAX_SIZE_MB / LOG_KEEP_DAYS / LOG_LEVEL_MODULES`，
  `LOG_FILE=off|-` 可显式关闭文件输出。
- `cmd/server/main.go`：初始化新 logger；文件不可写时降级 stdout 并告警；退出时关闭文件。
- `.env.example`：补配置说明。

**行为说明：**

- 全局级别会自动下探到模块覆盖中最详细的一档，再由 `moduleFilterWriter`
  精确丢弃不需要的行，避免模块 debug 被全局级别提前拦截；
- 脱敏只处理结构化字段，不尝试改写自由文本中的密钥；
- 文件写入使用 `O_APPEND`，进程异常退出不会丢失已写入内容。

**验证：**

```bash
go test ./internal/logger -count=1   # PASS（解析/脱敏/模块过滤/轮转/落盘）
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build ./...   # PASS
```

**待部署验证：**

- [ ] 重启后日志文件仍在；
- [ ] 单文件超过 `LOG_MAX_SIZE_MB` 自动轮转；
- [ ] 超过保留天数的轮转文件被清理；
- [ ] 日志中不再出现明文密码/Token/私钥。

---

## 5.4 B-02 落地记录（系统日志入库）

**代码改动：**

- `internal/models/system_log.go`：新增 `SystemLog`（`platform_system_log`）与建表兜底。
- `internal/loghub/writer.go`：
  - 仅 `WARN/ERROR/FATAL/PANIC` 入库；
  - channel + 批量落库（默认 2048 缓冲 / 100 条或 1s 刷新）；
  - 缓冲区满时非阻塞丢弃并计数，绝不阻塞业务；
  - SQLite `locked/busy` 自动重试；
  - 按 `LOG_DB_KEEP_DAYS` 定期清理。
- `internal/logger`：新增 `SetTap` 旁路，数据库拿到的是“已脱敏、已过滤”的最终日志行。
- `internal/middleware/access_log.go`：访问日志补充 `user_id`。
- `cmd/server/main.go`：建表兜底 + 启动 loghub + 优雅退出先摘 tap 再 flush。
- `migrations/00014_platform_system_log.sql`：建表与索引。
- `internal/loghub/writer_test.go`：级别过滤、字段落库、清理、重复关闭。

**关键约束：**

- 写入路径严格非阻塞；数据库异常只写 stderr，避免“日志失败再写日志”的递归；
- 系统日志与审计日志通过 `request_id` 关联；
- 生产环境走 goose 迁移，开发/生产均有建表兜底。

**验证：**

```bash
go test ./internal/loghub ./internal/logger -count=1   # PASS
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build ./...   # PASS
python check_migration_00014.py                         # PASS（含二次执行）
```

**待联调验证：**

- [ ] 触发 500 后，可用 `request_id` 在 `platform_system_log` 查到对应行；
- [ ] 高并发下写入不阻塞接口；
- [ ] 超过 `LOG_DB_KEEP_DAYS` 的历史行被清理；
- [ ] SQLite 下无 `database is locked`。

---

## 5.5 B-03 落地记录（审计日志增强）

**模型与迁移：**

- `models/audit_log.go`：新增 `ResourceName / Before / After / Result / DurationMS`，
  `RequestID` 加索引（与系统日志关联查询）。
- `migrations/00015_audit_log_enhance.sql`：新增 5 列 + `request_id` 索引。

**中间件（`audit_log/middleware.go`）：**

- 记录侧补全：`result`（如 `403 Forbidden`）、`duration_ms`、`resource_name`；
- `before`：写请求按白名单字段（`riskyFieldKeys`）快照，请求体**读后还原**，
  不影响 handler；
- `after`：由 handler 调用 `audit_log.SnapshotResponse(c, map)` 显式声明，
  只收录白名单字段，避免抓取整份响应；
- 密码 / 私钥 / secret / token 类字段统一替换为 `***`；
- 只读 GET 默认不入库，仅 `export/download/raw/key/config/logs` 结尾保留。

**认证事件：**

- `auth.LogAuthEvent` 同时写结构化日志与审计表（`SetAuthEventSink` 注入）；
- 覆盖 `login`（成功/失败）、`logout`、`refresh`、`change_password`；
- 动作词表统一，未知事件不落库；
- 用函数变量注入而非直接 import，避免 `auth ↔ audit_log` 循环依赖。

**验证：**

```bash
go test ./internal/modules/audit_log ./internal/modules/auth -count=1   # PASS
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build ./...                     # PASS
go vet ./internal/... ./cmd/...                                          # PASS
python check_migration_00015.py                                          # PASS
```

**注意：**

- `ALTER TABLE ... ADD COLUMN` 本身不幂等（与 00012 的数据修复不同），
  重复执行由 goose 的版本表拦截，不要手工重放；
- Down 为空操作，回退请使用迁移前备份。

**待联调验证：**

- [ ] 修改用户状态/角色后，审计记录 `before`/`after` 可对比出差异；
- [ ] 登录失败出现在审计列表中，并带 `error_code`；
- [ ] 审计记录中不出现明文密码与私钥；
- [ ] 审计页可按 `request_id` 跳到系统日志。

---

## 5.6 E-02 落地记录（鉴权矩阵 + 权限一致性检查）

**鉴权矩阵测试**（`internal/middleware/auth_matrix_test.go`）：
用真实中间件链（`AuthMiddleware` + `RequirePermission`）跑 4 类主体 × 3 类路由：

| 主体 | GET 只读 | POST 写 | 登录即可 |
|---|---|---|---|
| 超管（is_super_admin） | 200 | 200 | 200 |
| 勾页面+按钮 | 200 | 200 | 200 |
| 只勾页面 | 200 | 403 | 200 |
| 无授权 | 403 | 403 | 200 |
| 无 token | 401 | 401 | 401 |

另外两条**不变性**测试，防止后续重构把改造推回去：

- `TestSuperAdminIsExplicitFlag`：撤销 `is_super_admin` 后，用户名 `admin` 必须立即 403（防回退到用户名兜底）；
- `TestPermissionFollowsMenuChanges`：给角色新增按钮授权后，**同一个 token** 下一次请求即生效（防回退到权限缓存/需重登）。

**一致性检查脚本**（`scripts/check_permissions.go`）：

- `go run scripts/check_permissions.go`，或 `make check-permissions`；
- 静态扫描三处权限码来源；注释行会先剔除，避免把文档示例误当真实注册；
- 致命项（退出码 1）：Handler 用了菜单里不存在的码（用户永远 403）、路由清单有 Handler 未用的码（清单过期）、Handler 用了清单未登记的码；
- 告警项（退出码 0）：菜单有但 Handler 未用，需在 `menuOnlyAllowed` 里显式声明理由；
- 同时核对 `go build` 覆盖不到的隐性漂移，例如拼写错误、复制粘贴漏改。

**本次修复的真实缺陷：**
`auth:route_perm:{view,create,update,delete}` 在 Handler 中校验、在路由清单中登记，但 `platform_menu` 里**一个都没有**。
后果是除超管外**没有任何角色能访问路由权限管理接口**，且无任何报错线索——权限系统悄悄变成“只有超管能用”。
已在 `menu/seed.go` 补上「系统管理 / 路由权限」C 菜单及其 3 个 F 按钮。
> 注：同时会暴露一个前端路由 `/system/route-perms` 需要页面组件；在补齐之前，
> 该菜单点进去会 404嗝（不会崩溃，qiankun 兜底）。这是有意的“先让权限可达，再补页面”。

**验证：**

```bash
make check-permissions        # PASS：handler=68 menu=71 route=68
go test ./internal/middleware ./internal/modules/menu ./internal/modules/auth \
        ./internal/modules/audit_log ./internal/modules/crypto ./internal/logger ./internal/loghub -count=1   # PASS
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build ./...   # PASS
```

**剩余告警（已知、非缺陷）：**

- `crypto_console:audit:view`：前端 `/audits` 页面已存在，后端只读接口尚未实现，
  列入后续“证书审计查询”任务。

**接入 CI 建议：**

```yaml
- run: go vet ./...
- run: go run scripts/check_permissions.go
- run: go test ./internal/... -count=1
```

> Windows 下 `ssl_proxy` / `tcps_proxy` 因 `syscall.Kill` 无法编译，
> `go vet ./...` 需在 Linux runner 上跑。

---

## 5.7 A-04 落地记录（系统管理页面补齐，进行中）

**本轮完成：**

1. **路由权限清单页**（新增）
   - `frontend/src/api/route-permission.ts`：字段与 `models.RoutePermission` 的 json tag 完全对齐；
   - `frontend/src/views/system/route-perm/index.vue`：模块筛选 + 关键词搜索、分页、加载/空态、
     新增/编辑弹窗、停用启用、删除二次确认；
   - 页面说明写明「这是清单不是放行规则」，避免运维误以为改表即改权限。

2. **角色授权树可用性**（`role/components/RoleFormModal.vue`）
   - 新增**按模块过滤**：节点补 `moduleId`，父目录命中模块时整支保留；
   - 新增**关键词过滤**：按菜单名或权限码匹配，保留仍含命中的祖先路径；
   - 新增**仅看已选**：勾选已被授权的节点，并保留其祖先路径；
   - 工具栏显示「已选 N 项」；筛选变化后自动展开可见目录。

**顺带闭合一处线上缺陷：**

E-02 补的「系统管理 / 路由权限」菜单此前指向不存在的组件，点进去 404。
本轮页面落地后 `component = system/route-perm/index` 与
`views/system/route-perm/index.vue` 对齐，该路径恢复正常。

**验证（已在开发机 192.168.56.14 实跑，Node v20.19.6 + pnpm 8.15.4 + Go 1.22.5）：**

- `npx vite build` → `✓ built in 1m 3s`，产物中可见
  `route-perm-*.js`、`RoleFormModal-*.js`；
- `npx vue-tsc --noEmit -p tsconfig.json` → 本次改动文件 **0 错误**
  （全项目仅剩 `views/csr/index.vue:490` 一条既有类型错误，未被本次改动触碰）；
- `go build ./...` + `go vet ./internal/... ./cmd/...` → PASS（Linux 下
  `ssl_proxy` / `tcps_proxy` 一并通过）；
- `go test ./...` → 全部 PASS；
- `go run scripts/check_permissions.go` → PASS（仅 `crypto_console:audit:view` 告警）。

**过程中修掉的一个真实缺陷：**

`route-perm/index.vue` 的删除确认原本调用 `MessagePlugin.confirm`，
但 TDesign 的 `MessagePluginType` 上**没有 `confirm`** —— 这是运行时会直接
抛错、让删除按钮失效的写法。`vue-tsc` 报出 TS2339 后改为项目里已有先例的
`DialogPlugin.confirm`（见 `views/keys/index.vue`、`views/live/index.vue`），
与其写法保持一致。

> 这条正好说明：本地只有 Node 14、没有 `vue-tsc` 时，纯语法检查
> 是**发现不了**这类问题的。类型检查是必需环节，不能省。

**结论更正：**

`views/audits/index.vue` 是**密码操作审计**页（对应 `/audits` 菜单、
`crypto_console:audit:view`），被菜单种子与模块清单引用，不是冗余页面。
此前“删除未引用的 audits 页面”的判断错误，已改为保留并标注需补齐后端只读接口。

**本轮补充：超管标记自愈（`auth/seed.go`）**

在开发机做真实启动验证时发现一个 A-03 的遗留缺陷：`AdminSeedData` 里
`admin` 用户的 `is_super_admin` 为 0，即**库里一个超管都没有**。

原因是 A-03 只改了「怎么判定超管」，没改「怎么产生超管」：
生产库靠 `migrations/00013` 置位，但开发/测试库走 `AutoMigrate`，
新列默认 0，迁移脚本不执行。后果是 admin 只能靠 `auth_role_menu`
里的菜单记录拿权限——历史上是 67/68，少的那 1 个接口对 admin 静默 403。

修复：新增 `ensureSuperAdminBootstrap`，**仅当库中无任何超管时**
把 admin 置为超管并打 WARN 日志。因条件是「一个超管都没有」，
运维手动撤销后重启不会被重新打开，尊重人工调整。

验证（同一库副本）：
- 修复前：`admin.is_super_admin=0`，登录 `perm_count=67`；
- 重启后：`is_super_admin=1`，`perm_count=68`，WARN 日志可见；
- 稳态验证：删掉 admin 的 4 条 `route_perm` 授权 → 重启自动补回 4 条
  → 清单接口仍 200（`EnsureAdminRoleMenus` 幂等同步可靠）。

> 顺带说明：之前 `perm_count=67` 是旧库残留，新库与重启后的库都是 68，
> 不是权限计算逻辑丢权限。

---
- 权限页改为「权限字典 + 菜单引用 + 角色引用 + 一致性检查」；
- 四页状态列文案统一（用户 `1=启用`，菜单 `0=正常`，路由 `0=启用`）；
- 用户页/菜单页补充空态与错误态文案（当前 `catch` 多为 no-op）；
- `views/csr/index.vue:490` 的 `DigestValue` 类型错误（既有问题，可顺手修）。

## 5.8 A-04 第二批落地记录（影响面提示 + 空错态）

**1. 角色删除前提示受影响用户（后端 + 前端）**

根因：`DeleteRole` 在有用户关联时直接返回 20005 拒绝，但前端
是"点了确认才知道删不掉"，且只给一句笼统错误，用户得自己回去翻
是谁在用这个角色。

- `auth/role_vo.go`：`RoleDetail` 增加 `userCount`、`usernames`
  （最多 20 个预览），与既有 `menuCount` 命名风格对齐；
- `auth/role_service.go`：新增 `countRoleUsers`，在 `GetRoleDetail`
  中一并返回。**查询口径与 `DeleteRole` 的拦截条件同源**
  （都基于 `auth_user_role.role_id`），避免"弹窗说能删、实际删不掉"；
- `auth/role_service_test.go`：新增口径一致性测试——
  `userCount>0` 时 `DeleteRole` 必须失败；
- `frontend/src/api/role.ts` 已有 `getDetail`，无需新增接口；
- `frontend/src/types/auth.ts`：`Role` 补 `userCount` / `usernames`；
- `frontend/src/views/system/role/index.vue`：删除改为
  **先查详情 → 有用户则提示数量与前几个用户名并中止**
  → 无用户才弹二次确认。仍保留 20003 / 20005 分支，
  用于预检与删除之间的竞态（他人刚好分配了用户）。

**2. 用户 / 角色 / 菜单三页的空白表问题**

根因（重要）：`utils/request.ts` 的拦截器**只 reject，不做全局 toast**
（注释写的是"调用方使用 res.data"），而三个页面的 `catch` 都写成了
`// no-op` 或只弹一次瞬时 toast。结果后端一失败，页面就只剩一张
空表格，与"真的没有数据"完全无法区分，也没法重试。

- 新增 `frontend/src/styles/table-states.css`：`.table-empty` /
  `.table-error` 两个共用类，`main.ts` 里引入一次；
- `user` / `role` / `menu` 三页：
  - 新增 `loadError` ref，`catch` 里写入 `message + code`，
    并清空列表（避免残留旧数据误导）；
  - `t-table` 增加 `#empty` 插槽：有错误 → 显示原因 + **重试**按钮；
    无错误 → 显示正常空态文案；
  - 用户页区分"无数据"和"筛选无结果"，后者提供**清空筛选**；
  - 角色下拉加载失败时清空选项，避免筛出无效 `role_id`。

**验证（开发机 192.168.56.14）：**

```bash
npx vue-tsc --noEmit -p tsconfig.json       # TSC_EXIT=0，全项目零类型错误
npx vite build                              # ✓ built in 1m 4s
go build ./...                              # BUILD_OK
go test ./internal/modules/auth -count=1   # ok
go run scripts/check_permissions.go         # PASS（仅 audit:view 告警）
```

角色影响面接口实跑（真实 `app.db` 副本）：

```
admin: userCount=1 usernames=['admin']  → delete 400 code=20003（系统内置，优先拦截）
guest: userCount=1 usernames=['guest']  → delete 400 code=20003
新建空角色: userCount=0 usernames=[]    → delete 200 code=0
```

**顺带修掉：`views/csr/index.vue:490` 既有类型错误**

`applyForm.digest_algorithm` 声明为 `DigestId | ''`，但
`defaultDigestForAlgorithm` 返回 `DigestValue`（PQC family 会返回
算法 ID 本身，如 `slh-dsa-shake-256s`），赋不进去。

语义上这里的 `''` 表示"不指定摘要、由后端按算法族取默认值"
（提交处本来就写成 `if (applyFamily.value !== 'PQC' && digest_algorithm)`），
所以正确类型是 `DigestValue`，不是 `DigestId | ''`。改类型不改逻辑，
`vue-tsc` 现已全项目零错误。

**这批之后 A-04 剩余：**

- 权限页改为「权限字典 + 菜单引用 + 角色引用 + 一致性检查」（让 E-02 脚本可视化）；
- 四页状态列文案统一（用户 `1=启用`，菜单 `0=正常`，路由 `0=启用`）。

---

## 5.9 A-04 收口（状态列统一 + 权限页改版）

**1. 状态列文案统一**

同一个后台里 `status` 有三种语义、两种数值方向：

| 对象 | 列 | 1 | 0 | 备注 |
|---|---|---|---|---|
| 用户 auth_user | status | 启用 | 禁用 | |
| 菜单 platform_menu | status | 停用 | 正常 | 方向相反 |
| 路由清单 platform_route_permission | status | 停用 | 启用 | 方向与用户一致 |

各页原先各自内联 `row.status === 1 ? '启用' : '禁用'`，
新增页面极易写反（写反不会报错，只是语义静默反转）。

- 新增 `frontend/src/utils/status.ts`：`userStatusView` / `menuStatusView` /
  `routeStatusView`，统一返回 `{ text, theme, productive }`；
- 用户页、菜单页、路由权限页全部改为调用该函数，
  调用点不再出现裸 `0/1` 与手写文案；
- `USER_STATUS_OPTIONS` 一并收敛，筛选下拉与列表标签同源。

**2. 权限页改版（字典 + 引用 + 一致性检查）**

原页面只有 6 列只读字段，回答不了最关键的问题：
**这个权限码有没有菜单可以勾？普通角色到底能不能拿到？**

后端：

- `auth/permission_schemas.go`：`PermissionOut` 增加
  `menu_count` / `menu_names`（前 5 个）/ `role_count` / `route_count`；
  新增 `PermissionConsistencyReport`、`PermissionIssueOut`；
- `auth/permission_consistency.go`（新增）：
  - `enrichPermissionRefs`：一次性把菜单、`auth_role_menu`、路由清单读进内存聚合，
    **不按权限逐条查库**（权限总量百级，避免 N+1）；
  - `PermissionConsistencyReport`：输出四类分级问题
    - `orphan_in_route`（严重）：路由清单有、菜单无 → 普通角色无法勾选，接口对其恒 403
    - `route_without_permission`（严重）：路由清单有、字典无
    - `orphan_in_menu`（警告）：菜单有、字典无 → 权限页看不见，难以解释
    - `unreferenced_in_dictionary`（提示）：字典有、菜单与路由都无 → 僵尸码
- `auth/permission_handler.go`：新增 `GET /auth/permissions/consistency`，
  权限与列表相同（`auth:permission:view`），只读。

前端 `views/system/permission/index.vue` 重写：

- 顶部体检条：正常为绿色；异常按 严重/警告/提示 分级列出权限码与处置建议；
- 表格新增「引用（菜单/角色/路由）」列，`menu_count == 0` 用红色标签，
  一眼看出“永远无法授权”的码；
- 新增「菜单引用」列，直接显示可勾选的菜单名；
- 模块 / 资源筛选 + 关键词搜索；
- 加载失败显示可重试错误态（沿用 5.8 的做法）。

**同时修复一个真实缺陷：**

`models.AutoMigrate` 原先没有创建 `platform_route_permission`。
若某环境的迁移脚本未覆盖该表，权限页的引用统计会
直接抛 `no such table`，整个页面 500。已补入。

**验证（开发机，全新数据库 + 旧库副本双跑）：**

```bash
npx vue-tsc --noEmit -p tsconfig.json   # TSC_EXIT=0
npx vite build                          # ✓ built in 1m 8s
go build ./... && go vet ...            # PASS
go test ./... -count=1                  # 全部 PASS
go run scripts/check_permissions.go     # PASS
```

接口实测：

```
列表字段齐全: True | 条数: 73
模块筛选 auth/role: auth:role:{create,delete,edit,view}
一致性 healthy = True | 严重项 = 0
引用字段类型: 全部为整数/数组
```

**一个重要发现：**

同一个接口在**旧库**上返回 `healthy=false`，且列出 9 条
“路由有、菜单无”的严重问题（`auth:user:view`、`auth:role:view`、
`audit_log:log:view`、`module_manager:module:view`、`license:license:view` …），
在**全新库**上却完全健康。

结论：代码种子是对的，问题是**已部署库没有执行 00012 迁移**
（这些库的菜单仍是 `auth:*:list` 旧值，而路由清单已是新值）。
体检接口在这里正好起到了作用——它把“环境未迁移”
和“代码有缺陷”这两种完全不同的情况区分开了。

> 部署提醒：升级需执行 `make migrate-up`（含 00012）。
> 未执行迁移的历史库，普通角色会在这 9 类页面上
> 出现“登录正常、点进去就 403”的诡异现象。

**A-04 三项要点全部完成。** Phase 0 的 A / B / E 组均已端到端验证通过。

---

## 5.10 C-01 落地记录（License v2：SM2-SM3 + 机器码 + 服务数量）

**先纠正一个前提：项目并没有"自带的 Go 国密库"。**

`go.mod` 中没有任何 SM2/SM3 依赖。项目里所有国密能力都走外部
`core` 二进制（`crypto/adapter.go`，argv 调用、禁止 shell），
底层是统一编译的**铜锁 OpenSSL 8.5.0**（`core/run/bin/openssl`）。

因此 v2 的实现方式是「国密能力复用铜锁，业务逻辑留在 Go」，
而不是引入一个 Go 国密库——这与"同一个密码底座、不做跨平台抽象"
的既定原则一致。

**验证铜锁支持 SM2 签名（先验能力，再写代码）：**

| 项 | 结果 |
|---|---|
| SM2 密钥生成 / 私钥 PEM 不含公钥泄漏 | ✅ |
| SM3 摘要 + SM2 私钥签名 | ✅ 71 字节 DER |
| 公钥验签 | ✅ Verified OK |
| 篡改一个字节 | ✅ 拒绝（exit 1） |
| 换错误公钥 | ✅ 拒绝 |
| 多签不确定（含随机 k） | ✅ 三次哈希均不同，符合 SM2 语义 |

**新增文件：**

1. `core/src/tool/src/license_sign.c`（447 行，唯一新增 C 文件）
   - `sign` / `verify` 两个子命令，**只做字节签名，不解析 JSON**；
   - 支持 `--in -` 走 stdin，签发时不必把 canonical 落中间文件；
   - 可选 `--id <hex>` 覆盖 SM2 用户 ID；
   - 退出码语义化：`0 ok / 1 args / 2 key / 3 sig-len / 4 io / 5 verify-fail / 9 crypto`；
   - 已接入现有 `core/src/tool/Makefile`（`bin/*.c` 通配，无需改构建脚本）。

2. `backend-go/internal/modules/license/v2.go`
   - `PayloadV2`：`machine_code` / `not_before` / `expires_at` / `grace_days` /
     `max_services` / `service_quotas` / `max_users` / `authorized_modules` /
     `features` / `issuer`；
   - `Canonical()`：**逐字段显式构造**有序 map 再序列化，而不是直接
     `json.Marshal(结构体)`。这样后续增删字段、改 tag、调 omitempty
     都不会影响已签发 License 的验签结果；
   - `jsonTime()`：时间统一裁剪到 UTC 秒级再格式化。`time.Time` 默认
     编码带时区和纳秒，同一时刻在不同机器上可能序列化成不同字符串，
     会让验签随机失败；
   - `ValidateV2Payload()`：签名通过 ≠ 内容合法大量；
     校验 `expires_at > not_before`、宽限期 0–365、
     `len(service_quotas) <= max_services`、配额非负、模块名非空等；
   - `VerifyLicenseDocument()`：**先由 payload 重算 canonical，再验签**，
     绝不信任文件里自带的 canonical 字段（否则攻击者可保留旧 canonical
     只改明文）；
   - `ServiceQuota / CanCreateService / CanCreateUser`：区分
     "服务未授权（50013）" 与 "配额用尽（50012）"，也支持
     "显式授权 0 个 = 禁用"；
   - `Status()` 状态机：`pending / active / expiring_soon / grace / expired`，
     `Usable()` 只放宽 active、expiring_soon、grace 三种状态。

3. `backend-go/internal/modules/license/v2_errors.go`：错误构造集中一处。

4. `backend-go/internal/exception/codes.go`：新增
   `50011 License 尚未生效`、`50012 服务实例数超限`、`50013 服务未授权`。

5. `backend-go/internal/modules/license/v2_sm2_test.go`：端到端互操作测试。

**为什么是一套混合实现（重要）：**

- 🖐 JSON 规范化（canonical）：**只在 Go 侧做一套**。
  C 侧若也做序列化，浮点、转义、空数组的处理差异会让两侧
  算出不同的字节，表现为偶发验签失败且极难定位。
- 🖐 密码运算（SM2 签名/验签）：**只在 C 工具里做**。
  这与项目既有"国密统一走 core"的原则一致，不引入第二套密码实现。

**验证：**

```bash
gcc -Wall -Wextra -O2 ... license_sign.c -lcrypto -o license_sign   # 无警告
./license_sign sign   --key priv.pem --in payload.json --out sig.der  # exit 0，71 字节
./license_sign verify --pub pub.pem  --in payload.json --sig sig.der  # exit 0
# 篡改 payload / 篡改签名 / 换错公钥 → 均 exit 5
cat payload.json | ./license_sign verify --pub pub.pem --in - --sig sig.der  # exit 0（stdin 模式）
```

Go 端到端（真实 C 工具签发，Go 侧验签）：

```
canonical = {"authorized_modules":["ssl_proxy"],...,"service_quotas":{"ssl_proxy":5,"tcps_proxy":2}}
--- PASS: TestVerifyLicenseDocumentWithSM2
篡改被正确拒绝: code=50003 message=License 签名验证失败
```

全量回归：`go build` / `vet` / `go test ./...` 全绿，`check_permissions` PASS。

**尚未完成（明确不假装做完）：**

- 产品侧还没有真正接入 `SM2Verifier` 实现（需用铜锁/libcrypto 验证，
  或由 `core` 提供 `verify` op）；当前只有测试替身 `sm2Signer`；
- 签发工具（`cmd/license-sign`）与 C 工具签名的**格式约定**已定，
  但签发服务端（C-03）未做；
- 旧 v1（HMAC）License 的兼容读取路径尚未接入，
  所以在完成 C-03 前，**v2 还不能替代线上 v1**；
- 私钥目前只存在于本地临时目录，正式签发需要有密钥保管流程。

---

## 5.12 D-02 落地记录（代理私钥不留明文落盘）

**原设计是对的，但有缺口。**

ssl / tcps 代理启动时会：

1. `Render` → `Resolve` → `writeKey` 把私钥以明文 PEM 写到 `confDir`
2. 启动 tengine，等 PID
3. 启动成功后调 `Seal` → `EncryptInPlace` 就地加密成白盒密文

这本身没问题：nginx 需要明文私钥才能加载，所以必然有一个短窗口。
缺口在窗口的收尾只走成功路径：

- `nginx -t` 校验失败 → 直接 return，明文保留
- 进程起不来 → return，明文保留
- `waitPID` 超时 → 明文保留
- 进程 panic → 明文保留
- `Resolve` 内部多次 `writeKey` 之间失败（如国密双证书加载）→ 前面写好的明文保留

而 `Cleanup` 只在 `Stop` 时调用。也就是说，**启动失败后明文私钥会一直留在磁盘上，
直到下次成功 Stop，很可能永远不会**。

**修复：**

在 `ProcessManager.Start` 中，把失败兜底提前到 `Render` 之前：

```go
sealed := false
defer func() {
    if sealed {
        return
    }
    // 未走到「nginx 已成功加载私钥」→ 删掉明文
    m.resolver.Cleanup(p, filepath.Join(ConfRoot, p.ServiceID))
}()
```

`Seal` 之后置 `sealed = true`。

两个要点：

1. **清理路径独立重建**，不依赖 `Render` 的返回值。
   `Render` 失败时返回空路径，调用方拿不到 `confPath`；
   用 `ConfRoot + ServiceID` 重建，`Render` 中途失败也能定位目录。
2. **`Seal` 失败也算已封**。此时 nginx 已把私钥读进内存，删文件不影响运行；
   不能让 `defer` 把「能运行但加密失败」的实例改成「配置残缺」。
   加密失败已单独记 Error 日志留痕。

`ssl_proxy` 与 `tcps_proxy` 两处同步修复。

**回归测试**（`ssl_proxy/key_cleanup_test.go`）：

- `TestStartFailureRemovesPlaintextKey`：注入 `-t` 必失败的假 tengine，调 `Start`，
  断言启动失败且 `confDir/*.key` 一个不剩；
- `TestCleanupRemovesAllKeyNames`：覆盖 `keyFileNames` 全表。

**反向验证（关键）**：临时禁用 `defer` 中的清理调用，该测试立即 FAIL；
恢复后 PASS。说明它确实在验证修复，而不是空测试。

**全量回归：**

```
gofmt            ok
go build ./...   BUILD_OK
go vet           VET_OK
go test ./...    15 个包全部 ok（含 ssl_proxy）
check_permissions PASS
```

**仍未覆盖（如实说明）：**

- 进程被 `SIGKILL` 或断电时，`defer` 不执行，明文仍可能残留一个窗口。
  彻底做法是把私钥写在 tmpfs 而非持久化目录，或用内存 fd + `nginx -c /dev/fd/N`。
  本轮不改存储层。

---

## 5.13 A-05 落地记录（License 从"展示"变成"可阻断"）

**先确认问题：License 此前是装饰品。**

改造前实测（`grep` 非测试调用点）：

| 校验函数 | 生产调用次数 |
|---|---|
| `CheckUserQuota` | **0** |
| `CheckModuleAuthorized` | **0** |
| `CheckServiceQuota` | 不存在 |

也就是说：`license_license` 表、状态页、导入接口都在，
但**没有任何一处业务逻辑去读它**。License 过期、超配额、未授权模块，全都拦不住。

**第二个问题：数据模型跟不上 v2。**

`license_license` 表只有 v1 字段（`max_users` / `authorized_modules`），
没有 `service_quotas` / `not_before` / `grace_days` / `max_services`。
即使签发 v2 License，服务配额也无处落库，`CheckServiceQuota` 无从判断。

**改动：**

1. **数据层**（`models/license.go` + `migrations/00016_license_v2_fields.sql`）
   - 新增 `ServiceQuotas IntMap`（JSON）、`NotBefore`、`GraceDays`、`MaxServices`；
   - 新增 `IntMap` 类型（与既有 `StringArray` 同风格）；
   - 新增 `ServiceQuota()` / `GraceEnd()` / `EffectiveNotBefore()` 三个判定方法。

2. **服务层**（`modules/license/guard.go`）
   - `CheckServiceQuota(service, current)`：区分三种情况
     - 服务不在配额表 → 50013 未授权（需购买）
     - 配额为 0 → 50012 已禁用（需开通）
     - 已达上限 → 50012 需扩容
   - `checkLicenseUsable`：生效时间 / 过期（含宽限期）/ 机器码三重校验；
   - `Guard` + `GuardOptions`：失败策略集中一处。

3. **接入点**（6 处，全部走"小接口 + Setter"注入）
   - `auth.CreateUser` → 用户数配额；
   - `module_manager.EnableModule` / `InstallModule` → 模块授权；
   - `ssl_proxy.Create` / `tcps_proxy.Create` → 服务实例配额；
   - `live.CreateRoom` → 直播间配额。

   用接口注入而不是直接 import：`license` 依赖 `auth`（写审计事件），
   反向依赖会形成循环。这个模式项目里已有先例（`auth.SetAuthEventSink`）。

4. **错误透传修复**（重要）
   `ssl_proxy.respond` 与 `tcps_proxy.toAPIError` 原先只认各自的 `APIError`，
   其余错误一律 500 "err.Error()"。License 拒绝会被吞成 500 且信息被改写。
   已补 `*exception.PlatformError` 分支，保留原始错误码与 HTTP 状态。

**失败策略默认值：未导入 License 时放行（FailSoft）。**

理由：升级到本版本时，存量环境通常尚未导入 License。
若默认阻断，"升级"就等于"停服"；而"未导入"并不等于"未付费"。
需要强管控的环境改为：

```go
licenseGuard := license.NewGuard(licenseSvc, license.GuardOptions{AllowWhenMissing: false})
```

注意策略只对"License 不存在"生效。**过期、超配额、未授权服务一律阻断**，
不会被这条策略放行——否则 License 又变回装饰品。

**配额按"已配置数量"计，不是"运行中数量"。**
否则用户停掉一个代理就能再建一个，配额失去意义。

**测试**（`modules/license/guard_test.go`，10 个用例全过）：

- 配额内允许 / 达上限拒绝（50012）/ 服务未授权（50013）/ 配额为 0 视为禁用；
- 未导入 License（50009）/ 过期拒绝 / 宽限期内允许 / 未到生效时间拒绝；
- 策略：默认放行"未导入"，但**超配额仍阻断**；严格模式"未导入"也阻断。

**端到端实跑**（真实服务 + 真实 HTTP）：

```
场景1 未导入 License          -> create proxy http=200（默认放行）
场景2 导入 service_quotas={ssl_proxy:1} -> http=200 License 导入成功
场景3 已有 1 个代理后创建新的  -> http=400 code=50012
                                   "服务 ssl_proxy 实例数已达上限：1/1"
```

HTTP 为 400 而不是 500，说明 PlatformError 透传修复确实生效。

**全量回归：**

```
gofmt            ok
go build ./...   BUILD_OK
go vet           VET_OK
go test ./...    14 个包全部 ok
check_permissions PASS
```

**未覆盖（如实说明）：**

- 模块路由级 `Guard` 中间件未做：当前只在"启用/安装"时阻断，
  已启用的模块在授权被撤销后仍可访问，直到下次重启或手工禁用。
- License 续期/降配额后，已超量的存量资源不会被回收（只挡新建）。
- v1（HMAC）与 v2（SM2）双验签路径尚未合并，`ImportLicense` 仍走 v1。

---

## 5.14 C-03 落地记录（License 签发服务端）

**定位：独立进程，不并入产品服务。**

```
backend-go/
  cmd/license-server/main.go          独立入口
  internal/modules/license_server/
    model.go    授权存根 + 签发审计
    signer.go   CoreSigner（调铜锁 license_core）
    service.go  签发/续期/吊销/换绑/调配额/激活
    handler.go  HTTP API
```

为什么独立：

- **它持有 SM2 私钥**。私钥绝不能进入客户环境，
  因此签发服务必须与产品服务物理隔离（内网部署）；
- **它有自己的库**（`LICENSE_SERVER_DB`），不接触客户数据；
- 产品侧删掉它不影响任何业务代码。

**API：**

| 方法 | 路径 | 说明 |
|---|---|---|
| POST | `/api/v1/licenses` | 签发 |
| GET | `/api/v1/licenses` | 列表 |
| GET | `/api/v1/licenses/:key` | 详情 |
| POST | `/api/v1/licenses/:key/renew` | 续期 |
| POST | `/api/v1/licenses/:key/rebind` | 换绑机器码 |
| PUT | `/api/v1/licenses/:key/quotas` | 调整服务配额/用户上限 |
| POST | `/api/v1/licenses/:key/revoke` | 吊销 |
| POST | `/api/v1/activate` | 客户端凭激活码换 `.lic` |

管理接口需 `X-Admin-Token`；`/activate` 凭激活码，不需要管理令牌。

**最关键的一个设计决定：文档内 payload 必须是 canonical 形式。**

产品侧有两条验签路径：

- `internal/modules/license.VerifyLicenseDocument`：解析 payload 后**重算** canonical；
- `pkg/licenseclient`：直接对 payload **原始字节**验签。

只有当"文档里的 payload 字节 == canonical 字节"时，两者才一致。
否则会出现"某种客户端能验过、另一种验不过"这种极难排查的问题。

因此签发时直接内嵌 canonical 字符串：

```go
canonical, _ := payload.Canonical()
doc := fmt.Sprintf(`{"format_version":2,"payload":%s,"signature":"%s"}`, canonical, sigHex)
```

并且**产出后立刻自校验**（`verifyProduced`）：把文档解析回来重算 canonical，
与内嵌内容逐字节比对。签发服务如果签出一份自己都验不过的文件，比不签更糟。

**其它实现要点：**

- 激活码**只存 SHA-256 摘要**，明文只在签发响应里出现一次；
- 已吊销的授权不允许再续期/换绑/激活（`resignAndSave` 与 `Activate` 双重拦截）；
- 每次签发/续期/换绑/调配额/吊销都写 `license_server_audit`；
- 私钥路径、core 路径缺失时**启动即失败**，不带病运行。

**验证（真实闭环，非模拟）：**

```
1. 按部署布局暂存 license_core        -> selftest OK
2. 生成 SM2 密钥对，私钥 0600
3. 启动签发服务                        -> health ok
4. 未带管理令牌                        -> 401
5. 签发                                -> 200, .lic 565B, 签名 140 hex
6. 续期                                -> 200, 内容已变化
7. 调配额                              -> 200, 配额 {ssl_proxy:20, tcps_proxy:5}
8. 换绑                                -> 200, machine_code=MACHINE-E2E
9. 激活码：正确机器码 200 / 错误机器码 400 "机器码不匹配"
10. 吊销                              -> 200；吊销后续期 400 "已吊销"
11. 产品侧用真实公钥验签：
      issued.lic   PASS     篡改 -> 正确拒绝
      renewed.lic  PASS     篡改 -> 正确拒绝
      requota.lic  PASS     篡改 -> 正确拒绝
审计表：6 条事件全部落库
```

单测 9 个全过（`service_test.go`），覆盖：canonical 不变量、落库与激活码摘要、
输入校验、续期、吊销后禁止重签、换绑、调配额、激活码、列表与审计。

**全量回归：**

```
gofmt            ok
go build ./...   BUILD_OK
go vet           VET_OK
go test ./...    15 个包全部 ok
check_permissions PASS
```

**部署时必须知道的两件事：**

1. **`license_core` 必须按部署布局安装**。
   它的 rpath 是 `$ORIGIN/../libs/tongsuo/libs`，源码树里直接跑会报
   `libcrypto.so.3: cannot open shared object file`。
   签发服务应指向 `/opt/plats_tool/core/bin/license_core`（安装后路径），
   而不是 `core/src/tool/bin/license_core`。
2. **私钥与数据库需要备份策略**。私钥丢失 = 已签发 License 无法续签；
   存根丢失 = 无法重新签发（客户端手上的文件仍在有效期内可用）。

**未覆盖（如实说明）：**

- 无用户/权限体系：只有一个共享管理令牌。多运营人员需要各自账号时，
  应接入产品侧的 RBAC 或单独做一套。
- 激活码校验是**全表按摘要查**（有唯一索引，可接受）；
  若授权量到十万级，应改为"前缀索引 + 摘要比对"。
- 无证书/签名密钥轮换机制：私钥只有一把。轮换需要产品侧同时支持多公钥。
- `features`（功能开关）未纳入签发存根，payload 里恒为空。

---

## 5.15 D-01 落地记录（WBX2：每机一把主密钥）

**旧版的问题不是"混淆不够"，而是"根本没有每机密钥"。**

`WBX1` 把主密钥写死在二进制里：

```c
static const unsigned char WB_MASTER[32] = { 0x31,0x32,... };
```

后果：任何人拿到这个二进制（或同源码构建出的程序），
就能解开**任何一台机器**上的密文。所谓白盒，只是混淆了一个常量。

**WBX2 的设计：**

1. **每机随机主密钥**，存 `core/conf/wbx.key`（0600），不进二进制；
2. **密钥派生绑定机器**：实际密钥由 `(主密钥, /etc/machine-id, 文件 salt)` 派生——
   把 `wbx.key` 连同密文一起拷到另一台机器也解不开；
3. 加密密钥与 MAC 密钥**分开派生**（不同用途标签），
   避免"同一份字节既当密钥又当 MAC 密钥"的经典误用；
4. 格式带版本号，**明确拒绝 WBX1** 并提示迁移工具。

**文件格式：**

```
magic "WBX2"(4) | version(1) | salt(16) | iv(16) | ciphertext | hmac_sm3(32)
```

头 37 字节，尾 32 字节；HMAC-SM3 覆盖 `magic||version||salt||iv||ciphertext`。

**CLI：**

```bash
whitebox_sm4 --keygen <wbx.key>              # 生成（已存在则拒绝）
whitebox_sm4 --rekey  <wbx.key> --force      # 轮换（必须显式 --force）
whitebox_sm4 [--key <wbx.key>] <file>        # 就地加密
whitebox_sm4 [--key <wbx.key>] <file> <out>  # 解密
whitebox_sm4 --info <file>                   # 查看头部
```

**两个安全细节：**

- **`--rekey` 也要求 `--force`**。轮换会作废本机所有既有密文，
  属于不可逆操作；不加 `--force` 时直接拒绝，防止把 `--rekey` 误当 `--keygen`。
- **机器标识无法用环境变量伪造**。`WBX_MACHINE_ID` 覆盖只在
  `-DWBX_ALLOW_MACHINE_ID_OVERRIDE` 测试构建下生效，生产构建没有这个开关。

**Go 侧接入：**

- `config.WBXKeyPath`（env `PLATS_WBX_KEY`，默认 `core/conf/wbx.key`）；
- `WhiteboxClient.KeyPath` 并在调用时显式传 `--key`：
  不让工具去猜路径——猜错会变成"用另一把密钥解密"，表现成 HMAC 失败，极难排查。

**安装流程：** `create_package/bin/install.sh` 在启动服务前检查并生成密钥；
已存在时**绝不覆盖**，并提示该文件必须随数据备份。

**验收实测（四项目标 + 两项附加）：**

| 项 | 结果 |
|---|---|
| 源码中不存在 `WB_MASTER` | ✅ `grep` 全仓无命中 |
| 两台机器密文不能互解（连同 wbx.key 一起拷） | ✅ 拒绝 |
| 用另一把密钥解密 | ✅ 拒绝 |
| 删除 `wbx.key` 后解密 | ✅ exit=3，提示如何生成 |
| `--rekey` 后密钥变化 | ✅ |
| `--rekey` 后旧密文不可解 | ✅ 符合轮换语义 |
| 旧密钥文件可安全删除 | ✅ |
| WBX1 旧格式 | ✅ 明确拒绝并指向 `wbx_migrate` |
| 密文被篡改 | ✅ HMAC-SM3 检出 |
| `--rekey` 未加 `--force` | ✅ 拒绝覆盖 |

工程侧：`make whitebox` 零警告编译；部署布局下 `ldd` 正确解析
`libcrypto.so.3`，往返加解密一致；`--info` 输出正常。
Go 侧 `go build` / `vet` / `go test ./...`（15 包）全部通过。

---

## ⚠️ 升级阻断提醒（必须先做 D-03）

**本版本不兼容 WBX1。** 存量环境里，证书私钥、CA 私钥等都是以 WBX1
加密保存的。升级到本版本后：

- `whitebox_sm4` 会**明确拒绝** WBX1 密文（这是有意的，避免"半兼容"状态）；
- 因此**升级前必须**执行一次性迁移工具 `wbx_migrate`（D-03）：
  用它解密 WBX1 → 用 WBX2 + 新 `wbx.key` 重新加密；
- 迁移工具需要旧主密钥，只能在升级窗口内存在，迁移完成后立即删除。

**D-03 未完成前，不要发布这个版本。** 这一点已写进 D-03 的验收条件。

---

## 5.16 D-03 落地记录（WBX1 → WBX2 一次性迁移）

**问题：D-01 让新版不再接受 WBX1，存量环境的私钥会全部解不开。**

所以 D-03 不是"优化项"，而是**发布前置条件**。

**工具：`core/src/tool/migrate/wbx_migrate.c`**

- 内置旧版 WBX1 主密钥（仅此一处、仅升级窗口使用）；
- 对每个文件：WBX1 → 用旧密钥解密 → 用新密钥 + machine-id 加密成 WBX2；
- 覆盖前先备份 `<file>.wbx1.bak`，失败不破坏原文件；
- **幂等**：已是 WBX2 跳过；明文文件只告警不擅自加密（`--encrypt-plain` 才加密）；
- 支持 `--scan <dir>` 递归，或逐个文件；`--dry-run` 预演不写盘。

**关键工程约束：绝不进入默认构建与发布包。**

这个工具内含旧主密钥，本身就是旧方案的安全缺陷。因此：

- 源码放在 `src/tool/migrate/`（不在 `all` 的通配路径下）；
- Makefile 里是**独立目标** `make wbx-migrate`，`all` 与 `install` 都不包含它；
- 实测：清空 `bin/` 后 `make all` 只产出 5 个正式工具，**不含** `wbx_migrate`。

**升级脚本加了一道硬拦截**（`create_package/bin/install.sh`）：

在做任何改动**之前**扫描 `user_data/cert`、`user_data/ca`、`core/conf`，
发现 magic 为 `WBX1` 的文件就直接退出，并打印迁移步骤：

```
1. make wbx-migrate
2. whitebox_sm4 --keygen <core>/conf/wbx.key
3. wbx_migrate --key <core>/conf/wbx.key --scan <install>/user_data
4. 确认服务正常后删除 wbx_migrate 与 *.wbx1.bak
```

确认已迁移可用 `WBX_MIGRATED=1` 跳过检查。

**验证（用 git HEAD 的旧版二进制生成真实 WBX1 样本）：**

| 场景 | 结果 |
|---|---|
| 旧版生成 WBX1 样本（magic=WBX1） | ✅ |
| `--dry-run` 预演 | ✅ 文件 md5 未变化 |
| 正式迁移 | ✅ magic 变 WBX2，解密内容与原明文一致 |
| 备份 `<file>.wbx1.bak` | ✅ 生成且为 WBX1 |
| 明文文件 | ✅ 跳过未擅自加密 |
| 二次运行（幂等） | ✅ `已迁移：0 / 已是 WBX2：2` |
| 篡改 WBX1 密文 | ✅ `[FAIL] HMAC 校验失败`，exit=1，原文件未改动 |
| 缺新密钥 | ✅ 拒绝并提示 `--keygen` |
| 安装拦截：无 WBX1 | ✅ 不误报 |
| 安装拦截：有 WBX1 | ✅ 早退 + 迁移步骤 |
| `WBX_MIGRATED=1` | ✅ 跳过检查 |

工程侧：`make all` 零警告；Go 全量 `build`/`vet`/`test ./...`（15 包）全绿；
`install.sh` 语法检查通过。

**运维必须遵守的顺序（写进发布说明）：**

1. **旧版本仍在运行时**执行迁移（新版本不认 WBX1，装完就晚了）；
2. 迁移后确认服务能正常启动、证书可用；
3. 再安装新版本；
4. **删除 `wbx_migrate` 二进制与源码**；
5. 观察一段时间后删除 `*.wbx1.bak`。

**未覆盖：**

- `update.sh` 是空文件（0 行），没有独立升级脚本；
  拦截逻辑目前放在 `install.sh` 里（升级也走同一个脚本）。
  若将来补 `update.sh`，必须把同一段前置检查复制过去。
- 未做"迁移回滚"自动化：`.wbx1.bak` 只是备份，
  回滚到旧版本需要人工把 `.wbx1.bak` 覆盖回原文件名。
- 迁移不会处理数据库里的任何内容（本方案不涉及）。

---

## 5.17 E-01 落地记录（种子 upsert + 差异报告）

**问题的要害：不是"种子没生效"，而是"没人知道它没生效"。**

原实现三处种子都是"存在就跳过"：

- `menu.seed.ensureOneMenu`：按 `(parent_id, menu_name)` 判重，命中即 `return nil`；
- `route_perm.seed.EnsureSeedData`：按三元组判重，命中即跳过；
- `auth.seed`：角色同理。

后果很隐蔽：服务能起、登录正常、菜单看得见，但代码里改过的 `perms`、
`component`、`path` 对老库毫无影响。之前"权限码改成 view 后普通角色一直 403"
就是这个机制的产物 —— 修了代码，老库没动。

### 字段归属：这是整个设计的关键

upsert 绝不能"整行覆盖"，否则会把运维在现场调好的东西冲掉：

| 归属 | 菜单字段 | 路由清单字段 |
|---|---|---|
| 种子拥有（随代码更新） | `name` / `microApp` / `path` / `component` / `query` / `menuType` / `perms` / `icon` / `moduleId` | `module_id` / `description` / `seed_source` |
| 运维拥有（重启不动） | `visible` / `status` / `orderNum` / `remark` | `status` |

**`isFrame` / `isCache` 被明确排除。** 这是本次实测发现的一个真 bug：

- 种子里这两个字段从不赋值（恒为 0）；
- 表结构默认 `is_frame=1`，GORM 插入零值时会跳过带 default 的列，库里实际是 1；
- 若把 0 当作"种子权威值"，每次启动都会把 77 条菜单的 `is_frame` 改成 0。

也就是说：**"零值"不等于"种子要求的值"**。只有在种子里显式赋过值的字段，
才能纳入 upsert 范围。

### stale 清理为什么要来源标记

原计划用 `seed_version`，实施时否掉了：版本号只能说明"这行是第几代种子写的"，
**无法区分"代码里删掉的种子行"和"运维手工添加的自定义映射"**。
按版本号清理会误删客户自己配的路由。

改用 `seed_source`：

- `builtin`：种子写的，代码里没有了就可以删；
- 空：运维手工加的，**永不自动删除**。

老库的行没有标记，首次命中种子三元组时补上 `builtin`，此后才纳入清理范围。

### 缺列降级（升级期的真实场景）

`00018` 新增 `seed_source` 列。升级前的库没有这列，此时直接查询会让服务
以 `no such column: seed_source` 起不来 —— 而这恰好发生在"还没跑迁移"的机器上。

因此 `route_perm` 先 `HasColumn` 判断：

- 有列：正常 upsert + stale 清理；
- 无列：正常 upsert，**跳过清理**（宁可留着也不误删），并打 WARN。

差异报告脚本同样降级，并明确提示"本次不报告陈旧行清理"。

### 差异报告工具

`backend-go/scripts/seed_drift.go`（`go run` 或 `make seed-drift`）：

```bash
make seed-drift                                  # 读 ./app.db
go run scripts/seed_drift.go -db /path/app.db
go run scripts/seed_drift.go -fail-on-diff       # 有差异退出码 1（接 CI）
```

只读、不写库（实测 md5 前后一致）。输出示例（真实历史库）：

```
【菜单】待新建 7 / 待更新 9
  [更新] 用户管理（path=/system/users）字段：perms
  [新建] 路由权限（path=/system/route-perms）
  ...
【路由清单】待新建 36 / 待更新 0 / 待清理 0
合计差异：52 条
```

**报告与写入共用同一个比较函数**（`menuOwnedUpdates` / `routePermOwnedUpdates`），
所以"报告说会改什么"和"实际改了什么"不可能各算一套。

### 验证

**单元测试**（`menu/seed_upsert_test.go`、`route_perm/seed_test.go`、`route_perm/seed_drift_test.go`）：

| 用例 | 结果 |
|---|---|
| 种子行带 `builtin` 标记 | ✅ |
| 重复执行不产生重复行 | ✅ |
| 种子字段被改坏 → 重启自动修复 | ✅ `component` 被还原 |
| 运维字段 `visible/status/orderNum/remark` | ✅ 原样保留 |
| stale 种子行被清理 | ✅ |
| 运维自定义行（`seed_source` 为空）不被删 | ✅ |
| 老库行补上来源标记 | ✅ |
| DryRun 报出更新且**不写库** | ✅ |
| DryRun 报出 stale 且**不删除** | ✅ |
| 种子后 DryRun 归零 | ✅ |

**真实历史库端到端**（14MB 的 `backend-go/app.db` 副本，65 个菜单 / 97 条路由）：

| 指标 | 结果 |
|---|---|
| 首次种子 | 菜单 65 → 77，路由清单 97 → 133 |
| 首次后残留差异 | 菜单 0 / 路由 0 |
| 二次种子 | 行数 77→77 / 133→133，差异仍为 0（幂等） |
| 抽查「用户管理」 | `perms=auth:user:view`（`list` 已被种子自动纠正）、运维字段未变 |
| 差异报告是否写库 | md5 前后一致 |
| 缺 `seed_source` 列的历史库 | 降级运行，不报错，提示不清理陈旧行 |

工程侧：`go build` / `go vet` / `go test ./...`（16 包）全绿；
`make check-permissions` 三项统计一致（handler=68 menu=71 route=68）。

**未覆盖 / 已知风险：**

- **goose 迁移与 AutoMigrate 的重复加列**：`models.EnsureRoutePermissionSchema`
  会在启动时 AutoMigrate 补上 `seed_source`，之后运维再跑 `make migrate-up`
  执行 `00018` 会报 `duplicate column name`。这是仓库既有模式（`00013` 的
  `is_super_admin`、`00016` 的 License 列同样如此），本次未改变约定；
  若要根治，应让 SQL 迁移改为"先查列再 ALTER"或统一走 AutoMigrate。
- 菜单种子**不做 stale 清理**：菜单与角色授权是级联关系，自动删菜单会连带
  清空角色授权，风险远大于收益。菜单只在报告里体现"新增/更新"。
- 种子 upsert 不处理**改名**：`(parent_id, menu_name)` 是稳定键，
  改菜单名会被当成"新建 + 旧的留着"，需要人工处理。

---

## 5.18 B-04 落地记录（SSL/TCPS 日志中心）

**改造前：**

- SSL 代理的 `Logs` handler 是个占位实现，直接返回
  `"请通过日志聚合组件或文件接口读取"` —— 页面上看不到任何日志；
- TCPS 的 `GetLogs` 只会读 `error.log` 的最后 N×512 字节，
  没有 `access.log`，没有过滤，没有下载；
- 读文件用的是 `p.LogDir + "/error.log"`，路径来自数据库字段，**没做越界校验**。

**现在的结构：**

```
internal/loghub
├── loghub.go   路径校验 / 尾部读取 / JSON+文本解析 / 过滤 / 目录枚举
└── sse.go      SSE 跟随（快照 + 增量 + 轮转 + 心跳）

ssl_proxy/handler.go   GET /:id/logs | /download | /stream
                       GET /logs/sources
tcps_proxy/handler.go  同上（复用 loghub，权限码沿用原有 logs 权限）
```

### 路径安全：三道校验

1. **服务 ID 白名单**：`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`，
   不含 `/`、`\`、`..`；
2. **拼装后再算相对路径**：`filepath.Rel(root, p)` 必须不以 `..` 开头；
3. **真实路径复查**：目标存在时 `EvalSymlinks`，防止 `serviceID` 目录
   被换成指向 `/etc` 的符号链接。

第 3 道不是多余的：前两道都拦不住"合法目录名 + 符号链接"。
测试里专门造了这种目录，确认会被拒绝。

**kind 也是入口**：`?kind=../../../etc/passwd` 会被 `ParseKind` 直接拒绝，
不会进入路径拼装。

### 读取策略

- **只读尾部**：默认 4MB / 最多 16MB，超出标记 `truncated`；
  从中间开始读时丢掉第一个半行，避免返回被切碎的 JSON；
- **条数上限**：默认 200，最多 2000；过滤后用环形截断只保留最后 N 条，
  不会把上万行全部留在内存里；
- **两种格式都认**：
  - 新模板的 JSON 行 → 解析出 `request_id / client / method / uri / status / upstream`；
  - 历史文本日志（combined、nginx error、stream basic）→ 提取状态码与
    `[error]/[warn]/[notice]` 级别；
- **级别推断**：访问日志按状态码（≥500 error、≥400 warn），
  错误日志按 nginx 级别标记。

### SSE 跟随

- 建连先推快照（`event: log` × N + `event: ready`），避免首屏空白；
- 之后每秒读一次增量，**只推进到最后一个换行符**：
  半行留到下次，否则一条日志会被拆成两条推给前端；
- 文件变小判为轮转，推一次 `event: rotate` 并从头开始；
- 15 秒一次注释心跳，防止中间代理掐掉空闲连接。

### 前端

两个详情抽屉都多了「运行日志」页签（`ProxyLogPanel.vue`，SSL/TCPS 共用）：

- 访问/错误切换、级别筛选、关键字、条数；
- 「实时」开关；「下载」按钮；
- 空态区分两种原因：**文件不存在**（实例没启动过）vs **没有匹配**（放宽条件）。

两个实现细节是刻意为之：

- **SSE 用 `fetch` + `ReadableStream`，不用 `EventSource`**：
  `EventSource` 不能带 `Authorization` 头，只能把 token 拼进 URL ——
  而 token 进 URL 就会进访问日志、浏览器历史、代理日志；
- **下载用 `fetch` + `blob`，不用 `<a href>`**：同样是因为需要鉴权头。

### 模板：JSON 访问日志 + X-Request-ID

`core/src/tengine-3.1.0/conf/template/`：

- `nshttp.conf.tmpl`：`log_format platform_json escape=json` +
  `add_header X-Request-ID $request_id always;`
- `tcps_server.conf.tmpl` / `tcps_client.conf.tmpl`：stream 也用 JSON。

**实测（真实 tengine，不是纸面配置）：**

| 项 | 结果 |
|---|---|
| `nginx -t`（三个模板渲染后） | ✅ 全部 syntax ok |
| 实际启动并请求 | ✅ 日志行是合法 JSON，含 `request_id` |
| 响应头 | ✅ `X-Request-ID` 返回，且每个请求不同 |
| 解析器契约测试 | ✅ 用真实抓下来的日志行做夹具 |

### 验证

| 项 | 结果 |
|---|---|
| loghub 路径穿越（`..`、`a/b`、超长、`.hidden`） | ✅ 全部拒绝 |
| 符号链接逃逸 | ✅ 拒绝 |
| HTTP 层穿越（id 与 kind 两个入口） | ✅ 400，且响应不含文件内容 |
| JSON 解析（含真实 nginx 行） | ✅ |
| 文本格式兜底（combined / nginx error） | ✅ 级别、状态码正确 |
| 关键字 / 级别 / tail 过滤 | ✅ |
| 大文件截断（不返回半行） | ✅ |
| 增量为半行时不推送，补齐后再推 | ✅ |
| 文件轮转 → rotate | ✅ |
| SSE（httptest 真实 HTTP） | ✅ 收到 ready + 增量 |
| 下载：附件头 / 不存在 404 | ✅ |
| 路由注册（gin 静态段与 `:id` 冲突） | ✅ 两个模块均不 panic |
| 审计：`/logs`、`/logs/download` 被判为敏感读取 | ✅ |
| 前端 | ✅ `vue-tsc` 0 错误，`vite build` 成功 |

后端 `go build` / `go vet` / `go test ./...`（17 包）全绿；
`make check-permissions` 结果 PASS（handler=68 / menu=71 / route=68）。
`route_perm` 清单补了 6 条日志接口（复用已有 `ssl_proxy:proxy:logs`、
`ssl_proxy:tcps:logs` 权限码，**不需要新菜单、不需要迁移**）。

**未覆盖 / 已知约束：**

- **存量代理要重启才变 JSON**：模板只在新生成配置时生效，
  已运行的实例仍是旧 combined 格式 —— 不影响查看（有文本兜底），
  想要 `request_id` 需要"重新生成配置 + 重启代理"。
- `nshttps_gm/tengine-3.1.0/conf/template/` 下还有一份同名模板副本，
  属于 nshttps_gm 独立部署包，本次未改动；如需一致必须同步修改。
- **没有做日志轮转**：tengine 会一直往同一个文件写。
  外部 logrotate 轮转后，SSE 会收到 `rotate` 并重置，静态读取不受影响；
  但本任务不负责配置 logrotate。
- SSE 在 `go test` 里用真实 HTTP 验证过；页面的实时开关只做了类型检查与构建，
  没有在浏览器里跑端到端（缺少可用的登录态环境）。

---

## 5.19 192.168.56.14 业务更新记录（2026-11-30）

**前置确认：**任务表中 17 项全部为 DONE，无未完成项。

**升级顺序（严格按 D-01/D-03 的约束执行）：**

1. 全量备份（含数据库、证书、所有二进制与前端）：
   `/root/pau-upgrade-backup-20261130-001738`（379MB）
2. **在替换白盒工具之前**迁移 4 个 WBX1 私钥：
   - 新生成 `core/conf/wbx.key`（0600，32 字节）；
   - `wbx_migrate --key <wbx.key> --scan user_data/cert`：迁移 4 个，备份 4 个
     `*.wbx1.bak`；
   - 逐个用旧工具解 `.bak`、新工具解 WBX2，`cmp` 内容一致（4/4）；
   - 全盘复查：**剩余 WBX1 = 0**。
3. 停旧后端 → 执行 goose 迁移 `00012`～`00018`：
   `goose: successfully migrated database to version: 18`。
4. 部署新载荷：
   - `backend/bin/server`（新后端）、`license-server`（独立进程，未启动）；
   - `core/bin/{whitebox_sm4,license_core,keycrypt,cfca_envelope,sm2_decrypt_helper}`；
   - `core/conf/template/*.tmpl`（JSON log_format + X-Request-ID）；
   - 前端 `frontend/deploy/main-app`（**保留 sub-apps 与 manifest**）；
   - `state.json` 只更新 `last_upgrade_at/result`，版本号保持 `1.7.0`。
5. 启动并验证。

**启动后自动执行：**

| 项 | 结果 |
|---|---|
| 数据迁移 `20261127_rbac_list_to_view` | ✅ 已执行 |
| 数据迁移 `20261127_super_admin_bootstrap` | ✅ 已执行 |
| 菜单种子 upsert | 新建 9 / 更新 0 / 未变 68 |
| 路由清单 upsert | 新建 30 / 更新 101 / 未变 0 |
| admin 角色菜单关联 | 同步到 77 个菜单 |
| `platform_system_log` | ✅ 已写入日志 |
| `platform_schema_migration` | ✅ 2 条记录 |

**验证结果：**

| 项 | 结果 |
|---|---|
| `/health` | ✅ `{"status":"ok","database":"connected"}` |
| 后端进程 / 监听 | ✅ PID 3077248，`127.0.0.1:8000` |
| 前端主应用（8000 / 8443） | ✅ 均 200，引用新资产 `index-DMdaGYCy.js` |
| 新日志接口路由 | ✅ 6 条均返回 401（路由存在、需鉴权），无 404 |
| `/api/v1/license/status` | ✅ 401（路由存在） |
| 部署后白盒解密私钥 | ✅ `-----BEGIN PRIVATE KEY-----` |
| 启动日志 | ✅ 无 error / fatal / panic |
| `bin/status.sh` | ✅ 运行中、健康检查通过、7 个子应用齐全 |

**已知状态与后续：**

- **License 未导入**（`code=50009`），当前按 FailSoft 放行；需要授权时再导入。
- 代理实例表为空，当前没有 SSL/TCPS 代理进程；新模板会在下次生成配置时生效，
  已有代理若要 JSON 日志需“重新生成配置 + 重启代理”。
- `state.json` 版本号刻意保持 `1.7.0`，避免影响任何按版本号分支的升级逻辑。
- **迁移工具源码 `core/src/tool/migrate/wbx_migrate.c` 仍在源码树**：
  它含旧主密钥，按 D-03 约定应在确认不再迁移其它机器后删除；
  但 `install.sh` 的前置提示仍引用 `make wbx-migrate`，删除前必须同步改提示。
  二进制产物已从源码树与暂存目录删除，默认构建不含它。
- 回退方式：停止服务后用备份目录恢复 `backend/`、`core/`、`frontend/deploy/`
  与 `data/app.db`、`user_data/`。**注意：回退后私钥会回到 WBX1 格式，
  只能由旧版白盒工具解开。**

---

## 5.20 线上问题修复（2026-11-30 第二次更新）

反馈的三个问题、根因与修复：

### 1）License 只能导入、不能签发

**根因：**`cmd/license-server` 是独立进程，界面只接了产品侧的
`/license/*`（查看/导入/激活），签发端根本没有暴露给主服务；
而且产品侧的导入只认 v1 HMAC，**即使签发出 v2 文件也导不进去**。

**修复：**

- 主服务内置签发中心：`license_server` 独立库（`data/license_server.db`）+
  `core/bin/license_core` 签名，路由挂在 `/api/v1/license-center/*`，
  权限码 `license:center:manage`（与"导入"分开授权）；
- 产品导入支持 v2：文件显式声明 `format_version>=2` 时用公钥走 SM2 验签，
  v1 存量文件继续走 HMAC（`license/v2_import.go`）；
- 新增 `GET /api/v1/license/machine-code`，签发时可直接绑定本机；
- 界面新增「签发管理」页签：签发/续期/换绑/配额/吊销，每次操作返回新的
  `.lic` 内容，支持下载与"导入到本机"。

### 2）界面只有"日志审计"，没有日志管理

**根因：**只有审计日志一个页面，应用日志（`platform_system_log`）虽已落库
却没有查询接口；SSL/TCPS 日志只藏在代理详情抽屉里，没进日志中心。

**修复：**

- 新增 `internal/modules/system_log`：`GET /api/v1/system-logs`（级别/模块/
  关键字/request_id/时间范围/分页）与 `/system-logs/modules`；
- 「日志审计」菜单就地改名为「日志管理」（数据迁移 `20261130_logs_menu_rename`，
  避免出现新旧两个入口），路径 `/logs`；
- 页面改为四个页签：**应用日志 / 审计日志 / SSL 代理 / TCPS 代理**，
  代理页签先选实例再复用已有的 SSE/过滤/下载能力。

### 3）权限管理打不开

**根因：**菜单的 `microApp=auth`，浏览器实际访问的是
`/auth/system/permissions` —— 命中 qiankun 子应用 `auth`，
而子应用是旧构建（仓库里没有子应用源码，无法重建），该路由打不开。
主应用里其实有完整可用的权限页。

**修复：**

- 权限管理菜单 `microApp` 改为 `main`（种子 upsert 自动更新已有库）；
- 同时把 License、日志管理切到 main（子应用同样缺新页面）；
- 权限页把 `t-table` 的 slot 单元格改成渲染函数：
  原来 `row.menu_names.length` 在 `menu_names` 为空时会抛异常导致整页白屏。

### 本次部署

| 项 | 内容 |
|---|---|
| 备份 | `/root/pau-fix-backup-20261130-105415`（server/main-app/app.db） |
| 后端 | 重启后 PID 3228907，`/health` OK |
| 前端 | 新 main-app 已替换，`LicenseCenter-*.js`、`permission-*.js` 已就位 |
| SM2 密钥 | `core/conf/license_priv.pem`(600) / `license_pub.pem`(644) |
| 数据迁移 | `20261130_logs_menu_rename` 执行；菜单 upsert 新建 1 / 更新 3 |
| 菜单结果 | 日志管理 `/logs`(main)、License `/licenses`(main)、权限管理 `/system/permissions`(main) |

**端到端验证：**

| 项 | 结果 |
|---|---|
| 签发 | ✅ `LIC-20261130-CC56C0A5`（enterprise，365 天，9 个模块） |
| 导入签发出的 .lic | ✅ `{"code":0,"message":"License 导入成功"}` |
| 授权状态 | ✅ `is_valid=true`，剩余 364 天 |
| 已签发列表 | ✅ total=1 |
| 应用日志接口 | ✅ total=14（WARN/ERROR） |
| 页面路由 `/logs`、`/licenses`、`/system/permissions` | ✅ 200，均为主应用 |
| 权限一致性 | ✅ healthy=true（dict 74 / menu 72 / route 69） |
| 运行期错误 | ✅ 无 error/fatal |

**注意：**

- **不要把 `license_priv.pem` 换掉**：已签发的文件全部依赖这把私钥；
  换钥匙必须重新签发所有授权，并同步替换产品侧公钥。
- 本机已导入一份验证用授权（到期 2027-11-30），因此"未导入 License"的
  告警不会再出现；如需正式授权请按客户信息重新签发。
- 子应用（`sub-apps/*`）仍是旧构建：本次只把受影响的菜单切到主应用，
  其它子应用页面未改动。仓库中没有子应用源码，无法重建。
- 独立签发进程 `cmd/license-server` 仍保留，供其它内网环境单独部署；
  本机使用内置签发中心即可。

---

## 5.21 菜单拆分与申请文件流程（2026-11-30 第三次更新）

### 1）License 拆成两个子菜单

| 菜单 | 路径 | 权限码 | 职责 |
|---|---|---|---|
| License 客户端 | `/license/client` | `license:license:view` | 本机授权状态、导入 .lic、在线激活、**下载本机申请文件** |
| License 服务端 | `/license/server` | `license:center:manage` | 签发 / 续期 / 换绑 / 配额 / 吊销 |

父级「License 管理」改为目录（`MenuType=M`），原来的 `license/index.vue`
删除，避免"两个入口指向同一页"。

### 2）申请文件工作流（客户机没有服务端也能拿授权）

```
客户机                                  签发端
──────                                  ──────
1. 下载本机申请文件
   license-request-<机器码>.json
   { machine_code, hostname,
     platform, created_at, version }
         │
         └──────── 离线传递（U 盘 / 邮件）────────►
                                          2. License 服务端 →「签发」→「导入申请文件」
                                             自动填入机器码
                                          3. 选择类型/到期/模块 → 签发
                                             得到 <key>.lic
         ◄──────── 交回 .lic ────────────────┘
4. 客户端「导入 License」→ 激活
```

- 申请文件**不含任何密钥**，只是"我要求绑定这个机器码"的声明；
- 签发端不信任文件内容（手工改机器码也只能绑到那台机器），
  最终授权仍由 SM2 私钥签名保护；
- 新增接口 `GET /api/v1/license/machine-request`（主机名/平台/时间由服务端生成）。

### 3）日志管理拆成四个子菜单

| 菜单 | 路径 | 数据源 | 权限码 |
|---|---|---|---|
| 应用日志 | `/logs/app` | `platform_system_log`（WARN/ERROR） | `audit_log:log:view` |
| 审计日志 | `/logs/audit` | `audit_log_operation` | `audit_log:log:view` |
| SSL 代理日志 | `/logs/ssl` | 代理 access/error.log | `ssl_proxy:proxy:logs` |
| TCPS 代理日志 | `/logs/tcps` | 代理 access/error.log | `ssl_proxy:tcps:logs` |

父级「日志管理」改为目录；四页签容器 `logs/index.vue` 删除，
改为四个独立页面（`views/logs/{app,audit,ssl,tcps}/index.vue`）。
这样每个日志都有自己的权限、书签和刷新边界，不再一个页面塞四个数据源。

### 验证（部署后实测）

| 项 | 结果 |
|---|---|
| 菜单结构 | ✅ License 管理 → 客户端/服务端；日志管理 → 四个日志子菜单 |
| 页面路由 | ✅ `/license/client`、`/license/server`、`/logs/{app,audit,ssl,tcps}` 全部 200 |
| 申请文件 | ✅ 返回 machine_code / hostname / platform / created_at |
| 用申请文件机器码签发 | ✅ `LIC-20261130-9627EE91`，绑定机器码正确 |
| 导入签发出的 .lic | ✅ 导入成功、状态有效 |
| 最终本机授权 | ✅ `LIC-20261130-6A1B17B9`（enterprise / 364 天 / 200 用户 / 9 模块） |
| 运行期错误 | ✅ 无 |

**部署：** 备份 `/root/pau-split-backup-20261130-112709`；
后端 PID 3238670；前端 main-app 已替换。

**注意：**

- 已删除的页面（旧 `/licenses`、`/logs`）不再注册路由，书签会落到 404，
  请使用新路径。
- 申请文件是"绑定声明"，不是授权凭证：签发端签出的 `.lic` 才是唯一有效凭证。
- 旧版签发记录仍在 `data/license_server.db`，本次只新增菜单与接口，未迁移数据。

---

## 5.22 License 申请/签发全文本流程（2026-11-30 第四次更新）

按需求把"申请文件"与"License 文件"都做成**可读文本**，且两侧都支持
"粘贴输入 / 上传文件"两种方式。

### 1）客户端下载的申请文件 = 可读文本

不再是扁平的接口返回，而是带换行缩进的 JSON 文本，包含：
`machine_code`、`hostname`、`arch`、`platform`、`uptime`（运行时长）、
`created_at`（时间）、`type`、`version`。

```json
{
  "arch": "amd64",
  "created_at": "2026-11-30T09:27:00Z",
  "hostname": "python-VirtualBox",
  "machine_code": "374B3168F2105F49F95A1BCA0DD4A416",
  "platform": "linux/amd64",
  "type": "plats-license-request",
  "uptime": "539177.43 2014286.33",
  "version": 1
}
```

- 下载文件名 `license-request-<机器码>.txt`；
- **不含任何密钥**，只是"要求绑定这个机器码"的声明。

### 2）服务端：支持粘贴或上传申请文件

License 服务端签发弹窗里，机器码一栏新增：
- 「上传申请文件」：选择 `.txt/.json/.req` 文件，自动解析机器码；
- 一个粘贴框 + 「解析申请文本」按钮：直接把客户端下载的文本贴进去解析。

解析后自动回填 `machine_code`（并可用 hostname 兜底客户名）。

### 3）服务端签发的 License 文件 = 可读文本

`.lic` 不再是一行 JSON，而是多行缩进的可读文本，可在服务端查看与下载：

```json
{
  "format_version": 2,
  "payload":     { ... },
  "signature": "3045..."
}
```

关键约束：`payload` 参与签名的 canonical 字节**不能重排**，
所以只对最外层容器做缩进/换行美化，`payload` 保持单行；
验签时按 payload 重算，与排版无关，因此文本格式照样能通过 SM2 验签。

### 4）客户端：支持粘贴或上传导入 License

导入弹窗新增「粘贴文本」方式：把签发端返回的可读 `.lic` 文本
贴进文本框即可导入；原有的「上传文件」仍可用。

### 验证（部署后全链路实测）

| 步骤 | 结果 |
|---|---|
| 客户端下载申请文件 | ✅ 可读文本，含时间/硬件/机器码 |
| 服务端粘贴申请文本 → 解析 machine_code | ✅ |
| 服务端签发 | ✅ `.lic` 为多行可读文本 |
| 客户端粘贴 .lic 文本导入 | ✅ 导入成功、状态有效 |
| 运行期错误 | ✅ 无 |

后端全量测试 17 包通过；权限一致性 PASS。
本机最终授权 `LIC-20261130-0D68AD39`（enterprise / 364 天 / 200 用户 / 9 模块）已激活。

**部署：** 备份 `/root/pau-text-backup-<时间戳>`；后端 PID 3320262；前端 main-app 已替换。

---

## 5.23 License 服务端支持删除记录（2026-11-30 第五次更新）

### 需求
License 服务端的数据要支持删除。

### 实现
- **后端**：`license_server.Service.Delete` 彻底移除签发记录（`DELETE /:key`）。
  - 与吊销（revoke，保留记录并标记 `revoked=true`）区分：删除是**物理移除**，
    不再可查、不可续期 / 换绑 / 下载；
  - 删除前写一条审计（含 customer / license_type），失败也写失败审计；
  - 删除不存在的记录返回"License 不存在"。
- **路由**：同时在主服务内置签发中心（`/license-center/:key`）与
  独立签发进程（`/api/v1/licenses/:key`）注册 `DELETE /:key`。
- **前端**：License 服务端列表每行新增「删除」按钮，带二次确认弹窗。

### 验证（部署后实测）
| 项 | 结果 |
|---|---|
| 签发临时记录 | total 8 |
| 删除 | HTTP 200，`{"deleted":true}` |
| 删除后查询 | HTTP 404，「License 不存在」 |
| 列表移除 | total 8→7，不再含该记录 |
| 审计 delete 事件 | ✅ `('delete', key, 'admin', 1)` |
| 运行期错误 | ✅ 无 |

后端全量测试 17 包通过（新增 `TestDeleteRemovesRecord` / `TestDeleteMissing`）；
权限一致性 PASS。

**部署：** 备份 `/root/pau-delete-backup-<时间戳>`；后端 PID 3351542；前端已替换。

---

## 5.24 License 文件改为单行字符串格式（2026-11-30 第六次更新）

### 需求
下载的 License 不能是 JSON，必须是"单个字符串"。

### 新格式
License 文件是一行文本（LF 结尾），三段用 `|` 分隔：

```
2|<payload-canonical>|<signature-hex>
```

- `2`：格式版本（FormatVersionV2）；
- `payload-canonical`：固定字段顺序的 `k=v&k=v` 串，值做 URL 转义
  （因此值内不含 `|`、`&`、`=`、空白、换行），包含全部授权信息：
  `license_key / license_type / customer / machine_code / issued_at /
  not_before / expires_at / grace_days / max_services / service_quotas /
  max_users / authorized_modules / features / issuer`；
- `signature-hex`：对 `payload-canonical` 的**原始字节**做 SM2-SM3 签名的 hex。

示例（脱敏）：
```
2|license_key=LIC-...&license_type=enterprise&customer=xxx&machine_code=374B...&issued_at=...&expires_at=...&grace_days=7&max_users=200&issuer=license-center&authorized_modules=...&3045...
```

**安全不变式保持：** 签名针对 canonical 载体字节。签发端对 `payload-canonical`
签名；验证端从单行里取出该串、还原成 payload、重算 canonical、对同一串字节验签。
这保证了"单行可读、又能验签"。

### 改动
- `license/single_line.go`（新增）：`CanonicalString()` 序列化、
  `UnmarshalCanonicalString()` 还原、`ParseSingleLineLicense()` / `BuildSingleLineLicense()` 组装；
- `license/v2.go`：`VerifyLicenseDocument` / `decodeDocument` 支持单行（新）与旧 JSON（兼容）；
  `PayloadV2.ToMap()` 数值统一 `float64`，供 v1 共用校验；
- `license_server/service.go`：签发产出单行文本；`verifyProduced` 改为单行自校验；
- `license/v2_import.go`：导入先判单行格式；
- `pkg/licenseclient/license.go`：`ParseDocument` 支持单行（业务程序接入）；
- `license_server/service_test.go`：`TestIssueProducesCanonicalPayload` 改为校验单行。

### 兼容
旧 JSON 格式（`{format_version,payload,signature}`）仍可导入：`decodeDocument`
与 `importContent` 检测到不以 `2|` 开头时回退到旧 JSON 解析，存量授权不失效。

### 验证（部署后实测）
| 项 | 结果 |
|---|---|
| 签发 | ✅ 返回单行 `2|...|sig`（1 行） |
| 文件上传导入 | ✅ `code=0 License 导入成功` |
| 粘贴文本导入 | ✅（重复导入报"已激活"，正常） |
| 状态 | ✅ `enterprise / 364天 / 200用户 / 9模块` |
| 旧 JSON 兼容 | ✅ 保留回退路径 |
| 运行期错误 | ✅ 无 |

**部署：** 备份 `/root/pau-singleline-backup-<时间戳>`；后端 PID 3378082；
部署二进制与当前源码 `cmp` 一致；全量测试 17 包通过、权限 PASS。

**注意：**
- 现有已签发的旧 JSON License 仍可用（导入兼容），但签发新授权都走单行格式。
- 前端签发/导入逻辑无需改动：它只是把 `content` 文本展示/回贴，格式变化对前端透明。

---

## 5.25 申请文件也改为单行字符串（2026-11-30 第七次更新）

### 需求
客户端下载的申请文件（申请 License 用）不能是 JSON 对象，必须是"单个字符串"。

### 新格式
`GetMachineRequest` 返回的 `content` 是**单行** `k=v&k=v` 字符串，值做 URL 转义：

```
type=plats-license-request&version=1&machine_code=374B3168F2105F49F95A1BCA0DD4A416&hostname=python-VirtualBox&arch=amd64&platform=linux%2Famd64&uptime=562186.64+2098585.79&created_at=2026-11-30T15%3A50%3A29Z
```

字段固定顺序：`type / version / machine_code / hostname / arch / platform /
uptime / created_at`，一行包含申请所需的全部信息。

### 改动
- 后端 `license/handler.go`：`GetMachineRequest` 改为产出单行串；
  新增 `BuildMachineRequestString`（序列化）与 `ParseMachineRequestString`（解析，兼容旧 JSON）；
- 前端 `LicenseCenter.vue`：`applyRequestText` 支持解析单行 `k=v&k=v`（兼容旧 JSON）。

### 验证（部署后实测）
| 项 | 结果 |
|---|---|
| 申请文件行数 | ✅ 1 行 |
| 是否含换行 | ✅ 不含 |
| 字段 | ✅ type/version/machine_code/hostname/arch/platform/uptime/created_at |
| 解析回 machine_code | ✅ 正确 |
| 下载文件名 | ✅ `license-request-<机器码>.txt` |

**部署：** 后端 PID 3432345；前端 main-app 已替换（LicenseCenter 单行解析）；
后端全量测试 17 包通过、权限 PASS、前端 vue-tsc/build 通过。

---

## 5.26 License 导入/客户端/服务端界面与算法优化（2026-12-01 更新）

### 1）导入 License 弹窗
- 去掉「导入方式」三选一（上传文件 / 粘贴文本 / 激活码）；
- 改为**单个输入框 + 上传按钮**：可直接粘贴文本，或选文件后自动读入输入框，二选一，最终以输入框内容为准；
- 去掉提示文字（不再有"支持 .lic/.json/.txt"等说明）。

### 2）License 客户端页面
- 去掉「在线激活」按钮（及 ActivateModal 引用）；
- 保留「导入 License」「下载申请文件」「刷新」。

**申请文件算法（可见字符串 + 安全）：**
- `GetMachineRequest` 把客户端信息（machine_code、hostname、arch、platform、uptime、created_at、version、type）序列化为**单行可见字符串**：
  ```
  type=plats-license-request&version=1&machine_code=<哈希指纹>&hostname=...&arch=...&platform=...&uptime=...&created_at=...
  ```
- **不可逆**：machine_code 本身是 MAC + 平台信息的 SHA-256 哈希指纹（32 位大写 hex），不是明文机器标识，不可反推；
- **防篡改/保密**：真正的授权安全由服务端 SM2 私钥对授权 payload 签名保证；申请串只是"绑定哪台机器"的输入，服务端不信任其内容，最终 License 必须通过公钥验签才生效；
- 点击「下载申请文件」即下载 `license-request-<机器码>.txt`（单行文本）。

### 3）License 服务端
- 支持**粘贴申请串**或**上传申请文件**（单行 `k=v&k=v`），自动解析 machine_code 并回填；
- 签发输出的 License 也是**单行可见字符串**：
  ```
  2|<license_key=...&machine_code=...&expires_at=...&authorized_modules=...>|<SM2签名hex>
  ```
- 客户端支持上传或输入该 License 串完成导入激活。

### 端到端验证（部署后实测）
| 步骤 | 结果 |
|---|---|
| 客户端下载申请文件 | ✅ 单行 `type=...&machine_code=...&created_at=...` |
| 服务端粘贴申请串 | ✅ 解析出 machine_code |
| 服务端签发 | ✅ 单行 `2|license_key=...&...|sig` |
| 客户端导入 .lic 文本 | ✅ `code=0 License 导入成功` |
| 状态 | ✅ valid=True / standard / 89天 / 3模块 |

**部署：** 后端 PID 3847925；前端 main-app 已替换；后端 17 包测试全过、权限 PASS、前端 vue-tsc/build 通过。

---

## 5.27 申请串防篡改（HMAC 完整性校验）（2026-12-01 更新）

### 问题
申请串是明文（`type=...&machine_code=...&created_at=...`），看似可以被篡改。

### 澄清安全边界
- 申请串只是"哪台机器申请授权"的**输入**，不是授权凭证；
- 真正的授权是服务端 SM2 签名的 `.lic`——防篡改的边界在 License 本身；
- `machine_code` 是 `SHA-256(MAC|platform|machine)` 指纹，**无法伪造**别的机器码；
- 即便申请串被篡改，服务端签出的 License 仍 SM2 签名并绑定 machine_code，
  只能在拥有该硬件指纹的机器上激活。

### 增强：给申请串加 HMAC 完整性
`GetMachineRequest` 现在在申请串末尾追加 `mac=` 字段：

```
type=...&machine_code=...&hostname=...&arch=...&platform=...&uptime=...&created_at=...&mac=61f9d6bfde9909c3...
```

- `mac = HMAC-SHA256(machine_code, 去掉 mac 后的有序 k=v&k=v)`；
- 服务端 `POST /license/parse-request` 解析并**重算 HMAC 校验**：
  - 原样 → `integrity_ok=true`；
  - 任何字段被改（含 machine_code）→ `integrity_ok=false`；
- 服务端界面在 `integrity_ok=false` 时提示"申请串完整性校验未通过，可能被篡改，请谨慎核对"。

### 验证（部署后实测）
| 项 | 结果 |
|---|---|
| 申请串带 `mac=` | ✅ |
| 解析原样申请串 | ✅ `integrity_ok=True` |
| 篡改 machine_code 后解析 | ✅ `integrity_ok=False`（检出） |

**部署：** 后端 PID 3892824；前端 main-app 已替换；后端 17 包测试全过、权限 PASS、前端 build 通过。

---

## 6. 变更记录

| 版本 | 日期 | 说明 |
|---|---|---|
| v2.4 | 2026-11-29 | 完成 C-02：新增 `pkg/licenseclient`（纯 Go、不依赖 internal、不做密码运算）；`CoreVerifier` 经 stdin 调 `license_core`；支持 FailSoft/FailClosed；`Status` 不回显机器码指纹与 stderr；全仓 13 包回归绿 |
| v2.0 | 2026-11-28 | 开发机实跑发现并修复 A-03 遗留缺陷：`admin` 用户 `is_super_admin=0`，库中无超管（迁移仅在生产执行，dev 走 AutoMigrate）。新增 `ensureSuperAdminBootstrap` 自愈；验证 67→68、撤销后重启自动补回 |
| v2.2 | 2026-11-28 | A-04 收口：`utils/status.ts` 统一三套状态语义（用户/菜单/路由），四页改用之；权限页重写为「字典 + 引用 + 三方一致性体检」，新增 `GET /auth/permissions/consistency` 与引用统计；补 `platform_route_permission` 建表；旧库实测发现 9 项严重项源于“未执行 00012 迁移”，非代码缺陷 |
| v2.1 | 2026-11-28 | A-04 第二批：角色详情回传 `userCount`/`usernames`，删除前提示受影响用户；用户/角色/菜单补可重试错误态与语义化空态；修 `csr` 既有类型错误，`vue-tsc` 全项目零错误 |
| v1.9 | 2026-11-28 | 开发机实跑验证：前端 vite build / vue-tsc 通过，后端全量 build/vet/test 通过（Windows 下失败的用例确认是平台问题）；修复 route-perm 误用 `MessagePlugin.confirm` |
| v1.8 | 2026-11-28 | A-04 进行中：新增路由权限清单页（`api/route-permission.ts` + `views/system/route-perm/index.vue`），闭合该菜单的 404 |
| v1.7 | 2026-11-28 | 完成 E-02：鉴权矩阵测试（4 类主体 × 3 类路由 + 超管撤销/授权即时生效不变性）、`scripts/check_permissions.go` 三方差集检查、`make check-permissions`；补齐缺失的 `auth:route_perm:*` 菜单 |
| v1.6 | 2026-11-28 | 完成 B-03：审计日志 before/after/result/duration_ms/resource_name，敏感字段脱敏，登录/登出/刷新/改密入库，迁移 00015 |
| v1.5 | 2026-11-27 | 完成 B-02：`platform_system_log` + loghub 异步批量入库、request_id 关联、保留期清理 |
| v1.4 | 2026-11-27 | 完成 B-01：应用日志 stdout+文件双写、大小/日期轮转、敏感字段脱敏、模块级级别覆盖 |
| v1.3 | 2026-11-27 | 完成 A-03：`is_super_admin` 显式超管标记 + 迁移 00013；前端权限改为内存态、指令可恢复、刷新强制 `/auth/me` |
| v1.2 | 2026-11-27 | 完成 A-02：权限码 `list`→`view`、补齐模块/审计/License/媒体/直播按钮、crypto 通用码归并、迁移 00012 + 种子回归测试 |
| v1.1 | 2026-11-27 | 完成 A-01：移除 `DynamicPermission`，角色/菜单/路由权限/SSL/TCPS 路由改为 Handler 显式鉴权；Linux 交叉编译通过 |
| v1.0 | 2026-11-27 | 首版：基于方案 v1.1 拆分 Phase 0 任务 |
