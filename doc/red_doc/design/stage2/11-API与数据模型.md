# 11 API 与数据模型

> 目标：用加法式、可回滚、双后端一致的表与接口支撑 stage2 能力；不破坏 stage1/stage2 的执行与安全语义。
> 基础表/迁移策略见 stage1 `10`；本文只列 stage2 新增/变更。

---

## 1. 原则

| # | 原则 | 做法 |
| --- | --- | --- |
| D1 | 加法优先 | 新表/新字段可空/有默认；不重命名/删除旧字段 |
| D2 | 手工与自动分容器 | `pentest_run` 不变；新增 `operator_session` |
| D3 | 请求即证据 | 所有请求落 `http_exchange`；大 body 走 artifact |
| D4 | 凭据不落明文 | 复用 secretbox；只存 hint/哈希 |
| D5 | 双后端一致 | 标准 SQL/TEXT/UTC；不用方言函数 |
| D6 | 可回滚 | 功能开关；旧接口保留；新表不删 |
| D7 | 可审计 | 审批/请求/锁定/导出全链路 |
| D8 | 可清理 | exchange/截图/导入文件有保留策略 |

---

## 2. 新增表

### 2.1 `pentest_auth_surface`

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `id` | varchar(64) | PK |
| `project_id` | varchar(64) | idx |
| `asset_id` | varchar(64) | idx |
| `kind` | varchar(20) | login/register/reset/sso/ukey/init/logout |
| `url` | varchar(2048) | 页面/入口 |
| `method` | varchar(12) | |
| `api_url` | varchar(2048) | 登录接口 |
| `fields_json` | text | 字段/类型/加密 |
| `crypto_json` | text | 类型/库/前置/证据 |
| `captcha_json` | text | |
| `sso_json/ukey_json` | text | |
| `lock_hint` | varchar(500) | |
| `confidence` | varchar(16) | high/medium/low |
| `source` | varchar(20) | js/har/openapi/manual |
| `status` | varchar(20) | discovered/confirmed/tested/blocked |
| `evidence_json` | text | 文件/请求/截图 |
| `first_seen/last_seen` | timestamp | |

唯一：`(project_id, kind, url_hash, method)`；`url_hash` 为规范化 URL 的 SHA256。

### 2.2 `pentest_api_spec`

| 字段 | 说明 |
| --- | --- |
| `id/project_id` | |
| `method/path/url/url_hash` | |
| `endpoint_id` | 可空，关联扫描端点 |
| `source_json` | 多来源 |
| `params_json` | 参数/位置/类型/示例（脱敏） |
| `auth_required` | unknown/yes/no |
| `observed_json` | 各角色状态/长度/时间 |
| `risk_tags_json` | idor/sensitive/upload/... |
| `confidence/status` | |
| `first_seen/last_seen` | |

唯一：`(project_id, method, url_hash)`。

### 2.3 `pentest_auth_session`

| 字段 | 说明 |
| --- | --- |
| `id/project_id/auth_profile_id` | |
| `role_key/type/status` | |
| `secret_enc/secret_hint` | |
| `issued_at/expires_at/last_used_at` | |
| `lock_state` | unknown/ok/locked/cooldown |
| `source` | login/manual/recorded/mitm |
| `egress_profile_id` | |
| `meta_json` | 刷新次数/失败分类（脱敏） |

### 2.4 `pentest_lock_policy` / `pentest_lock_state`

`lock_policy`：项目/目标/账号的阈值、冷却、来源、确认人、证据。
`lock_state`：当前状态、冷却截止、最近尝试、更新人。
可合并为一张表，按 `scope` 区分；推荐两张，避免策略与状态混写。

### 2.5 `pentest_login_attempt`

| 字段 | 说明 |
| --- | --- |
| `id/project_id/auth_profile_id/session_id` | |
| `target/account_mask` | |
| `result` | success/invalid/locked/captcha/network |
| `status_code/latency_ms` | |
| `exchange_id` | 证据 |
| `created_by/created_at` | |

不存密码/Token。

### 2.6 `pentest_operator_session`

字段见 `04` §9.1；索引：`(project_id,status)`、`(operator,created_at)`。

### 2.7 `pentest_http_exchange`

字段见 `04` §3.1；索引：

```sql
(project_id, created_at)
(operator_session_id, created_at)
(run_id, created_at)
(url_hash, created_at)
(auth_session_id, created_at)
```

保留：默认 180 天；可按项目配置；大 body/截图 artifact 单独保留策略。

### 2.8 `pentest_intruder_job` / `pentest_intruder_result`

字段见 `04` §9.3/9.4；result 的 payload 只存哈希/掩码。

