# 平台整体优化解决方案（v1.0）

> 适用范围：`backend-go/`、`core/`、`core-go/`、`frontend/`、`nshttps_gm/`、`create_package/`
>
> 文档状态：方案评审稿（可直接拆分为研发任务）
>
> 编写日期：2026-11-27
>
> 维护方式：每次方案调整在文末「变更记录」追加一行；任务编号（A-xx / B-xx / C-xx / D-xx）在项目管理工具中沿用，不随文档版本变化。

---

## 0. 结论摘要

本次问题可以归为 5 条主线，其中 3 条属于“现网功能不可用/不安全”，建议按 P0 优先处理：

| 主线 | 核心结论 | 优先级 | 预估工作量 |
|---|---|---|---|
| A. 权限与系统管理 | 权限码存在 3 套口径且互相不匹配；鉴权存在 fail-open；`auth_permission` 实际不参与鉴权；SSL/TCPS 路由没有处理器级鉴权 | **P0** | 8–12 人日 |
| B. 日志中心 | 后端只输出 stdout，无文件/轮转；审计日志字段过粗；SSL 日志接口是空壳；TCPS 只读 error.log；音视频/证书日志未统一 | **P0/P1** | 10–15 人日 |
| C. License 授权体系 | 只有客户端导入/激活；签名使用全局共享 HMAC 密钥；无授权服务端、无吊销/续期；无机器唯一识别与服务数量授权；配额与模块校验代码存在但从未被调用 | **P0/P1** | 15–20 人日 |
| D. 白盒动态密钥 | `WB_MASTER` 硬编码在二进制；全平台同一密钥；SSL 代理还会把私钥明文长期落盘，白盒保护被绕过 | **P0** | 8–12 人日 |
| E. 工程保障 | 种子数据“只增不改”、历史脏数据无法自动修复；状态枚举不统一；缺少鉴权矩阵测试与启动自检 | **P0** | 5–8 人日 |

**建议实施顺序**：先做 A + E（让权限真正生效、可回归），再做 D（堵住私钥明文与固定密钥），随后 B（可排障），最后 C（License 服务端体量最大，但可与 A/B 并行）。

### 0.1 已确认决策（2026-11-27 评审）

| 编号 | 决策 | 对方案的影响 |
|---|---|---|
| 1 | 移除 `DynamicPermission`，不做双跑过渡 | A-01 改为“Handler 显式声明为唯一执行点”，删除运行时查表放行 |
| 2 | License 使用项目自带国密库（SM2/SM3），不考虑跨平台 | C 章算法固定为 SM2-SM3，复用 `core/libs`，不引入 Ed25519 |
| 3 | License 服务端为内部系统，私钥只在服务端，无需考虑进入产品机 | C 章简化为“服务端集中管控 + 产品端公钥验签”，重点做机器唯一识别、服务数量、有效期、SDK 接入 |
| 4 | 白盒不保留旧版本兼容，升级即迁移到最新格式 | D 章删除 WBX1 双读与 `WBX_ALLOW_LEGACY`，改为一次性迁移并删除 `WB_MASTER` |

---

## 1. 现状与根因

### 1.1 权限不生效（P0）

#### 1.1.1 权限码三套口径不一致

当前同一个功能存在三处权限码来源：

1. `platform_menu.perms`：角色授权树实际勾选的内容，也是 `rbac.LoadUserPermissions` 的唯一来源；
2. `route_perm` 表：`DynamicPermission` 中间件按 `method + c.FullPath()` 查表；
3. Handler 内的 `middleware.RequirePermission(...)`：部分模块又单独校验一次。

三处没有统一生成/校验机制，已经出现明确的不匹配：

| 功能 | 菜单种子 `platform_menu.perms` | 路由表/处理器要求 | 实际结果 |
|---|---|---|---|
| 用户列表 | `auth:user:list`（`menu/seed.go:157`） | `auth:user:view`（`route_perm/seed.go:51`、`user_handler.go:15`） | 普通角色勾选“用户管理”后仍然 403 |
| 角色列表 | `auth:role:list`（`menu/seed.go:163`） | `auth:role:list`（路由表） | 仅角色列表可用，详情/改删依赖其他 code |
| 权限管理 | `auth:permission:list`（`menu/seed.go:169`） | `auth:permission:view`（`permission_handler.go:10`） | 普通角色 403 |
| 菜单管理 | `auth:menu:list`（`menu/seed.go:175`） | `auth:menu:list`（路由表） | 读写权限耦合在 `list` 上，语义错误 |
| 日志审计 | 无 `view`，只有导出 `audit_log:log:export`（`menu/seed.go:278`） | `audit_log:log:view`（`audit_log/handler.go:28`） | 菜单可见，但列表/详情 403 |
| License | 无 `license:license:view`，只有 `create`（`menu/seed.go:287`） | `license:license:view`（`license/handler.go:23`） | 普通角色看不到授权状态 |
| 模块管理 | 无 `module_manager:module:view`（`menu/seed.go:257-269`） | `module_manager:module:view`（`module_manager/handler.go:25`） | 普通角色无法进入模块页 |
| 媒体库 | 只有页面 `media:media:view`（`menu/seed.go:575`） | 上传/删除要求 `media:media:upload/delete` | 上传、删除按钮无法授权 |
| 直播间 | 只有页面 `media:live:play`（`menu/seed.go:581`） | 创建/停止要求 `media:live:push/stop` | 普通角色无法推流/停流 |

结论：**不是某一条权限没生效，而是权限码的词表没有单一事实源**。管理员在角色树里勾选的是 A，后端校验的是 B，必然 403。

#### 1.1.2 鉴权 fail-open

`middleware/dynamic_permission.go`：

- 查表异常 → 直接 `c.Next()` 放行（第 36–40 行）；
- 路由未在 `route_perm` 配置 → 直接放行（第 41–43 行）。

这意味着：

- 新加的路由只要忘记写种子，就是“登录即可访问”；
- DB 抖动、表被清空、迁移失败时，所有受保护接口全部放行；
- `route_perm` 表可在运行时由管理员编辑，等于把“开放哪些接口”变成可被篡改的开关。

#### 1.1.3 同一接口两套鉴权，且覆盖不全

- `ssl_proxy`、`tcps_proxy` 的 Handler **没有任何** `RequirePermission`，完全依赖 `route_perm` 表；
- `auth/role` Handler 也没有处理器级校验；
- 模块管理、License、审计等又同时存在路由表 + Handler 两套校验。

结果：有的接口靠表、有的靠代码，任何一处漏配就形成缺口，且无法通过阅读路由注册代码判断权限。

#### 1.1.4 `auth_permission` 不参与鉴权

- 角色实际绑定的是 `auth_role_menu`（菜单），权限码来自 `platform_menu.perms`；
- 权限管理页只读 `auth_permission`（`permission_handler.go` 只有 GET）；
- `auth_permission` 与菜单 `perms` 又没有同步机制。

所以“权限管理”页面看到的是另一份数据，改它不会影响授权，属于**功能不完整且误导运维**。

#### 1.1.5 前端权限状态不可靠

- 权限数组持久化在 `localStorage`（`store/user.ts:15-27`），角色变更后不刷新，直到重新登录；
- `v-permission` 直接 `removeChild`（`directives/permission.ts`），权限变化后元素无法恢复；
- 前端没有超管绕过逻辑，后端 `isAdminUserContext` 却会绕过，前后端表现不一致；
- 前端路由守卫只依赖后端菜单树，没有再校验 `meta.perms`，一旦菜单 `perms` 为空就所有登录用户可见。

#### 1.1.6 超管判定不可控

`rbac.IsAdminUser` 的兜底是“用户名等于 `admin` 即超管”（`rbac/permission.go:97-104`）。只要存在这个用户就永久拥有全部权限，无法降权；同时角色码 `admin` / `super_admin` 也会触发绕过。缺少显式的 `is_super_admin` 标记。

#### 1.1.7 License 配额/模块授权从未生效

`license.CheckUserQuota()`、`license.CheckModuleAuthorized()` 仅被测试引用，业务 Handler 从未调用。也就是说：

- `max_users` 只是展示字段；
- 未授权模块仍然可以安装/启用/访问；
- License 过期后除启动日志外没有任何实际阻断。

#### 1.1.8 状态枚举不统一

- 用户：`status=1` 启用、`0` 禁用（`models/auth.go:15`）；
- 菜单：`status=0` 正常、`1` 停用（`models/menu.go:25`、`42`）；
- 路由权限：`status=0` 启用（`route_perm/service.go:69`）；
- 模块：字符串 `active/...`。

同一个“状态”字段在不同表语义相反，前端很容易显示反、筛选反。

### 1.2 日志不可用（P0/P1）

