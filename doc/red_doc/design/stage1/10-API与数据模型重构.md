# 10 API 与数据模型重构

> 目标：用**加法式、可回滚、双后端一致**的接口与表结构支撑前述设计；不破坏 stage2 的执行语义与旧客户端。
> 本文只列新增/变更项；未提到的表与接口保持原样。

---

## 1. 原则

| # | 原则 | 做法 |
| --- | --- | --- |
| A1 | 加法优先 | 新表/新字段可空/有默认值；不重命名、不删除旧字段 |
| A2 | 旧接口保留 | 至少两个版本；旧字段继续接受；新字段可选 |
| A3 | 双后端一致 | 只用 SQLite/PostgreSQL 都支持的 SQL；分页/搜索不用方言函数 |
| A4 | 迁移幂等 | `IF NOT EXISTS`、可重复执行、失败可重试 |
| A5 | 可回滚 | 功能开关；新路径失败回退旧路径；不丢历史数据 |
| A6 | 权限先于数据 | 新接口必须挂既有/新增权限码；项目级 guard 不绕过 |
| A7 | 契约有 schema | 响应带 `schema` 版本；导出带 `schema_version` |
| A8 | 敏感不落明文 | 凭证/证据沿用 secretbox/脱敏；新字段不引入明文 |

---

## 2. 新增表

### 2.1 `pentest_scope_target`

用途：保存当前项目归一化后的目标，供列表/快照/覆盖/报告使用；原始 `pentest_scope` 保留。

| 字段 | 类型 | 约束/索引 | 说明 |
| --- | --- | --- | --- |
| `id` | varchar(64) | PK | `tgt_...` |
| `project_id` | varchar(64) | idx, unique(project_id,target_key) | |
| `target_key` | varchar(512) | unique | `host:` / `url:` / `cidr:` |
| `kind` | varchar(16) | idx | host/url/cidr |
| `host` | varchar(255) | idx | 归一化 host |
| `scheme` | varchar(16) | | url 用 |
| `port` | int | | 0=默认 |
| `path` | varchar(1024) | | url 用 |
| `source_scope_ids` | text | | JSON 数组，追溯到原始条目 |
| `status` | varchar(20) | idx | active/removed |
| `first_seen/last_seen` | timestamp | | |
| `created_at/updated_at` | timestamp | | |

写入：`AddScopes`/`DeleteScope` 后重算；快照生成时全量复制到 `content_json`。
去重：同一 `target_key` 只一行；URL 前缀保留 path，host 范围与 URL 入口可共存。

### 2.2 `pentest_run_coverage`

见 `04` §3.1。补充索引：

```sql
CREATE UNIQUE INDEX IF NOT EXISTS uq_pentest_run_coverage
  ON pentest_run_coverage (run_id, target_key, stage);
CREATE INDEX IF NOT EXISTS idx_pentest_run_coverage_project
  ON pentest_run_coverage (project_id, updated_at);
```

### 2.3 `pentest_tls_cert`

用途：端口证书详情，避免把长字段塞进 `pentest_port`。

| 字段 | 说明 |
| --- | --- |
| `id` / `project_id` / `asset_id` / `port` | 关联 |
| `subject` / `issuer` | DN |
| `san_json` | SAN 列表 |
| `not_before` / `not_after` | 有效期 |
| `serial` / `fingerprint_sha256` | 指纹 |
| `hostname_match` | bool |
| `chain_json` | 证书链摘要 |
| `source` / `first_seen` / `last_seen` | |

唯一：`(asset_id, port, fingerprint_sha256)`。

### 2.4 `pentest_report_review`（可选，推荐）

用途：报告审批记录（也可复用审计，但审批需要独立可查）。

| 字段 | 说明 |
| --- | --- |
| `id` / `report_id` / `version` | |
| `action` | submit/approve/reject |
| `actor` / `note` | |
| `created_at` | |

---

## 3. 字段变更

### 3.1 `pentest_project`

| 新字段 | 类型 | 默认 | 用途 |
| --- | --- | --- | --- |
| `client_name` | varchar(200) | '' | 客户 |
| `engagement_start/end` | timestamp | null | 测试窗口 |
| `classification` | varchar(20) | 'internal' | 密级 |
| `authorization_artifact_id` | varchar(64) | '' | 授权书附件 |
| `sla_policy_json` | text | '{}' | SLA 覆盖 |
| `settings_json` | text | '{}' | 通知/报告默认值 |

