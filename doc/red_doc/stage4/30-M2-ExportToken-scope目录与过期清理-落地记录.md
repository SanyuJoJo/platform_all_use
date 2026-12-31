# 30 M2 Export Token Scope 目录与过期清理

> 定位：把“创建 Token 时该选哪些 scope”变成可解释的目录，并给过期/长期未用的 Token 一个可控的清理入口。
> 状态：2026-12-11 已实现；后端测试、前端类型检查与构建通过。

---

## 1. 交付

| 能力 | 状态 | 说明 |
| --- | --- | --- |
| Scope 目录 | ✅ | `GET /export-tokens/scopes`，8 个 scope 的含义/工具/只读属性 |
| 创建校验 | ✅ | 未知 scope、通配 `*` 直接 400 |
| 健康概览 | ✅ | `GET /export-tokens/summary` |
| 过期/临期 | ✅ | `expired` / `expiring_soon`（7 天） |
| 长期未用 | ✅ | `stale`（90 天）/ `never_used` |
| Relay 管控 | ✅ | `relay_tokens` 单列，设备接入重点提示 |
| 未知 scope | ✅ | `unknown_scopes` 计数，识别历史遗留 |
| 按 scope 用量 | ✅ | `by_scope`：每个 scope 被多少 Token 使用 |
| 清理试算/执行 | ✅ | `POST /export-tokens/cleanup`，`dry_run` + `expired`/`stale` |
| 前端目录页签 | ✅ | Scope 说明表 + 用量列 |
| 前端健康卡/清理弹窗 | ✅ | 4 张指标卡 + 原因勾选 + 清理目标表 |

---

## 2. 接口

### 2.1 Scope 目录

```text
GET /pentest/export-tokens/scopes
→ {"schema":"pentest.export.scopes.v1","total":8,"items":[
  {"key":"read:findings","label":"读取发现","category":"read","read_only":true,
   "description":"允许读取发现元数据（标题/严重度/状态/位置）；不含证据正文与请求响应。",
   "tools":["pentest_list_findings","pentest_get_finding"]},
  {"key":"relay_agent","label":"Relay Agent 接入","category":"agent","read_only":false,
   "description":"允许 Relay Agent 使用该 Token 拉取/回传任务；属于设备接入用途，不应发给第三方。",
   "tools":[]}
]}
```

目录与 `hasScope` 调用点一一对应：

| scope | 只读 | 覆盖工具 |
| --- | --- | --- |
| `read:assets` | ✅ | list_projects / list_assets |
| `read:findings` | ✅ | list_findings / get_finding |
| `read:runs` | ✅ | list_projects / list_runs / get_run |
| `read:network` | ✅ | list_network_paths |
| `read:relay` | ✅ | list_relay_tasks / list_relay_tunnels |
| `read:traffic` | ✅ | grpc_stats / list_mitm_sessions / list_mitm_secrets |
| `propose:plan` | ❌ | propose_scan_plan（只提议不执行） |
| `relay_agent` | ❌ | 无 MCP 工具（设备接入） |

目录只是说明与统计，**不参与鉴权**；鉴权仍以 `hasScope` 为准。

### 2.2 创建校验

`CreateExportToken` 新增 `validateExportScopes`：

- 空 scopes → 使用默认集合（行为向后兼容）；
- 未知 scope → 400，错误信息列出可用集合；
- `*` → 明确拒绝，避免“一键全权限”；
- 老 Token 不受影响，只是新创建时收紧。

### 2.3 健康概览

```text
GET /pentest/export-tokens/summary?project_id=prj_x
→ {"schema":"pentest.export.token.summary.v1","summary":{
  "total":7,"active":6,"revoked":1,
  "expired":1,"expiring_soon":1,"never_used":3,"stale":1,
  "relay_tokens":1,"unknown_scopes":1,
  "by_scope":[{"key":"read:findings","label":"读取发现","tokens":4}],
  "cleanup_targets":[
    {"id":"etk_1","name":"expired-active","reason":"expired","status":"active","expires_at":"..."},
    {"id":"etk_4","name":"stale","reason":"stale","status":"active","last_used_at":"..."}]}}
```

口径：

- `expired`：`status=active` 且 `expires_at < now`（实际已不可用，但仍占“启用中”名额）；
- `expiring_soon`：`active` 且 7 天内到期；
- `never_used`：`active` 且从未使用（与 `stale` 互斥）；
- `stale`：`active` 且最近使用在 90 天前；
- `revoked` 的 Token 不参与 `expired`/`stale` 统计，避免重复清理；
- `by_scope` 输出目录全集（含 0 个 Token 的 scope），用量按**所有状态**的 Token 计；
- `cleanup_targets` = `expired` + `stale`，`expired` 在前，最多 50 条；
- 只返回元数据，不含 hash 与明文。

### 2.4 清理