| 位置 | 现状 | 问题 |
|---|---|---|
| 全局日志 | `internal/logger/logger.go` 只写 `os.Stdout` | 无文件、无轮转、无级别分文件，服务重启/容器回收即丢失 |
| 审计日志 | `audit_log/middleware.go` 记录 `METHOD path` | 无请求体/变更前后值；`POST /auth/login` 被记成 `create`；所有 GET 都入库，量大且价值低；无留存清理 |
| 登录事件 | `auth.LogAuthEvent` 只写 stdout | 登录失败、改密、刷新 token 等不进审计表，日志页看不到 |
| SSL 代理日志 | 模板写了 `access.log`/`error.log`，但 `ssl_proxy/handler.go:202-207` 是空壳 | 前端无法查看/下载/tail；错误只能上服务器 |
| TCPS 日志 | `tcps_proxy/handler.go:223-245` 只读 `error.log` | 没有 access 日志，4 层代理排障信息不足 |
| 证书模块 | `crypto/service.go` 写审计表；`adapter.go` 只打 debug | core 调用的 stdout/stderr、耗时、失败原因没有持久化 |
| 音视频 | ZLM 日志重定向到单文件（`live/engine.go:292-305`）；ffmpeg/ffprobe 只打 warn | 无 API、无轮转、无按房间/任务关联，排障要登录服务器 |
| 扩展性 | 每个模块各自 `log.Info()` | 没有统一 Source/Stream 抽象，新增模块必须改日志页 |

### 1.3 License 现状（P0/P1）

- 只有客户端侧：`ImportLicense`、`ActivateLicense`、`GetLicenseStatus`；
- 签名是 `HMAC-SHA256(secret, payload)`（`license/validator.go:32-49`），客户端必须持有同一个 secret 才能验签，**持有客户端就能伪造 License**；
- 没有授权服务端、没有申请单/审批、没有激活码生命周期、没有吊销/续期/换机；
- `CheckUserQuota` / `CheckModuleAuthorized` 未接入；
- 机器码只由 MAC + OS + 架构生成（`validator.go:67-85`），换网卡/容器化就漂移；
- 无时钟回拨检测、无宽限期、无最后校验时间。

### 1.4 白盒加密现状（P0）

`core/src/tool/src/whitebox_sm4.c`：

```c
static const unsigned char WB_MASTER[32] = { 0x31,0x32,... };  // 第 46-51 行
```

- 全平台同一把主密钥，硬编码在二进制里；
- 文件密钥 = `SHA256(WB_MASTER || salt)`，拿到二进制 + 密文即可解密；
- 没有 key_id、没有轮换、没有机器绑定；
- 解密会写临时明文文件（`whitebox_client.go:98-115`），异常退出可能残留；
- 更严重的是：SSL/TCPS 代理解析证书时把私钥**明文长期写入 conf 目录**（`ssl_proxy/cert_resolver.go:326-334`），白盒加密在这些场景下被完全绕过；
- `core-go/internal/whitebox/whitebox.go` 还是旧的 `--pass` 接口，与 backend-go 实际调用的无参接口不一致，属于历史残留，容易误用。

### 1.5 系统管理其他不规范点

- 菜单/路由种子“存在即跳过、不更新字段”（`menu/seed.go:606-609`、`677-679`），代码里修正了 `perms`，已有数据库不会变；
- 路由种子只增不删（`route_perm/seed.go:202-240`），路由改名后旧映射残留，且多 code 是“或”语义，可能继续放行旧权限；
- `auth_user.last_login_at/last_login_ip` 字段存在但从未写入；
- 登录无失败次数限制、无锁定、无验证码；
- 角色编辑页前端校验只允许 `[a-z_]`（`RoleFormModal.vue:218`），后端允许数字，前后端不一致；
- `views/audits/index.vue` 未被任何菜单/路由引用，属于死代码；
- 模块卸载时对 `auth_role_permission` 的清理仍在执行（`permission_service.go:190-193`），但该表已不参与鉴权，清理逻辑与实际模型脱节。

---

## 2. 目标与设计原则

1. **单一事实源**：权限码只允许有一个定义处，菜单、路由、处理器全部由它派生或校验。
2. **服务端强制**：前端权限只负责体验，后端每个受保护接口必须显式声明权限；默认拒绝。
3. **Fail-closed**：鉴权依赖的数据缺失/异常时拒绝，而不是放行。
4. **可观测**：任何一次失败都能用 `request_id` 串起“前端请求 → 审计日志 → 应用日志 → 代理/引擎日志”。
5. **渐进迁移**：所有破坏性变更提供兼容期、双读/双验、数据修复脚本和回滚方案。
6. **安全默认**：密钥不落库、不写日志；私钥最小化落盘；License 使用非对称签名。
7. **可扩展**：新增业务模块只需注册日志 Source、权限码、菜单，不改日志中心核心。

---

## 3. 方案 A：权限与系统管理整改

### 3.1 统一权限模型

#### 3.1.1 权限码规范

统一格式：

```
{module}:{resource}:{action}
```

约束：

- `module`：小写字母开头，`[a-z0-9_]`，与 `module_manager` 的模块 ID 一致；
- `resource`：小写字母/数字/下划线；
- `action`：固定词表，禁止同义词：
  - 读：`view`
  - 写：`create` / `update` / `delete`
  - 数据：`export` / `import` / `download` / `upload`
  - 运行：`start` / `stop` / `restart`
  - 运维：`config` / `logs` / `run` / `rollback`
  - 特殊：`sign` / `cancel` / `manage`
- 不再使用 `list` 作为读权限；统一迁移为 `view`。

#### 3.1.2 菜单与权限的关系

保留现有“角色 → 菜单”授权模型（改动最小、与若依一致），但明确：

- `M` 目录：不挂 `perms`；
- `C` 页面：挂“进入页面”的 `view` 权限；
- `F` 按钮：挂具体动作权限；
- 一个 `perms` 只能出现在一个菜单节点上（数据库唯一约束，`perms` 非空时唯一）；
- `auth_permission` 降级为“权限码字典/文档”，由菜单种子自动同步，**不再作为授权来源**；
- 权限管理页改为“权限清单 + 被哪些菜单/角色引用”，并提供“同步字典”按钮，而不是让运维误以为在这里改授权。

#### 3.1.3 状态枚举统一

新增常量包 `internal/constants/status.go`，全平台统一：

```go
type Status int8

const (
    StatusDisabled Status = 0
    StatusEnabled  Status = 1
)
```

数据库层建议新增 `status_v2` 或直接迁移现有字段：

- 用户：`0=禁用, 1=启用`（保持不变）；
- 菜单/路由/模块：统一改为 `0=禁用, 1=启用`；
- 迁移脚本负责把菜单/路由的旧值 `0/1` 反转；
- 前端统一使用 `status === 1` 表示启用。

> 如果担心一次性迁移风险，可先保留数据库旧值，在 API 层统一转换并在响应中返回 `status_text`，但必须在同一版本内完成，不能长期双语义。

### 3.2 权限码修正表（必须落库）

| 功能 | 统一后的页面权限（C） | 按钮权限（F） |
|---|---|---|
| 用户管理 | `auth:user:view` | `auth:user:create` / `edit` / `delete` |
| 角色管理 | `auth:role:view` | `auth:role:create` / `edit` / `delete` |
| 权限管理 | `auth:permission:view` | 无（只读） |
| 菜单管理 | `auth:menu:view` | `auth:menu:create` / `update` / `delete` |
| 路由权限 | `auth:route_perm:view` | `auth:route_perm:create` / `update` / `delete` |
| 模块管理 | `module_manager:module:view` | `create` / `edit` / `delete` |
| 日志审计 | `audit_log:log:view` | `audit_log:log:export` |
| License | `license:license:view` | `license:license:create`（导入/激活） |
| 媒体库 | `media:media:view` | `upload` / `download` / `delete` |
| 直播间 | `media:live:play` | `media:live:push` / `stop` |
| SSL 代理 | `ssl_proxy:proxy:view` | `create` / `update` / `delete` / `start` / `stop` / `config` / `logs` |
| TCPS 代理 | `ssl_proxy:tcps:view` | `create` / `update` / `delete` / `start` / `stop` / `config` / `logs` |
| 证书/CA/CSR/CRL | 现有 `crypto_console:*:view` | 现有动作码 |
| 系统运行日志（新增） | `system:log:view` | `system:log:export` |

配套修改：

- `menu/seed.go`：把 `list` 全部替换为 `view`；补齐缺失的 C 页面权限；补齐媒体/直播按钮节点；
- `route_perm/seed.go`：与上表一致；删除 `auth:user:view` 与菜单不一致的历史条目；
- 各 Handler：只使用上表 code；
- `auth/seed.go`：`DefaultPermissions` 补齐 `auth:menu:view`、`auth:route_perm:view`、`module_manager:module:view`、`audit_log:log:view`、`license:license:view`、`system:log:*` 等缺失项。

### 3.3 后端改造

#### A-01 统一鉴权入口（推荐：Handler 显式声明，路由表只做审计/展示）