### 3.2 `pentest_run`

| 新字段 | 类型 | 默认 | 用途 |
| --- | --- | --- | --- |
| `plan_key` | varchar(64) | '' | 方案 key |
| `plan_version` | int | 0 | 方案版本 |
| `summary_json` | text | '{}' | 列表摘要（见 `04`） |
| `coverage_state` | varchar(20) | '' | 冗余，便于筛选 |
| `coverage_score` | float | 0 | 冗余，便于排序 |
| `stop_reason` | varchar(64) | '' | 预算/取消/错误 |

### 3.3 `pentest_finding`

| 新字段 | 类型 | 默认 | 用途 |
| --- | --- | --- | --- |
| `origin_kind` | varchar(20) | 'scan' | scan/baseline/access/fuzz/manual |
| `origin_ref_id` | varchar(64) | '' | 原始结果 ID |
| `location_hash` | varchar(64) | '' | 去重辅助 |
| `sla_state` | varchar(20) | 'none' | none/on_track/due_soon/overdue/paused |
| `fix_due_at` | timestamp | null | 修复期限 |
| `accepted_until` | timestamp | null | 风险接受到期 |
| `reopened_count` | int | 0 | 复现次数 |
| `last_transition_at` | timestamp | null | 最近状态变更 |

唯一性：保留 `uq_pentest_finding_fingerprint(project_id,fingerprint)`；提升结果用 `origin_kind+origin_ref_id` 建普通索引，应用层防重。

状态迁移不新增表：沿用 `pentest_finding_event`（时间线）与 `pentest_verify_run`（人工判定记录）；`POST /findings/:id/transitions` 是语义化包装，写入同一事件流。

### 3.4 `pentest_report`

| 新字段 | 类型 | 默认 | 用途 |
| --- | --- | --- | --- |
| `kind` | varchar(20) | 'run' | run/engagement/baseline/retest/client_summary |
| `title` | varchar(300) | '' | 报告名称 |
| `audience` | varchar(20) | 'client' | client/internal |
| `classification` | varchar(20) | 'internal' | 密级 |
| `manifest_json` | text | '{}' | 报告清单 |
| `content_hash` | varchar(64) | '' | 防篡改/版本 |
| `template_version` | varchar(32) | '' | 模板版本 |
| `reviewer` | varchar(64) | '' | 审核人 |
| `approved_at` | timestamp | null | 批准时间 |
| `error` | text | '' | 生成失败原因 |

状态扩展：`generating` / `ready` / `needs_review` / `approved` / `failed`。

### 3.5 `pentest_scan_auth`

| 新字段 | 类型 | 默认 | 用途 |
| --- | --- | --- | --- |
| `profile_type` | varchar(20) | 'cookie' | cookie/bearer/header/form_login |
| `last_verify_status` | varchar(20) | '' | success/invalid/error |
| `last_verify_error` | text | '' | 脱敏错误 |
| `session_meta_json` | text | '{}' | TTL/最近登录时间（不含凭证） |

兼容：`auth_type` 保留，写入时同步 `profile_type`。

### 3.6 `pentest_port`

新增：`cert_id`（varchar(64)）、`final_url` 放资产而非端口。
资产 `pentest_asset` 新增：`final_url`、`redirect_chain_json`、`owner`、`tags_json`（若未有则补）。

---

## 4. 接口清单

### 4.1 方案与预检

| 方法 | 路径 | 权限 | 说明 |
| --- | --- | --- | --- |
| GET | `/pentest/scan-plans` | `pentest:scan:view` | 返回 ScanPlan 列表（含阶段/预算/预计/要求） |
| GET | `/pentest/scan-plans/:key` | 同上 | 单个方案 |
| POST | `/pentest/scan-plans/preview` | `pentest:scan:run` | 只读预检，返回摘要/阻塞/警告/队列 |
| POST | `/pentest/runs` | 同上 | 兼容旧请求；新增 `plan_key/overrides` |

`preview` 契约见 `03` §5。