### 2.9 `pentest_test_module` / `pentest_test_run` / `pentest_test_case`

| 表 | 关键字段 |
| --- | --- |
| module | key/name/version/category/wstg/ptes/risk/read_only/destructive/requires_approval/schema/enabled |
| run | project/session/target/module/status/result/evidence/approval/stop_reason |
| case | project/wstg/title/status/assignee/finding/evidence |

### 2.10 `pentest_replay_bundle`

字段见 `08` §7.2；`content_hash` 唯一索引，`artifact_id` 指向 ZIP。

### 2.11 `pentest_poc` / `pentest_poc_run`

字段见 `07` §6.3/6.4；模板内容存 text，执行结果走 `test_run`。

### 2.12 `pentest_callback`

OOB 回连（P1）：

| 字段 | 说明 |
| --- | --- |
| `id/project_id/token` | 唯一 token |
| `kind` | dns/http |
| `target/test_run_id` | |
| `source_ip/user_agent/path/query` | |
| `created_at` | |

用于命令注入/SSRF/XXE 只读证明；token 一次性/有效期。

---

## 3. 字段扩展

### 3.1 `pentest_scan_auth`

新增：`flow_json`、`crypto_json`、`success_json`、`failure_json`、`captcha_json`、`lock_policy_json`、`source`、`last_test_status`、`last_test_error`。
`login_config_json` 保留兼容。

### 3.2 `pentest_finding`

新增：`origin_ref_id`（若未有）、`is_manual`、`cvss_vector`、`impact`、`references_json`、`created_by`、`severity_source`。
现有 `origin/origin_kind` 继续使用。

### 3.3 `pentest_finding_evidence`

新增：`kind`、`exchange_id`、`caption`、`redacted`、`created_by`。

### 3.4 `pentest_approval`

扩展 `kind`：credential_attack/destructive/upload/oob/poc/bulk；增加 `scope_json`、`max_requests`、`expires_at`、`approved_by_json`、`status`。
旧 Fuzz 审批继续兼容。

### 3.5 `pentest_endpoint`

新增：`auth_required`、`api_spec_id`、`risk_tags_json`（可选）；不改变现有唯一键。

---

## 4. 接口清单

### 4.1 认证面/API

```http
POST /api/v1/pentest/projects/:id/auth-surface/scan
GET  /api/v1/pentest/projects/:id/auth-surface
GET  /api/v1/pentest/auth-surface/:id
POST /api/v1/pentest/auth-surface/:id/confirm
POST /api/v1/pentest/projects/:id/api-import
GET  /api/v1/pentest/projects/:id/api-inventory
GET  /api/v1/pentest/api-inventory/:id
POST /api/v1/pentest/api-inventory/:id/role-matrix
```

### 4.2 登录/会话/锁定

```http
POST /api/v1/pentest/projects/:id/auth-profiles
PUT  /api/v1/pentest/auth-profiles/:id
POST /api/v1/pentest/auth-profiles/:id/test
POST /api/v1/pentest/auth-profiles/:id/login
POST /api/v1/pentest/auth-profiles/:id/logout
GET  /api/v1/pentest/auth-profiles/:id/sessions
POST /api/v1/pentest/auth-sessions/:id/refresh
POST /api/v1/pentest/auth-sessions/:id/disable
GET  /api/v1/pentest/projects/:id/lock-state
POST /api/v1/pentest/lock-state/:id/mark-ok
```

### 4.3 操作会话/请求工作台

```http
POST /api/v1/pentest/projects/:id/operator-sessions
GET  /api/v1/pentest/operator-sessions/:id
POST /api/v1/pentest/operator-sessions/:id/close
GET  /api/v1/pentest/exchanges
GET  /api/v1/pentest/exchanges/:id
POST /api/v1/pentest/exchanges/:id/replay
GET  /api/v1/pentest/exchanges/:id/curl
POST /api/v1/pentest/repeater/send
POST /api/v1/pentest/intruder/jobs
GET  /api/v1/pentest/intruder/jobs/:id
POST /api/v1/pentest/intruder/jobs/:id/stop
GET  /api/v1/pentest/intruder/jobs/:id/results
```

### 4.4 手工发现

```http
POST /api/v1/pentest/projects/:id/findings/manual
PUT  /api/v1/pentest/findings/:id/manual
POST /api/v1/pentest/findings/:id/evidence
POST /api/v1/pentest/findings/import
GET  /api/v1/pentest/findings/:id/evidence-chain
```

### 4.5 测试能力/POC