**推荐方案**：以路由注册处的 `RequirePermission` 为唯一执行点，彻底移除 `DynamicPermission` 的运行时决策；`route_perm` 表保留为“接口权限清单”，由启动自检生成/校验，供运维查看，不参与放行。

理由：

- 代码即文档，新增路由必须显式给权限，漏写会在启动自检/测试中失败；
- 不受 DB 数据被误删/篡改影响；
- 不需要维护 `c.FullPath()` 与种子的精确匹配。

落地方式：

```go
// internal/routerx/registry.go
type Registry struct{ routes []RouteMeta }

func (r *Registry) GET(group *gin.RouterGroup, path, perm string, h gin.HandlerFunc) {
    group.GET(path, middleware.RequirePermission(perm), h)
    r.routes = append(r.routes, RouteMeta{Method: "GET", Pattern: group.BasePath() + path, Perm: perm})
}
```

启动时：

- 收集所有通过 `Registry` 注册的路由；
- 与 `route_perm` 表对比：缺失则告警/自动补，存在但代码中不存在的标记为 `stale`；
- 不一致默认直接 `Fatal`；仅排障时允许 `PERM_STRICT=false` 降级为告警。

**已确认：直接移除 `DynamicPermission`，不做双跑过渡。**

- 删除 `middleware/dynamic_permission.go` 及 `cmd/server/main.go` 中的注册；
- 所有受保护路由必须在注册处显式声明 `RequirePermission`，漏写由启动自检直接失败；
- `route_perm` 表保留为“接口权限清单”，仅用于展示、审计与自检，**不参与放行**；
- 白名单仅保留：`/health`、`/auth/login`、`/auth/refresh`、`/menus/routers`、静态资源；
- 启动自检：开发/生产默认 `Fatal`；仅排障时允许 `PERM_STRICT=false` 临时降级为告警，并在启动横幅中显著提示。

#### A-02 权限加载与超管

- `rbac.LoadUserPermissions` 增加请求级缓存（同一请求只查一次），保留每次请求从 DB 读取，保证角色变更立即生效；
- 新增 `auth_user.is_super_admin`（或 `auth_role.is_super_admin`），替代“用户名=admin / 角色码=admin”的隐式判定；
- `IsAdminUser` 只认显式标记，删除用户名字符串兜底；
- 前端登录/`/auth/me` 返回 `is_super_admin`，`hasPermission` 对超管直接返回 true；
- 支持通配符 `*:*:*`（仅超管使用，普通角色禁止配置）。

#### A-03 用户管理补齐

- 创建用户前调用 `licenseSvc.CheckUserQuota()`；启用禁用用户同样校验；
- 写入 `last_login_at/last_login_ip/login_count`；
- 增加登录失败计数与锁定：
  - 同用户名连续失败 5 次锁定 15 分钟；
  - 同 IP 失败 20 次/分钟限流；
  - 锁定状态写入 `auth_user.locked_until`；
- 增加“强制下线”：撤销该用户全部 Refresh Token（已有 `RevokeAllUserTokens`，补 API/按钮）；
- 保护最后一个超管：禁止删除/禁用/移除其超管角色；
- 密码策略：最小长度、复杂度、禁止与用户名相同、首次登录强制改密（可选）；
- 用户表单增加角色必选校验、邮箱格式校验、状态说明。

#### A-04 角色管理补齐

- 增加 `status`、`sort`、`data_scope`（全部/本部门/本人，先预留字段）；
- `is_system=1` 的角色禁止改 code、禁止删除、禁止清空菜单；
- 编辑角色时返回“生效权限码预览”，让管理员看到勾选菜单最终产生哪些 code；
- 增加“复制角色”“查看关联用户”“批量移除用户”；
- 角色变更后写审计日志（当前只有部分操作写 stdout）。

#### A-05 菜单管理补齐

- `perms` 改为从权限字典下拉选择，或输入时强校验格式 + 唯一性；
- 保存时校验：`M` 不允许 `perms`；`C` 必须是 `*:view`（或明确的页面权限）；`F` 必须有 `perms`；
- 删除菜单前检查子节点、角色绑定、路由引用，事务内清理 `auth_role_menu`；
- 菜单变更后使前端路由缓存/权限缓存失效（返回版本号或 `ETag`）；
- 支持“导出菜单树 / 导入菜单树”，便于交付与升级；
- 所有写操作接入审计日志，记录变更前后差异。

#### A-06 权限管理页改造

- 数据来源改为“权限字典 + 菜单引用 + 角色引用”；
- 只读展示 code、名称、所属模块、菜单节点、被哪些角色使用；
- 提供“一致性检查”按钮：列出
  - 菜单里存在但字典缺失的 code；
  - 字典里存在但没有菜单引用的 code；
  - 路由/处理器使用但菜单未定义的 code；
- 不再提供“在这里新增权限就生效”的误导性入口。

#### A-07 License 强制点接入

- 新增 `middleware.ModuleLicenseGuard(moduleID)`，挂在付费模块路由组上；
- `CheckUserQuota` 接入用户创建/启用；
- 模块安装/启用前调用 `CheckModuleAuthorized`；
- License 状态缓存 30–60 秒，导入/激活后主动失效；
- 过期策略：
  - 核心模块（登录、License 页、系统管理）始终可用；
  - 付费模块返回 403 + 明确错误码；
  - 提供宽限期（默认 7 天）与只读模式（可配置）。

### 3.4 前端改造

#### A-08 权限状态

- `store/user.ts`：
  - 只持久化 token，不再持久化 `permissions` / `user` 作为授权依据；
  - 启动时调用 `/auth/me` 获取最新用户、角色、权限、`is_super_admin`；
  - `hasPermission` 支持超管与 `*:*:*`；
- `directives/permission.ts`：
  - 改为 `v-if` 语义（`display:none` 或条件渲染），权限变化后可恢复；
  - 支持数组（任一命中）与 `v-permission.all`（全部命中）；
- `router/index.ts`：
  - 动态路由注册后，按 `meta.perms` 做一次客户端兜底校验，无权限跳 403；
  - 后端仍是最终裁决。

#### A-09 页面体验

- 用户/角色/菜单/权限页统一：
  - 查询区、重置、分页参数校验；
  - 新增/编辑抽屉或弹窗字段与后端 DTO 对齐；
  - 删除二次确认 + 影响提示（关联用户/子菜单）；
  - 空态、加载态、错误态；
- 角色树：
  - 勾选父节点时明确提示“仅授予目录访问，不自动授予子页面按钮”；
  - 提供“仅看已选”“展开全部”“按模块过滤”；
- 状态列统一文案与颜色，避免 0/1 反义；
- 删除未引用的 `views/audits/index.vue`（或合并到新日志中心）。

### 3.5 数据修复与迁移

新增 goose 迁移 `00012_rbac_normalize.sql`：

1. 菜单 `perms` 映射：`auth:user:list → auth:user:view`、`auth:role:list → auth:role:view`、`auth:permission:list → auth:permission:view`、`auth:menu:list → auth:menu:view`、`auth:route_perm:list → auth:route_perm:view`；
2. 补齐缺失菜单/按钮（按 3.2 表）；
3. 为 `platform_menu.perms` 增加“非空唯一”索引；
4. 清理 `route_perm` 中已不存在的路由/旧 code；
5. 给 `auth_user` 增加 `is_super_admin`、`locked_until`、`login_count`，把现有 `admin` 用户置为超管；
6. 统一菜单/路由状态值；
7. 写入迁移日志（`platform_migration_log`）。

同时改造种子机制：

- `ensureOneMenu` 从“存在即跳过”改为“按稳定键（`name` 或 `micro_app+path`）upsert”；
- 只更新种子负责的字段（`perms/component/path/menu_type`），不覆盖运维改过的 `visible/order_num`；
- `route_perm.EnsureSeedData` 增加 `seed_version`，启动时按版本清理旧映射；
- 生产环境默认不自动改数据，只输出差异报告，由 `make migrate-up` 执行。

### 3.6 验收标准

- [ ] 新建“只读用户”角色，只勾选用户/角色/日志/License 页面：
  - 能列表、详情；
  - 不能新增/编辑/删除；
  - 不出现 403。
- [ ] 新建“运维用户”角色，勾选 SSL/TCPS 全部按钮：所有代理操作可用；未勾选删除时删除按钮不可见且接口 403。
- [ ] 任意普通角色直接请求未授权接口，返回 403 而不是 200。
- [ ] 清空 `route_perm` 表后，受保护接口仍然按代码权限拒绝（不因表缺失放行）。
- [ ] 角色菜单变更后，无需重新登录，下一次请求即生效。
- [ ] 超管标记取消后，即使用户名是 `admin` 也不再绕过。
- [ ] 启动自检能列出所有“代码使用但菜单未定义”的权限码。
- [ ] 鉴权矩阵测试覆盖：4 类角色 × 全部受保护路由。

---

## 4. 方案 B：统一日志中心

### 4.1 日志分层