### 4.2 范围与目标

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/pentest/projects/:id/targets` | 归一化目标（host/url/cidr）+ 原始条目映射 |
| POST | `/pentest/projects/:id/scopes:normalize` | 只读预览归一化结果（可选） |
| GET | `/pentest/projects/:id/snapshots/:snapshotId/diff` | 快照差异 |

### 4.3 执行与覆盖

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/pentest/runs/:id/summary` | `summary_json`，缺失惰性计算 |
| GET | `/pentest/runs/:id/coverage` | 覆盖账本 `pentest.run.coverage.v1` |
| GET | `/pentest/projects/:id/coverage` | 项目覆盖 |
| GET | `/pentest/runs/:id/coverage/export` | 导出 coverage.json |

### 4.4 结果与专项

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/pentest/results` | 统一结果读模型（可选 `kind`） |
| POST | `/pentest/baseline/checks/:id/promote` | 提升为发现 |
| POST | `/pentest/access/results/:id/promote` | 提升为发现 |
| POST | `/pentest/fuzz/results/:id/promote` | 提升为发现 |
| GET | `/pentest/fuzz/jobs?run_id=` | Job 与 Run 关联 |
| POST | `/pentest/fuzz/jobs` | 创建前校验参数 |

### 4.5 生命周期与复测

见 `08` §9；新增：

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| POST | `/pentest/findings/:id/transitions` | 状态机迁移（含理由/证据） |
| GET | `/pentest/findings/:id/transitions` | 迁移历史 |
| POST | `/pentest/retests/preview` | 复测范围/版本差异预检 |
| POST | `/pentest/reports/:id/submit-review` | 提交审核 |
| POST | `/pentest/reports/:id/approve` | 批准 |
| POST | `/pentest/reports/:id/reject` | 驳回 |

### 4.6 报告

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| POST | `/pentest/projects/:id/reports` | 生成 Engagement/基线/复测报告 |
| GET | `/pentest/reports/:id/manifest` | 下载 Manifest |
| GET | `/pentest/reports/:id/diff?against=` | 版本 diff |
| GET | `/pentest/reports/:id/package` | 交付包 ZIP |
| GET | `/pentest/reports/:id/download?format=html|pdf|json` | 兼容旧下载 |

### 4.7 认证配置

见 `06` §8。

### 4.8 导出

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/pentest/projects/:id/export/findings.jsonl` | 增加覆盖/来源字段 |
| GET | `/pentest/projects/:id/export/coverage.json` | 新增 |
| GET | `/pentest/reports/:id/package` | 交付包 |

---

## 5. 统一响应与错误

### 5.1 成功

沿用现有：

```json
{"code":0,"message":"success","data":{"schema":"pentest.run.coverage.v1", "...": "..."}}
```

### 5.2 错误

```json
{
  "code": 40901,
  "message": "无法开始扫描：缺少越权凭证",
  "data": {
    "schema": "pentest.error.v1",
    "error_code": "access.auth_missing",
    "detail": "已勾选越权，但项目没有 role_a 登录配置",
    "remediation": {"label": "去创建", "href": "/pentest/access?tab=auth"},
    "trace_id": "req_01H..."
  }
}
```

错误码段：

| 段 | 含义 |
| --- | --- |
| 400xx | 参数/状态非法 |
| 403xx | 权限/项目角色 |
| 404xx | 不存在 |
| 409xx | 冲突/前置条件不满足（范围/出口/凭证/拦截/预算） |
| 500xx | 内部错误（带 trace，不暴露堆栈） |

### 5.3 分页

- 列表默认 `limit=20/50`，`offset` 兼容；
- 高频列表（发现/执行）支持 `cursor`（复用 stage4）；
- 响应带 `next_cursor`/`total`；两种模式不混用。

---

## 6. 兼容矩阵

| 旧行为 | 新行为 | 兼容策略 |
| --- | --- | --- |
| `POST /runs {profile_key}` | 新增 `plan_key/overrides` | 两者都接受；`plan_key` 优先 |
| `GET /profiles` | `GET /scan-plans` | 旧接口保留，内部适配 |
| 报告 `template/format/version` | `kind/title/manifest` | 旧字段继续返回；新字段可选 |
| `GET /reports/:id/download?format=pdf` | 同一路径 + html/json/zip | 保持 pdf 行为 |
| 发现状态三态 | 新增 accepted/fixed/reopened/ignored | 旧值不变；未知值前端降级显示 |
| `auth_type` | `profile_type` | 双写；旧字段优先读 |
| 快照 `host_count` | 新增 `entry_count/web_entry_count` | 旧字段保留；新字段可选 |
| 导出 0 字节 | 204/空 items + message | 旧客户端仍可解析空体 |