```text
POST /pentest/export-tokens/cleanup
{"project_id":"prj_x","dry_run":true,"reasons":["expired","stale"]}
→ {"schema":"pentest.export.token.cleanup.v1",
   "result":{"dry_run":true,"reasons":["expired","stale"],
             "matched":2,"revoked":0,"ids":["etk_1","etk_4"]}}
```

规则：

- `reasons` 仅支持 `expired` / `stale`，空默认 `expired`；非法值 400；
- 只处理 `status=active`，已吊销不重复处理，天然幂等；
- `dry_run=true` 只返回将吊销的 ID，不写库；
- 实际执行在事务内把状态改为 `revoked`，返回真实 `revoked` 行数；
- 写审计 `export.token.cleanup`（原因/匹配数/吊销数）；
- 只吊销 Token，不删项目数据、不删历史产物。

---

## 3. 前端

`views/pentest/export/index.vue`：

- “Export Token”页签顶部新增 4 张指标卡：启用中、已过期、长期未用、Relay/未知 scope；
- 新增“清理过期/长期未用”按钮（无清理目标时禁用）：
  - 弹窗勾选 `已过期` / `90 天未使用`，实时过滤清理目标表；
  - 只列名称、原因、过期时间、最近使用，不展示 hash；
  - 确认后刷新列表与概览；
- 新增“Scope 说明”页签：
  - 表格列：Scope（key + 名称）、类型（只读/写入/设备接入）、使用中 Token 数、说明、可用 MCP 工具；
  - 使用量来自 `summary.by_scope`，切换项目后自动更新；
- Token 表的 scope 列改用等宽字体，便于核对。

---

## 4. 与安全边界

- 三条新路由沿用 `pentest:export:token`，不新增权限码；
- scope 目录是只读常量，不写库、不参与鉴权；
- 清理只改 `status`，**不删除** Token 行、不删项目数据、不删 artifact；
- 不读取/返回任何 Token 明文或 hash；
- `/export-tokens/scopes` 加入 `projectScopeOptional` 白名单（无 project_id 语义），
  其余两条按 `project_id` 走项目守卫；enforce 下同样受项目角色约束；
- 不改变 stage2 的 run/范围/证据/AI 边界。

---

## 5. 验证

```text
cd backend-go
go test ./internal/pentest/ ./internal/migrate/ ./internal/modules/menu/ ./internal/modules/route_perm/ ./internal/modules/auth/ -count=1
# ok  internal/pentest        8.359s
# ok  internal/migrate        4.339s
# ok  internal/modules/menu   7.094s
# ok  internal/modules/route_perm 36.612s
# ok  internal/modules/auth   9.332s

cd frontend
npx vue-tsc --noEmit   # 通过（无输出）
npx vite build         # ✓ built in 46.18s
```

新增 `export_scope_test.go`：

- `TestExportTokenSummaryCounts`：7 个 Token（6 启用 / 1 吊销），
  `expired=1`、`expiring_soon=1`、`never_used=3`、`stale=1`、`relay_tokens=1`、`unknown_scopes=1`；
  清理目标 2 条且 `expired` 在前；`by_scope` 覆盖目录全集。
- `TestExportTokenSummaryUnknownScopeAndRelay`：吊销 relay Token 后 `relay_tokens=0`，
  未知 scope 的 active Token 仍计 1。
- `TestCleanupExportTokensDryRunAndCommit`：默认只清 `expired`，试算不写库；
  `expired+stale` 实际吊销 2 个；再次执行匹配 0（幂等）。
- `TestCleanupExportTokensRejectsUnknownReason`：非法原因 400。
- `TestExportScopeCatalogAndValidation`：目录覆盖全部 `hasScope` key、必填说明；
  空 scopes 放行、未知 scope 与 `*` 拒绝。
- `TestCreateExportTokenValidatesScopes`：服务层创建拒绝未知 scope 与通配，
  合法 scope 正常创建。

> 测试中修掉一个真实 bug：`CleanupExportTokens` 默认 reason 只写进 `reasons`
> 没写进匹配用的 `seen`，导致“默认清理”匹配 0 条。

---

## 6. 未完成

- 未做“到期前 N 天自动通知”（可接入 `automation`）；
- 未提供清理历史列表，只留审计日志；
- 未按 scope 组合做风险分级（如 `read:traffic` + `relay_agent` 同时存在时告警）；
- 清理不支持“按创建人/名称正则”筛选；
- Scope 目录未与后端 `hasScope` 调用点自动对账，新增 scope 需手工同步（测试有覆盖）。

---

## 7. 回滚

- 三条路由为新增，撤掉 `RegisterExportScopes` 相关路由与 `route_perm` 种子即可；
- 创建校验收紧是行为变更：如需放开，删除 `validateExportScopes` 调用一行；
- 前端两个新页签/卡片/弹窗都是新增块，撤掉后 Token 列表恢复原样；
- 不改表结构、不加字段、无数据迁移；已吊销的 Token 恢复需人工改库或重建。