| 类型 | 内容 | 存储 | 保留 | 查询方式 |
|---|---|---|---|---|
| 审计日志 | 谁在什么时间对什么资源做了什么，成功/失败、变更前后 | DB `audit_log_operation` | 180–365 天 | 结构化查询 |
| 系统运行日志 | 后端应用日志（WARN/ERROR 必存，INFO 可配） | DB `platform_system_log` + 文件 | DB 30 天，文件 14 天 | 结构化查询 + 全文 |
| 访问日志 | SSL/TCPS 代理 access、媒体播放/推流 | 文件（JSON Lines） | 7–30 天 | tail / 过滤 / 下载 |
| 错误日志 | nginx error、ZLM、ffmpeg、core 工具 stderr | 文件 + 可选 DB 摘要 | 14–30 天 | tail / 过滤 |
| 任务日志 | 证书签发、导入、批量操作 | 审计表 + 文件 | 180 天 | 按 request_id/任务 ID |

所有层统一使用 `request_id` 关联；代理层将 `X-Request-ID` 透传给后端。

### 4.2 后端日志基建

#### B-01 改造 `internal/logger`

- 输出：stdout（容器/ systemd）+ 文件（本地排障）；
- 格式：JSON Lines，字段固定：
  ```json
  {"time":"...","level":"error","module":"ssl_proxy","source":"app","request_id":"...","user_id":1,"msg":"...","error":"...","file":"...","line":123}
  ```
- 轮转：按大小（默认 100MB）+ 保留天数（默认 14 天），可用 `lumberjack` 或自研 janitor；
- 级别：`LOG_LEVEL` 控制 stdout/文件；支持按模块覆盖 `LOG_LEVEL_MODULES=ssl_proxy:debug,media:info`；
- 脱敏：统一 Hook，对 `password/token/secret/private_key/authorization/cookie/license_key` 等字段替换为 `***`；
- 采样：高频 INFO 支持 `LOG_SAMPLE_RATE`，ERROR 不采样。

#### B-02 新增 `platform_system_log` 模型

```go
type SystemLog struct {
    ID        uint      `gorm:"primaryKey"`
    Level     string    `gorm:"size:10;index"`
    Module    string    `gorm:"size:50;index"`
    Source    string    `gorm:"size:50;index"` // app/core/nginx/zlm/ffmpeg
    Message   string    `gorm:"type:text"`
    Fields    string    `gorm:"type:json"`     // 结构化字段
    RequestID *string   `gorm:"size:64;index"`
    UserID    *uint     `gorm:"index"`
    Username  *string   `gorm:"size:50"`
    File      *string   `gorm:"size:255"`
    Line      *int
    CreatedAt time.Time `gorm:"index"`
}
```

写入策略：

- `ERROR/FATAL` 全量写；
- `WARN` 全量写（可配置采样）；
- `INFO` 默认不写 DB，只写文件；需要排障时通过配置临时开启；
- 异步批量写入（channel + 1s/200 条 flush），队列满时丢弃并计数，绝不阻塞业务；
- 独立保留任务：每天清理超过 `SYSTEM_LOG_RETENTION_DAYS` 的数据。

#### B-03 新增 `internal/loghub`

```go
type Stream struct {
    Name     string // access / error / app / task
    Kind     string // json / plain
    Path     string
    MaxBytes int64
}

type Source interface {
    ID() string
    Name() string
    Permission() string
    Streams(ctx context.Context) ([]Stream, error)
}

type Registry struct {
    sources map[string]Source
}

func (r *Registry) Register(s Source)
func (r *Registry) List() []SourceInfo
func (r *Registry) Open(sourceID, stream string) (io.ReadCloser, error)
```

安全约束：

- `Path` 必须位于配置允许的根目录下（`filepath.EvalSymlinks` + `filepath.Rel` 校验）；
- 禁止 `..`、绝对路径注入、设备文件；
- 单次读取上限（默认 2MB / 5000 行）；
- 只读打开，不修改原文件；
- 权限按 `Source.Permission()` 校验，下载额外要求 `system:log:export`。

能力：

- `Tail(lines)`：从文件尾部倒序分块读取；
- `Since(cursor)`：记录 `inode + offset`，支持轮转后重新定位；
- `Filter`：时间范围、级别、关键字、request_id；
- `Follow`：SSE 推送新增行，带心跳与超时。

#### B-04 审计日志增强

- 增加 `before` / `after` JSON 字段（或 `detail` 内结构化 `changes`）；
- 动作词表：`login/logout/create/update/delete/export/import/activate/start/stop/restart/sign/revoke`；
- 登录、登出、刷新失败、改密、授权变更必须进审计表，不只写 stdout；
- 只记录写操作和敏感读（导出、下载、查看私钥元数据）；普通 GET 默认不进审计，降低噪音；
- 增加 `resource_name`、`result`、`duration_ms`；
- 保留策略：默认 365 天，按月分区/归档（SQLite 用归档表 + 删除）。

### 4.3 SSL / TCPS 代理日志

#### B-05 nginx 日志格式

在模板中定义统一 JSON 格式：

```nginx
log_format platform_json escape=json
  '{"time":"$time_iso8601","request_id":"$request_id",'
  '"remote_addr":"$remote_addr","remote_port":"$remote_port",'
  '"method":"$request_method","uri":"$request_uri","status":$status,'
  '"bytes_sent":$body_bytes_sent,"request_time":$request_time,'
  '"upstream_addr":"$upstream_addr","upstream_status":"$upstream_status",'
  '"upstream_time":"$upstream_response_time",'
  '"ssl_protocol":"$ssl_protocol","ssl_cipher":"$ssl_cipher",'
  '"ssl_client_verify":"$ssl_client_verify","ssl_client_s_dn":"$ssl_client_s_dn",'
  '"user_agent":"$http_user_agent"}';

access_log {{log_dir}}/access.log platform_json;
error_log  {{log_dir}}/error.log {{error_log_level}};
```

上游透传：

```nginx
proxy_set_header X-Request-ID $request_id;
```

后端 `RequestID` 中间件优先复用合法的入站 `X-Request-ID`，保证代理访问日志、应用日志、审计日志同一个 ID。

#### B-06 SSL Handler 实现

`GET /api/v1/ssl-proxies/:id/logs?stream=access|error&tail=200&level=&keyword=&start=&end=`

- 通过 `loghub` 读取对应实例日志；
- 返回 `{path, stream, items:[{time,level,raw,fields}], truncated}`；
- 增加 `GET .../logs/download?stream=...`；
- 增加 `GET .../logs/follow`（SSE）；
- 权限：`ssl_proxy:proxy:logs`；下载额外 `system:log:export`。

#### B-07 TCPS 补齐

- 模板增加 stream 的 `log_format` 与 `access_log`；
- 与 SSL 共用 `loghub` 读取逻辑，删除 `tcps_proxy` 内重复的 `readLastLines`；
- 支持 `access/error` 两个 stream。

#### B-08 轮转

- 安装时生成 `/etc/logrotate.d/platform-proxy`：
  ```
  /opt/plats_tool/user_data/logs/**/*.log {
      daily
      rotate 14
      size 100M
      missingok
      notifempty
      compress
      delaycompress
      postrotate
          [ -f /run/platform-nginx-*.pid ] && kill -USR1 $(cat ...)
      endscript
  }
  ```
- 或由后端 janitor 统一轮转，轮转后向 nginx 发 `USR1`；
- 磁盘水位保护：超过 90% 时只保留最近 N 天并告警。

### 4.4 证书模块日志

- `crypto/adapter.go` 每次调用 core：
  - 记录 `op/request_id/duration_ms/exit_code`；
  - stdout/stderr 写入 `logs/crypto/core.log`（按大小轮转）；
  - 失败时把 stderr 摘要写入 `platform_system_log`（`source=core`）；
  - 参数只记录摘要（`params_digest`），不记录私钥、口令、CSR 内容。
- 证书生命周期（创建 CA、签发、导入、导出、吊销、CRL）：
  - 审计表记录业务事件；
  - 文件日志记录技术细节；
  - 增加 `crypto_console:log:view` 或复用 `crypto_console:audit:view`。
- 新增 Source：`crypto`，Streams：`core`、`cert`、`task`。

### 4.5 音视频日志

- **ZLM**：
  - `config.ini` 的 `[log] file` 指向 `logs/live/zlm.log`；
  - 后端托管时 stdout/stderr 也写入该文件；
  - Source：`live`，Stream：`zlm`；
  - 解析 ZLM 日志级别/流 ID，支持按 `stream` 过滤。
- **媒体库**：
  - ffprobe/ffmpeg 调用记录 `upload_id/media_id/op/duration/exit_code`；
  - stderr 写 `logs/media/ffmpeg.log`；
  - Source：`media`，Stream：`ffmpeg`、`app`。
- **业务事件**：
  - 上传开始/完成/失败、转码、缩略图、删除；
  - 直播间创建/推流/断流/停止；
  - 写入审计 + 系统日志，带 `media_id`/`room_id`/`stream_id`。