---

## 7. 迁移与回填

### 7.1 顺序

```text
M1 建新表（scope_target / run_coverage / tls_cert / report_review）
M2 加新字段（project/run/finding/report/auth/asset）
M3 回填 scope_target（从现有 scope 计算；幂等）
M4 回填 run.summary/coverage（历史 run 惰性/批处理）
M5 回填 report manifest（历史报告标记 legacy）
M6 开新读路径（灰度）
M7 旧路径仅保留兼容
```

### 7.2 回填策略

- `scope_target`：每次读取项目范围时校验版本；缺失则计算并写入；批量脚本可选。
- `run.summary/coverage`：新 run 结束时写；历史 run 首次访问 `/summary` 时惰性计算（限流 + 缓存）；批量任务夜间执行。
- `manifest`：新报告生成时写；旧报告 `manifest_json='{}'`，阅读器显示“历史报告”；重生成时补。
- `finding.origin_kind`：旧 `origin` 映射（scan/retest/manual）；`origin_ref_id` 空。
- `report.kind`：旧报告默认 `run`。

### 7.3 幂等与回滚

- 所有 DDL `IF NOT EXISTS`；字段新增前检查 `information_schema`/`PRAGMA table_info`；
- 迁移失败不阻断启动：记录错误，功能开关关闭新路径；
- 回滚：关闭 `pentest.scope_target` / `pentest.coverage_ledger` / `pentest.report_v2` 开关，读旧字段；新表保留不删；
- 不执行 `DROP COLUMN`；不重命名旧列。

### 7.4 双后端注意

| 事项 | SQLite | PostgreSQL |
| --- | --- | --- |
| 自增 | 不用；统一字符串 ID | 同 |
| JSON | TEXT + 应用层序列化 | TEXT（不依赖 JSONB） |
| 时间 | `timestamp`/TEXT，UTC | `timestamptz`，UTC |
| 布尔 | 0/1 | boolean |
| 索引 | `IF NOT EXISTS` | `IF NOT EXISTS` |
| 大小写 | LIKE 默认不敏感（ASCII） | 用 `lower()` 或统一小写存储 |
| 并发写 | WAL + 短事务 | 正常事务 |
| 批量插入 | 分批 100~500 | 同 |

---

## 8. 索引与性能

| 查询 | 索引 |
| --- | --- |
| run 列表（项目+状态+时间） | `(project_id,status,created_at)` |
| run 覆盖 | `(run_id,target_key,stage)` 唯一 |
| 项目覆盖 | `(project_id,updated_at)` |
| 发现分面 | 现有 `(project_id,severity/status/category)` |
| 报告列表 | `(project_id,kind,created_at)` |
| 目标列表 | `(project_id,target_key)` 唯一 |
| 证书 | `(asset_id,port,fingerprint)` 唯一 |

约束：

- 不在请求路径做全表 `COUNT`；分面/总数走索引或缓存；
- 报告生成/历史回填走异步，不阻塞 UI；
- 覆盖账本按 run 批量写（每阶段结束一次），不做逐请求写。

---

## 9. 数据质量校验

迁移后执行（只读脚本）：

```text
1 每个 run 的 scope_snapshot_id 非空
2 每个 scope_target 的 project_id 存在
3 每个 coverage 行 run_id/项目一致
4 每个 finding 的 project_id/asset/endpoint 一致
5 报告 source_run_id 属于同项目
6 无明文 secret 字段（扫描 secret_enc/日志）
7 快照 host_count 与 scope_target 去重数一致（新快照）
```

发现不一致：记录报告，不自动修复；人工确认后重算。

---

## 10. 验收

- [ ] 新表/新字段迁移在 SQLite 与 PostgreSQL 上均幂等；
- [ ] 旧客户端用 `profile_key`/旧报告字段仍可用；
- [ ] `preview` 不产生副作用（不建 run/快照）；
- [ ] 覆盖/摘要/报告数据同源；
- [ ] 回填可重入，失败不阻断启动；
- [ ] 回滚开关可关闭新读路径；
- [ ] 所有新接口有权限码与项目级校验；
- [ ] 错误响应含 `error_code/remediation/trace_id`；
- [ ] 导出含 schema 版本与覆盖字段；
- [ ] 无明文凭证进入新表/日志/报告。