```http
GET  /api/v1/pentest/test-modules
POST /api/v1/pentest/test-modules/:key/run
GET  /api/v1/pentest/test-runs/:id
POST /api/v1/pentest/test-runs/:id/stop
GET  /api/v1/pentest/pocs
POST /api/v1/pentest/pocs
POST /api/v1/pentest/pocs/:id/validate
POST /api/v1/pentest/pocs/:id/approve
POST /api/v1/pentest/pocs/:id/run
```

### 4.6 复测/复盘

```http
POST /api/v1/pentest/retest-jobs
GET  /api/v1/pentest/retest-jobs/:id
POST /api/v1/pentest/retest-jobs/:id/confirm
GET  /api/v1/pentest/retest-jobs/:id/diff
POST /api/v1/pentest/replay-bundles
GET  /api/v1/pentest/replay-bundles/:id
GET  /api/v1/pentest/replay-bundles/:id/download
POST /api/v1/pentest/replay-bundles/import
POST /api/v1/pentest/replay-bundles/:id/replay
```

### 4.7 审批

```http
POST /api/v1/pentest/approvals
GET  /api/v1/pentest/approvals/:id
POST /api/v1/pentest/approvals/:id/approve
POST /api/v1/pentest/approvals/:id/reject
```

---

## 5. 统一错误

```json
{
  "code": 40901,
  "message": "请求被拒绝：目标不在授权范围",
  "data": {
    "schema": "pentest.error.v1",
    "error_code": "scope.out_of_scope",
    "detail": "8.8.8.8 不在最新快照 include 中",
    "remediation": {"label": "查看范围", "href": "..."},
    "trace_id": "req_..."
  }
}
```

新增错误码：

```text
scope.out_of_scope
egress.not_authorized
approval.required / approval.expired
lock.locked / lock.cooldown / lock.admin_protected
destructive.blocked
intruder.budget_exceeded
exchange.not_replayable
auth.session_expired
browser.sandbox_error
poc.invalid / poc.destructive_blocked
```

---

## 6. 兼容矩阵

| 旧行为 | 新行为 | 策略 |
| --- | --- | --- |
| 手工 Cookie 凭证 | 登录宏/会话 | 旧字段 `auth_type/secret` 继续可用 |
| 扫描 Run | 操作会话 | 新表；旧 run 不受影响 |
| 发现列表 | 手工发现 | 复用 finding；`origin=manual` |
| 自动报告 | Engagement 扩展 | 旧报告字段保留；新章节可选 |
| Fuzz 审批 | 统一审批 | 旧 `pentest_approval` kind 保留 |
| 导出 JSONL/SQLite | 复盘包 | 新导出；旧格式不破坏 |
| `/access/auths` | `/auth-profiles` | 旧路由适配 |

---

## 7. 迁移与回填

```text
M1 建新表（auth_surface/api_spec/auth_session/lock/operator/exchange/intruder/test/replay/poc/callback）
M2 加字段（scan_auth/finding/evidence/approval/endpoint）
M3 回填：现有手工 Cookie → auth_profile（source=manual）
M4 回填：现有 finding → is_manual=false；origin_kind 映射
M5 回填：现有报告 → kind=run/engagement（按 source_run）
M6 新读路径灰度；旧路径保留
```

回填规则：

- 手工 Cookie 不猜测登录流程，只建 `cookie` profile；
- 旧 finding 无 exchange：证据链显示“历史扫描证据”；
- 旧报告无 manifest：标 `legacy`，不支持 diff；
- 所有回填幂等、可重跑；失败不阻断启动。

---

## 8. 性能与保留

| 数据 | 策略 |
| --- | --- |
| http_exchange | 分区/归档；默认 180 天；大 body artifact |
| 截图/附件 | 对象存储/文件；DB 只存引用 |
| 请求历史 | 按项目/时间分页；cursor |
| API 清单 | 按项目聚合；去重索引 |
| 角色矩阵 | 按 API/角色唯一；批量写 |
| 复盘包 | ZIP artifact；哈希索引 |
| 审计 | 长期保留；只追加 |

索引：

```sql
pentest_http_exchange(project_id, created_at)
pentest_http_exchange(operator_session_id, created_at)
pentest_api_spec(project_id, method, url_hash) unique
pentest_auth_surface(project_id, kind, url_hash, method) unique
pentest_role_matrix(project_id, api_id, role_key) 
```

---

## 9. 验收

- [ ] 新表/字段在 SQLite/PostgreSQL 幂等迁移；
- [ ] 手工 Cookie 旧数据仍可用；
- [ ] 旧报告/导出不破坏；
- [ ] exchange 大 body 不塞 DB；
- [ ] 所有新接口有权限/范围/审批；
- [ ] 错误含 code/remediation/trace；
- [ ] 审计/脱敏/保留策略生效；
- [ ] 回滚开关可关闭新读路径。