### 4.6 日志中心 API

| 方法 | 路径 | 权限 | 说明 |
|---|---|---|---|
| GET | `/api/v1/logs/sources` | `system:log:view` | 可用日志源/实例/流 |
| GET | `/api/v1/logs/:source/:stream` | `system:log:view` + 源权限 | tail/filter |
| GET | `/api/v1/logs/:source/:stream/download` | `system:log:export` | 下载 |
| GET | `/api/v1/logs/:source/:stream/follow` | `system:log:view` | SSE 实时 |
| GET | `/api/v1/system-logs` | `system:log:view` | DB 运行日志查询 |
| GET | `/api/v1/system-logs/export` | `system:log:export` | 导出 |
| GET | `/api/v1/audit-logs` | `audit_log:log:view` | 现有审计 |
| GET | `/api/v1/audit-logs/:id` | `audit_log:log:view` | 详情（含 changes） |

统一分页/过滤参数：

```
page, page_size, start_time, end_time, level, keyword, request_id, module, source, stream
```

返回：

```json
{
  "code": 0,
  "data": {
    "items": [{"time":"...","level":"error","raw":"...","fields":{}}],
    "total": 0,
    "truncated": false,
    "cursor": "inode:offset",
    "sources": []
  }
}
```

### 4.7 前端日志中心

页面结构：

```
日志中心
├── 审计日志（现有页面增强：变更前后、request_id 跳转）
├── 系统日志（模块/级别/时间/关键字；request_id 搜索）
├── 代理日志
│   ├── SSL 代理 → 实例 → access / error
│   └── TCPS 代理 → 实例 → access / error
├── 证书日志 → core / cert / task
└── 音视频日志 → media / live(zlm)
```

交互：

- 左侧源树，右侧日志表格；
- 顶部：时间范围、级别、关键字、request_id、自动刷新（5s/10s/关闭）；
- 行展开显示 JSON 字段；
- “复制 request_id”“查看关联审计”“下载本段时间日志”；
- 大文件只加载尾部，滚动到顶部再加载更早（游标分页）；
- 错误行高亮，支持只显示 ERROR/WARN。

### 4.8 安全与留存

- 日志内容脱敏：Authorization、Cookie、密码、私钥、License key、激活码；
- 日志文件权限 `0640`，属主 `platform`，目录 `0750`；
- 下载/导出必须审计；
- 防路径穿越：只允许注册过的 Stream，不接受前端传路径；
- 容量保护：单文件上限、总目录上限、保留天数、磁盘水位；
- 不允许在日志中输出完整请求体（只输出字段摘要/长度）。

### 4.9 新模块接入 SOP

1. 在 `internal/loghub` 实现 `Source`（`ID/Name/Permission/Streams`）；
2. 在 `cmd/server/main.go` 注册；
3. 在菜单种子增加 `system:log:view` 下的入口或复用模块菜单；
4. 在权限清单（`route_perm`，仅展示/自检）增加对应 code；
5. 前端无需改动（源树自动出现）。

### 4.10 验收标准

- [ ] 服务重启后 `logs/app.log` 仍在，按天/大小轮转。
- [ ] 任意 500 错误能在“系统日志”按 `request_id` 查到，并能跳转到审计日志。
- [ ] SSL 代理实例可查看/下载/实时 tail `access.log` 与 `error.log`。
- [ ] TCPS 代理同样具备 access/error 两个流。
- [ ] ZLM 停止/异常退出原因可在“音视频日志”看到，不需要登录服务器。
- [ ] 证书签发失败时，core stderr 摘要可在“证书日志”看到，且不含私钥/口令。
- [ ] 日志接口无法读取允许根目录之外的文件（路径穿越测试）。
- [ ] 日志中出现 `password/token/private_key` 时已被脱敏。

---

## 5. 方案 C：License 授权体系（服务端管控 + 客户端 SDK）

### 5.1 定位与部署

License 的目标只有两件事：

1. **唯一识别当前机器**：同一份授权复制到另一台机器不可用；
2. **由内部 License 服务端集中授权管控**：授权哪些服务、多少个、到什么时候。

| 角色 | 部署 | 职责 |
|---|---|---|
| License Server（授权服务端） | 厂商内部独立进程 `license-server` + 独立 DB | 产品/客户/申请单/签发/续期/吊销/换绑/服务数量与有效期管控/审计 |
| License Client（产品端） | 现有 `backend-go` + 业务程序 | 机器码生成、授权导入/激活、验签、服务数量与有效期校验、状态展示 |

边界说明：

- License 服务端**仅供内部使用**，部署在厂商内网；私钥只存在于服务端，不需要考虑“私钥进入产品机”的问题。
- 产品端只内置**公钥**，用于验签；无法伪造授权。
- 加密算法统一使用项目自带国密库（tongsuo 的 SM2/SM3/SM4），**不考虑跨平台**，直接复用 `core/libs` 与现有构建链。
- 支持两种授权方式：离线 `.lic` 文件导入（默认）、在线激活码激活（可选）。

### 5.2 机器唯一识别机制

机器码是 License 的绑定主体，必须稳定且难以伪造。

采集因子（按稳定性排序）：

| 因子 | 来源 | 权重 |
|---|---|---|
| machine-id | `/etc/machine-id` | 主 |
| DMI UUID | `/sys/class/dmi/id/product_uuid` | 主 |
| 主板序列号 | `/sys/class/dmi/id/board_serial` | 主 |
| 根磁盘序列号 | `lsblk` / `/dev/disk/by-id` | 主 |
| CPU 型号 + 核心数 | `/proc/cpuinfo` | 辅 |
| 主网卡 MAC | `net.Interfaces` | 辅（仅辅助，允许变化） |

生成规则：

```
factors = [machine_id, dmi_uuid, board_serial, disk_serial]
stable_hash = SM3(canonical(factors))
machine_code = "MC2-" + base32(stable_hash[:20])
```

- 校验时要求 4 个主因子中至少 3 个匹配（允许单点硬件更换）；
- MAC/CPU 只参与辅助校验，不单独决定绑定；
- 机器码在 License 页面展示、可复制，用于向厂商申请授权；
- 换机/重装必须走“换绑”流程：服务端审批后签发新 License，旧 License 吊销；
- 记录 `last_seen_at`（签名后存储），检测时钟回拨：当前时间 < `last_seen_at - 容差` → 进入宽限并写审计。

### 5.3 授权维度

License payload 支持以下授权维度，覆盖“服务数量 + 时间 + 模块 + 用户数”：

| 字段 | 说明 |
|---|---|
| `machine_code` | 绑定机器码 |
| `product_id` / `edition` | 产品与版本 |
| `authorized_modules` | 允许启用的模块列表 |
| `service_quotas` | **按服务类型的最大实例数**，如 `{"ssl_proxy": 5, "tcps": 3, "media": 10}` |
| `max_services` | 所有服务实例总数上限（可选，0 表示不限制） |
| `max_users` | 用户数上限（可选） |
| `not_before` / `expires_at` | 授权生效/到期时间 |
| `grace_days` | 到期宽限天数（默认 7） |
| `features` | 功能开关（HA、审计天数等） |
| `license_id` / `serial` | 授权唯一标识与续期序号 |
| `issued_at` / `key_id` / `alg` | 签发时间、密钥 ID、算法 |

License v2 信封示例：

```json
{
  "version": 2,
  "alg": "SM2-SM3",
  "key_id": "lic-2026-01",
  "payload": {
    "license_id": "LIC-01J...",
    "product_id": "platform",
    "edition": "enterprise",
    "customer_id": "CUST-001",
    "customer_name": "某客户",
    "machine_code": "MC2-...",
    "authorized_modules": ["ssl_proxy", "tcps", "media"],
    "service_quotas": {"ssl_proxy": 5, "tcps": 3, "media": 10},
    "max_services": 30,
    "max_users": 200,
    "not_before": "2026-11-27T00:00:00Z",
    "expires_at": "2027-11-27T00:00:00Z",
    "grace_days": 7,
    "features": {"ha": false, "audit_days": 365},
    "issued_at": "2026-11-27T00:00:00Z",
    "serial": 1
  },
  "signature": "base64..."
}
```

### 5.4 签名与格式

- 算法：`SM2-SM3`（项目自带 tongsuo/国密库），不做跨平台抽象；
- 签名对象：`"platform-license-v2" || canonical_json(payload)`；
- 服务端持有 SM2 私钥，产品端内置 SM2 公钥；
- 增加 `key_id`，支持密钥轮换与多公钥并存；
- 验签失败、`key_id` 未知、算法不支持、字段缺失 → 拒绝；
- 不使用共享 HMAC 密钥，产品端无法伪造授权；
- `.lic` 文件即上述 JSON 信封，可直接导入或通过激活码换取。

### 5.5 服务端设计（内部）

数据表：

```sql
license_product(id, code, name, editions_json, status, created_at)
license_customer(id, name, contact, email, phone, status, created_at)
license_order(id, order_no, customer_id, product_id, edition, requested_modules_json,
              requested_service_quotas_json, requested_max_users, machine_code,
              status, applied_by, approved_by, applied_at, approved_at, remark)
license_issued(id, license_id, order_id, customer_id, product_id, edition,
               payload_json, signature, key_id, alg, machine_code,
               service_quotas_json, max_services, max_users,
               issued_at, not_before, expires_at, status, revoked_at, revoke_reason,
               created_at, updated_at)
license_activation_code(id, code_hash, order_id, machine_code, max_uses, used_count,
                        expires_at, status, created_at)
license_activation(id, code_id, license_id, machine_code, ip, user_agent, activated_at)
license_revocation(id, license_id, reason, revoked_by, revoked_at, effective_at)
license_signing_key(key_id, alg, public_key, private_key_ref, status, created_at, retired_at)
license_audit(id, actor, action, resource, detail_json, request_id, ip, created_at)
```

服务端 API：

```
POST   /api/v1/license-server/products
GET    /api/v1/license-server/products
POST   /api/v1/license-server/customers
POST   /api/v1/license-server/orders                  # 提交申请（含服务数量/时间）
POST   /api/v1/license-server/orders/:id/approve
POST   /api/v1/license-server/orders/:id/reject
POST   /api/v1/license-server/orders/:id/issue        # 生成 .lic + 激活码
GET    /api/v1/license-server/licenses
GET    /api/v1/license-server/licenses/:id
POST   /api/v1/license-server/licenses/:id/renew      # 续期/调整服务数量
POST   /api/v1/license-server/licenses/:id/revoke
POST   /api/v1/license-server/licenses/:id/rebind     # 换机
GET    /api/v1/license-server/revocations?since=
POST   /api/v1/license-server/activate                # 客户端调用（可选）
GET    /api/v1/license-server/audit-logs
```

关键规则：

- 只有服务端能签发/续期/吊销/换绑/调整服务数量；
- 一个激活码默认只能激活一次、只能绑定一个机器码；
- 续期不改变 `license_id`，`serial + 1` 并更新 `expires_at`/`service_quotas`；
- 吊销列表支持按 `since` 增量拉取，离线环境可导入吊销文件；
- 所有签发/激活/续期/吊销写审计；
- 私钥只保存在服务端（文件权限 `0400` 或 KMS/HSM），不进产品包、不进日志。

### 5.6 客户端 SDK（便于接入业务程序）

提供独立包 `backend-go/pkg/licenseclient`，业务程序只需初始化一次，即可在路由/服务层做校验。

```go
type Client interface {
    // Status 返回当前授权状态（带 30–60s 缓存）。
    Status(ctx context.Context) (*Status, error)

    // Verify 校验签名、机器码、时间、模块，返回明确错误码。
    Verify(ctx context.Context) error

    // Guard 路由级中间件：未授权/过期/未绑定机器 → 403。
    Guard(service string) gin.HandlerFunc

    // CheckServiceQuota 创建服务实例前校验数量上限。
    CheckServiceQuota(ctx context.Context, service string, current int) error

    // CheckUserQuota 创建/启用用户前校验用户数上限。
    CheckUserQuota(ctx context.Context, current int) error

    // OnChange 授权变更回调（导入/激活/续期后触发缓存失效）。
    OnChange(func(Status))
}
```

接入方式（三种场景）：

1. **HTTP 路由**：`group.Use(licenseClient.Guard("ssl_proxy"))`；
2. **服务层创建前**：`if err := licenseClient.CheckServiceQuota(ctx, "ssl_proxy", count); err != nil { return err }`；
3. **CLI/后台任务**：启动时 `licenseClient.Verify(ctx)`，失败只告警，不阻断核心功能。

SDK 要求：

- 单一依赖，不引入外部服务；
- 授权文件路径、公钥、缓存时间通过配置注入；
- 错误码稳定（见 7.3），业务程序可直接映射提示；
- 支持离线：无外网时仅本地验签 + 时间/机器码校验；
- 支持热更新：导入/激活后调用 `Reload()`，无需重启。

### 5.7 强制点与配额

- 启动：验签、机器码、时间、模块，失败只告警不阻断登录；
- 路由：`Guard(service)` 对每个付费模块路由组校验；
- 服务数量：创建 SSL/TCPS/媒体/直播等服务前，按 `service_quotas` 校验当前实例数；
- 用户数量：创建/启用用户前校验 `max_users`；
- 模块授权：安装/启用前校验 `authorized_modules`；
- 定时任务：每天校验一次，更新 `last_verified_at`，到期前 30/7/1 天告警；
- 宽限期：过期后 `grace_days` 内允许只读/告警，之后付费模块 403；
- 时钟回拨：进入宽限并记录审计。

### 5.8 前端

License 页面改为 Tab：

```
当前授权 | 导入授权 | 在线激活 | 授权服务 | 授权历史 | 申请与签发（仅 server 模式）
```

- 当前授权：类型、到期日、剩余天数、用户数、服务数量总览、机器码（可复制）、状态横幅；
- 授权服务：按服务类型显示“已用/上限”，如 `SSL 代理 3/5`、`TCPS 2/3`、`媒体 1/10`；
- 导入：拖拽 `.lic` + 粘贴激活码二选一；
- 在线激活：显示机器码、输入激活码、激活结果；
- 历史：导入/激活/续期/吊销记录；
- server 模式：产品/客户/申请单/审批/签发/续期/吊销/换绑/服务数量调整；
- 无 License 时：登录可用，付费模块显示锁定页与“如何申请”说明。

### 5.9 迁移

1. 服务端先上线 v2 签发能力，现有 v1 授权由服务端统一换发 v2；
2. 产品端切换到 v2 验签（SM2 公钥内置）；
3. 存量客户在升级包中一次性导入新 `.lic`；
4. v1 HMAC 验签代码在换发完成后删除，不做长期双读；
5. 升级前备份现有 `license_license` 数据，迁移失败可回滚。

### 5.10 验收标准

- [ ] 篡改 payload 任意字段 → 验签失败。
- [ ] 用另一台机器的 machine_code 激活 → 拒绝。
- [ ] 超过 `service_quotas` 创建服务 → 拒绝并提示上限。
- [ ] 超过 `max_services` 创建服务 → 拒绝。
- [ ] 过期 License → 付费模块 403，登录/系统管理仍可用。
- [ ] 超过 `max_users` 创建用户 → 拒绝并提示上限。
- [ ] 未授权模块安装/启用 → 拒绝。
- [ ] 吊销后在线检查生效；离线导入吊销文件也生效。
- [ ] 时钟回拨 → 记录审计并进入宽限。
- [ ] 业务程序按 5.6 接入 SDK 后，路由与服务层校验均生效。
- [ ] 私钥只存在于服务端，产品包/日志/响应中均不出现。

---

## 6. 方案 D：白盒动态密钥（一机一密钥）

### 6.1 威胁模型（先对齐边界）

白盒加密解决的是**静态文件泄露**：磁盘被拷走、备份泄露、证书目录被误打包时，攻击者不能直接拿到私钥。

它**不能**防御：

- 已获得 root 且能调试进程的攻击者；
- 能替换二进制/劫持 `whitebox_sm4` 的攻击者；
- nginx 运行期内存中的明文私钥。

因此目标是：

- 去掉全局固定密钥；
- 每台机器一把随机主密钥；
- 密文复制到另一台机器无法解密；
- 支持轮换、备份、迁移；
- 尽可能缩短明文落盘时间。

### 6.2 新文件格式 WBX2

```
offset  size  field
0       4     magic "WBX2"
4       1     version = 2
5       1     alg     = 1 (SM4-GCM)
6       2     header_len
8       16    key_id
24      16    salt
40      12    iv
52      ...   ciphertext
end-16  16    tag
```

密钥派生：

```
machine_master = 32 bytes random（安装时生成）
file_key       = HKDF-SHA256(machine_master, salt || "wbx2-file", 16)
AAD            = header[0:52]
cipher         = SM4-GCM(file_key, iv, plaintext, AAD)
```

优点：

- 每个文件独立 salt/iv；
- 主密钥随机、每机一份；
- key_id 支持轮换；
- GCM 自带完整性校验，去掉单独的 HMAC 逻辑；
- 头部作为 AAD，防止 key_id/salt 被替换。

### 6.3 主密钥生命周期

#### 生成

- 安装脚本或后端首次启动时生成：
  ```
  /etc/platform/keys/wbx.key   0400 root:platform
  ```
- 内容：
  ```
  WBK1 | version | key_id | created_at | machine_binding_hash | key_material(32) | checksum
  ```
- `machine_binding_hash = SHA256(machine_code_v2 || "wbx-key")`；
- 工具启动时校验当前机器码，不一致直接拒绝。

#### 存储

优先级：

1. TPM 2.0  sealed blob（`tpm2_create` / `tpm2_unseal`），主密钥不落普通文件；
2. OS keyring / 云 KMS（可选）；
3. 文件 `0400` + 机器绑定（默认兜底）。

#### 轮换

- 支持多 key_id：`wbx.key`（当前）+ `wbx.key.old`；
- 新加密使用当前 key_id；
- 旧文件仍可用旧 key 解密；
- 提供 `--rekey` 批量重加密，完成后删除旧 key。

#### 备份/恢复

- 导出“恢复包”：主密钥用管理员口令 + Argon2id 派生 KEK 加密；
- 恢复包只允许在相同/已审批机器上导入；
- 禁止明文备份。

#### 多节点/共享存储

- 每节点独立主密钥；
- 共享存储上的密文在节点间不可直接读；
- 需要共享时，由管理端“重加密到目标节点公钥”（后续增强）。

### 6.4 CLI 改造

```bash
whitebox_sm4 --keygen --out /etc/platform/keys/wbx.key --machine-code <MC2-...>
whitebox_sm4 --encrypt <file>
whitebox_sm4 --decrypt <in> <out>
whitebox_sm4 --rekey <file>
whitebox_sm4 --status                  # 显示 key_id/算法/机器绑定

# 一次性迁移工具（仅升级窗口使用，升级后删除）
wbx-migrate --in <dir> --out <dir> --old-master <...>
```

- 不做旧参数兼容；`backend-go` / `core-go` 客户端同步改为新参数；
- 错误码区分：密钥缺失、机器不匹配、文件损坏、版本不支持、权限不足；
- 不把密钥/明文写 stderr。

### 6.5 SSL/TCPS 代理私钥落盘修复（关键）

现状 `ssl_proxy/cert_resolver.go:326-334` 把私钥明文写入 `confDir` 且不加密，白盒形同虚设。

改造流程（SSL 与 TCPS 同步）：

1. 生成配置前，从证书库取私钥；
2. 写入临时明文文件（`tmpDir`，`0600`）；
3. `nginx -t` 通过后启动/重载；
4. 启动成功后立即 `whitebox.EncryptInPlace(keyPath)`；
5. 下次重载前再解密到临时文件，重载后再次加密；
6. 进程退出/异常时清理临时文件（`defer` + 启动时清扫残留）；
7. 临时目录优先使用 `tmpfs`（`/dev/shm`），减少磁盘残留；
8. 日志中不输出私钥路径内容，只输出逻辑名。

验收：`confDir` 下所有 `*.key` 文件头必须是 `WBX2`，不能出现 `-----BEGIN PRIVATE KEY-----`。

### 6.6 迁移步骤（一次性切换，不保留 WBX1）

**已确认：不保留旧版本兼容，升级即迁移到最新格式。**

1. 升级包提供一次性迁移工具 `wbx-migrate`（仅该工具内含旧 `WB_MASTER`，用于升级窗口，不进入常驻二进制）；
2. 安装/升级脚本：
   - 停止服务，备份证书/密钥目录；
   - 生成机器主密钥（`wbx.key`）；
   - 扫描证书根目录：`WBX1` → 旧 master 解密 → WBX2 加密 → 校验 → 原子替换；明文 PEM → 直接 WBX2 加密；
   - 全量校验：逐个解密到内存比对摘要；
   - 删除 `wbx-migrate` 与旧 master 相关产物；
3. 新版本 `whitebox_sm4` **只支持 WBX2**，源码中删除 `WB_MASTER`；
4. 升级失败：从备份恢复并重试迁移，**不回退到 WBX1 运行**；
5. 迁移完成后，产品包中不得存在任何旧 master 常量或 `WBX1` 读取代码。

### 6.7 代码改动点

| 文件 | 改动 |
|---|---|
| `core/src/tool/src/whitebox_sm4.c` | 新格式、HKDF、SM4-GCM、keygen/rekey、机器绑定；删除 `WB_MASTER` |
| `backend-go/internal/modules/crypto/whitebox_client.go` | 新 CLI 参数、错误映射、临时文件安全清理 |
| `backend-go/internal/modules/ssl_proxy/cert_resolver.go` | 私钥临时落盘 + 加密回调 |
| `backend-go/internal/modules/ssl_proxy/process_manager.go` | 启动/重载后加密，失败回滚 |
| `backend-go/internal/modules/tcps_proxy/*` | 同上 |
| `create_package/bin/install.sh` | 生成主密钥、目录权限、调用一次性迁移工具 |
| `backend-go/internal/config/config.go` | `WBX_KEY_FILE`、`WBX_TPM_ENABLED`（不再提供 `WBX_ALLOW_LEGACY`） |
| `core-go/internal/whitebox/whitebox.go` | 删除或对齐旧 `--pass` 接口，避免误用 |
| 新增 `core/src/tool/src/wbx_migrate.c`（一次性工具） | WBX1 → WBX2 迁移；仅升级窗口使用，升级后删除 |

### 6.8 验收标准

- [ ] 两台机器上的同一条密文不能互相解密。
- [ ] 删除/替换 `wbx.key` 后解密失败并给出明确错误。
- [ ] 拷贝 `wbx.key` 到另一台机器后解密失败（机器绑定）。
- [ ] `--rekey` 后旧 key 可删除，文件仍可解密。
- [ ] SSL/TCPS conf 目录中不存在明文私钥。
- [ ] 服务异常退出后临时明文文件被清理。
- [ ] 迁移工具执行后，常驻二进制与源码中不存在 `WB_MASTER` 或 WBX1 读取逻辑。
- [ ] 运行版本只接受 WBX2；遇到 WBX1 文件时给出明确“需先迁移”错误。
- [ ] 迁移工具重复执行幂等（已迁移文件跳过）。

---

## 7. 横向改造

### 7.1 配置项新增

```env
# 日志
LOG_FILE=/opt/plats_tool/logs/backend/app.log
LOG_MAX_SIZE_MB=100
LOG_KEEP_DAYS=14
LOG_LEVEL_MODULES=ssl_proxy:debug,media:info
SYSTEM_LOG_RETENTION_DAYS=30

# 权限
PERM_STRICT=true
PERM_CACHE_TTL=30s

# License
LICENSE_PUBLIC_KEY_FILE=/opt/plats_tool/configs/license_pub.pem
LICENSE_KEY_ID=lic-2026-01
LICENSE_FILE=/opt/plats_tool/configs/license.lic
LICENSE_CACHE_TTL=45s
LICENSE_GRACE_DAYS=7
LICENSE_SERVER_ENABLED=false

# 白盒
WBX_KEY_FILE=/etc/platform/keys/wbx.key
WBX_TPM_ENABLED=false
```

### 7.2 数据库迁移清单

| 迁移 | 内容 |
|---|---|
| `00012_rbac_normalize.sql` | 权限码 list→view、补齐菜单、唯一索引、清理 route_perm、超管/锁定字段 |
| `00013_system_log.sql` | `platform_system_log`、索引、保留任务元数据 |
| `00014_license_v2.sql` | 产品端 License 新字段、历史表 |
| `00015_license_server.sql` | License 服务端全部表（独立库执行） |
| `00016_log_source.sql` | 可选：动态日志源/实例元数据 |

所有迁移必须：

- 可重复执行（幂等）；
- 先备份/可回滚；
- 在 SQLite 与 PostgreSQL 上都验证；
- 附数据修复报告（改了多少行、跳过了什么）。

### 7.3 错误码

新增并统一：

| 场景 | HTTP | code |
|---|---|---|
| 权限不足 | 403 | 20051（现有） |
| 模块未授权 | 403 | 50007 |
| License 过期 | 403 | 50003 |
| 用户数超限 | 400 | 50008 |
| 服务数超限（`service_quotas` / `max_services`） | 400 | 50009 |
| 机器码不匹配 | 400 | 50006 |
| 日志文件不存在 | 404 | 50020 |
| 日志路径非法 | 400 | 50021 |
| 白盒密钥缺失 | 500 | 50030 |
| 白盒机器不匹配 | 403 | 50031 |

### 7.4 测试

- 单元测试：
  - `rbac` 权限计算/展开/超管；
  - 种子一致性（菜单 vs 路由 vs 处理器）；
  - 日志读取（tail/过滤/路径穿越/轮转）；
  - License 签名/验签/机器码/时钟；
  - 白盒格式/轮换/迁移。
- 集成测试：
  - 角色权限矩阵；
  - License 各状态；
  - 日志 API；
  - 迁移脚本从 v1 数据升级。
- E2E：
  - 管理员创建角色 → 用户登录 → 看到正确菜单/按钮；
  - 导入/激活 License → 模块解锁；
  - SSL 代理启动 → 查看 access/error；
  - 证书签发失败 → 日志中心定位。
- 安全测试：
  - 越权访问每个受保护路由；
  - 伪造/篡改 License；
  - 复制白盒密钥/密文；
  - 日志路径穿越/符号链接。
- CI 门禁：
  - `go test ./...`、`go vet`、前端 `pnpm build`；
  - `scripts/check_permissions.sh`：扫描 `RequirePermission("...")` 与菜单/路由种子，缺一失败；
  - `scripts/check_i18n_status.sh`：状态枚举扫描。

---

## 8. 迭代计划

### Phase 0（P0，1–2 周）：止血 + 可回归

| 任务 | 内容 | 交付 |
|---|---|---|
| A-01 | 权限码统一、fail-closed、补齐菜单/路由/处理器 | 普通角色可用；鉴权矩阵测试 |
| A-02 | 超管显式标记、前端权限状态修复 | 降权可控 |
| A-07 | License 配额/模块校验接入 | 过期/超限真正阻断 |
| B-01/B-02 | 日志文件、轮转、脱敏、系统日志表 | 可落盘、可查询 |
| B-04 | 审计字段增强、登录事件入库 | 可审计 |
| D-01~D-03 | WBX2 + keygen + SSL/TCPS 私钥加密 | 无明文私钥、无固定密钥 |
| E-01 | 种子 upsert + 数据修复迁移 | 历史库能升级 |

### Phase 1（P1，2–3 周）：功能完整

| 任务 | 内容 |
|---|---|
| B-03/B-05~B-08 | loghub、SSL/TCPS 日志 API、轮转 |
| B-09 | 日志中心前端 |
| C-01~C-04 | License v2（SM2-SM3）签名、机器码、服务数量/有效期校验、客户端 SDK、导入/激活/状态 |
| A-03~A-06 | 用户/角色/菜单/权限页补齐 |
| D-04 | 白盒轮换/迁移工具（一次性）、TPM 可选 |

### Phase 2（P1/P2，2–3 周）：License 服务端与增强

| 任务 | 内容 |
|---|---|
| C-05~C-08 | License Server、申请/审批/签发/续期/吊销/换绑/服务数量调整、前端 |
| B-10 | 证书/音视频日志源、ZLM/ffmpeg 解析 |
| A-08 | 登录限流/锁定/会话管理 |
| E-02 | 全链路 E2E、安全测试、打包升级 |

> 人员假设：后端 2 人、前端 1 人、测试 1 人、运维/交付 0.5 人。若只有 1 名后端，建议先做 A + E + D，再做 B，最后 C。

---

## 9. 风险与待决策

| 风险/决策 | 说明 | 建议 |
|---|---|---|
| 历史库权限脏数据 | 种子不更新已有行 | 必须写数据修复迁移 + 差异报告；不要只改代码 |
| 路由表残留 | 旧 code 仍“或”放行 | 引入 `seed_version`，启动清理 stale 行 |
| 鉴权方案切换 | 直接移除 `DynamicPermission`，漏写 `RequirePermission` 会导致启动失败或接口不可用 | 路由注册统一封装 + 启动自检 + 鉴权矩阵测试；上线前逐路由核对白名单 |
| License 算法 | 已决定固定 `SM2-SM3` + 项目自带国密库，不做跨平台抽象 | 公钥内置产品端；私钥仅服务端；`key_id` 支持轮换 |
| 签发端部署 | 已决定内部独立部署，私钥只在服务端，无需考虑进入产品机 | 独立进程 + 独立 DB；服务端仅内网访问；私钥文件 `0400` 或 KMS/HSM |
| 服务数量授权 | 各模块“实例”口径需统一（SSL/TCPS/媒体/直播） | 在 `service_quotas` 中按模块定义；创建前统一调用 `CheckServiceQuota` |
| 白盒密钥存储 | 文件 vs TPM | 默认文件 0400 + 机器绑定；高安全客户启用 TPM |
| 白盒迁移不可逆 | 已决定不保留 WBX1；旧 master 删除后旧文件无法解 | 升级前全量备份；一次性迁移工具 + 全量校验；失败从备份恢复并重试，不回退 WBX1 |
| 日志量 | access 日志很大 | 只存文件，不入 DB；按大小/天数轮转 |
| SQLite 写放大 | 系统日志入库与业务写冲突 | 异步批量 + 限流 + 只存 WARN+；生产建议 PostgreSQL |
| License 时钟回拨 | 用户改系统时间 | 记录 last_seen，检测回拨，宽限+审计 |
| 前端破坏性变更 | 权限状态不再读 localStorage | 提供一次迁移：启动强制 `/auth/me`，失败则登出 |

---

## 附录 A：权限码全量规范（目标态）

```
# auth
auth:user:view / create / edit / delete
auth:role:view / create / edit / delete
auth:permission:view
auth:menu:view / create / update / delete
auth:route_perm:view / create / update / delete

# module_manager
module_manager:module:view / create / edit / delete

# audit_log
audit_log:log:view / export

# system
system:log:view / export

# license
license:license:view / create / renew / revoke

# crypto_console
crypto_console:ca:view / create / import / export / delete
crypto_console:cert:view / sign / import / export / delete
crypto_console:csr:view / create / delete
crypto_console:crl:view / create
crypto_console:key:view / manage
crypto_console:task:view / cancel
crypto_console:audit:view

# ssl_proxy
ssl_proxy:proxy:view / create / update / delete / start / stop / config / logs
ssl_proxy:tcps:view / create / update / delete / start / stop / config / logs

# media
media:media:view / upload / download / delete
media:live:play / push / stop

# upgrade
upgrade:package:view / run / rollback
```

规则：

- `*:view` 只授予页面/列表/详情；
- 写操作单独授权；
- 导出/下载单独授权；
- 启停/重启单独授权；
- 日志查看单独授权；
- 不允许 `list`、`read`、`query` 等别名。

## 附录 B：代码改动清单（按文件）

### 权限/系统管理

- `backend-go/internal/middleware/auth.go`
- `backend-go/internal/middleware/dynamic_permission.go`
- `backend-go/internal/rbac/permission.go`
- `backend-go/internal/modules/auth/{user,role,permission}_service.go`
- `backend-go/internal/modules/auth/{user,role,permission}_handler.go`
- `backend-go/internal/modules/menu/{service,seed,handler}.go`
- `backend-go/internal/modules/route_perm/seed.go`
- `backend-go/internal/modules/auth/seed.go`
- `backend-go/internal/models/{auth,menu,route_permission}.go`
- `frontend/src/store/user.ts`
- `frontend/src/directives/permission.ts`
- `frontend/src/router/index.ts`
- `frontend/src/views/system/{user,role,permission,menu}/**`

### 日志中心

- `backend-go/internal/logger/logger.go`
- `backend-go/internal/loghub/*`（新增）
- `backend-go/internal/models/system_log.go`（新增）
- `backend-go/internal/modules/audit_log/{middleware,service,handler,schemas}.go`
- `backend-go/internal/modules/ssl_proxy/{handler,nginx_generator}.go`
- `core/src/tengine-3.1.0/conf/template/{nshttp,nchttp,tcps_*}.conf.tmpl`
- `backend-go/internal/modules/tcps_proxy/handler.go`
- `backend-go/internal/modules/crypto/{adapter,service}.go`
- `backend-go/internal/modules/media/service.go`
- `backend-go/internal/modules/live/engine.go`
- `backend-go/cmd/server/main.go`
- `frontend/src/views/logs/**`（重构）
- `frontend/src/api/audit-log.ts`、新增 `api/log.ts`

### License

- `backend-go/internal/modules/license/*`
- `backend-go/pkg/licenseclient/*`（新增：业务接入 SDK）
- `backend-go/internal/modules/license_server/*`（新增）
- `backend-go/cmd/license-server/main.go`（新增）
- `backend-go/internal/config/config.go`
- `backend-go/internal/models/license.go`
- `backend-go/migrations/00014_license_v2.sql`
- `backend-go/migrations/00015_license_server.sql`
- `frontend/src/views/license/**`
- `frontend/src/api/license.ts`

### 白盒

- `core/src/tool/src/whitebox_sm4.c`
- `core/src/tool/src/wbx_migrate.c`（新增：一次性迁移工具，升级后删除）
- `backend-go/internal/modules/crypto/whitebox_client.go`
- `backend-go/internal/modules/ssl_proxy/{cert_resolver,process_manager}.go`
- `backend-go/internal/modules/tcps_proxy/{cert_resolver,process_manager}.go`
- `backend-go/internal/config/config.go`
- `create_package/bin/install.sh`
- `core-go/internal/whitebox/whitebox.go`

---

## 变更记录

| 版本 | 日期 | 修改人 | 说明 |
|---|---|---|---|
| v1.1 | 2026-11-27 | — | 按评审决策更新：移除 `DynamicPermission`；License 固定 SM2-SM3 + 内部服务端 + 服务数量授权 + 客户端 SDK；白盒取消 WBX1 兼容，改为一次性迁移 |
| v1.0 | 2026-11-27 | — | 首版：基于当前代码的根因诊断与 4 条主线方案 |