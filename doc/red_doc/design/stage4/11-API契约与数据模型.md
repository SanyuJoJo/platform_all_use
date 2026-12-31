# 11 API 契约与数据模型

> 原则：加法式迁移、SQLite/PostgreSQL 双后端一致、旧接口/旧数据兼容、所有新接口挂现有权限与项目成员守卫。
> 现有最大迁移：`00073_pentest_stage3_chain_retest.sql`；本设计建议从 `00074` 起编号（落地时可按实际最新号顺延）。
> 字段详细语义见各能力文档；本文是“落地清单 + 契约汇总”。

---

## 1. 迁移文件与表清单

### 1.1 `00074_pentest_stage4_jobs.sql`

```sql
-- 通用异步任务
CREATE TABLE IF NOT EXISTS pentest_job (
    id VARCHAR(64) PRIMARY KEY,
    project_id VARCHAR(64) NOT NULL,
    kind VARCHAR(40) NOT NULL,              -- auth_crawl/intruder/safe_probe/authz_matrix/idor_probe/fingerprint/preauth_surface/package_analyze/chain_run/report_generate/import...
    ref_type VARCHAR(32) NOT NULL DEFAULT '',
    ref_id VARCHAR(64) NOT NULL DEFAULT '',
    chain_id VARCHAR(64) NOT NULL DEFAULT '',
    operator_session_id VARCHAR(64) NOT NULL DEFAULT '',
    status VARCHAR(20) NOT NULL DEFAULT 'queued',  -- queued/running/succeeded/partial/failed/stopped/canceled
    priority INTEGER NOT NULL DEFAULT 100,
    progress_json TEXT NOT NULL DEFAULT '{}',
    input_json TEXT NOT NULL DEFAULT '{}',
    result_json TEXT NOT NULL DEFAULT '{}',
    error TEXT NOT NULL DEFAULT '',
    cancel_requested BOOLEAN NOT NULL DEFAULT FALSE,
    attempts INTEGER NOT NULL DEFAULT 0,
    max_attempts INTEGER NOT NULL DEFAULT 2,
    worker_id VARCHAR(64) NOT NULL DEFAULT '',
    lease_until DATETIME,
    heartbeat_at DATETIME,
    idempotency_key VARCHAR(160) NOT NULL DEFAULT '',
    created_by VARCHAR(50) NOT NULL DEFAULT '',
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    started_at DATETIME,
    finished_at DATETIME,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_pentest_job_project ON pentest_job(project_id, kind, status, created_at);
CREATE INDEX IF NOT EXISTS idx_pentest_job_lease ON pentest_job(status, lease_until);
CREATE INDEX IF NOT EXISTS idx_pentest_job_idem ON pentest_job(project_id, idempotency_key);

CREATE TABLE IF NOT EXISTS pentest_job_event (
    id VARCHAR(64) PRIMARY KEY,
    job_id VARCHAR(64) NOT NULL,
    seq INTEGER NOT NULL DEFAULT 0,
    level VARCHAR(12) NOT NULL DEFAULT 'info',
    phase VARCHAR(40) NOT NULL DEFAULT '',
    message VARCHAR(500) NOT NULL DEFAULT '',
    data_json TEXT NOT NULL DEFAULT '{}',
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE UNIQUE INDEX IF NOT EXISTS uq_pentest_job_event_seq ON pentest_job_event(job_id, seq);
CREATE INDEX IF NOT EXISTS idx_pentest_job_event_job ON pentest_job_event(job_id, seq);
```

> 幂等键唯一性用代码在事务内检查（空键不唯一；PG/SQLite 对 NULL/部分索引语法有差异，避免依赖部分唯一索引）。SQLite 单写者注意见 `03 §5.3`。

### 1.2 `00075_pentest_stage4_login_session.sql`

扩展表（`ALTER TABLE ... ADD COLUMN` 双后端语法注意：SQLite 支持 ADD COLUMN；PG 同；均带默认值/可空；使用迁移中的存在性检查或 goose 一次性迁移，重复执行由 goose 版本控制）：

| 表 | 新增列 | 类型/默认 | 说明 |
| --- | --- | --- | --- |
| `pentest_scan_auth` | `success_criteria_json` | TEXT DEFAULT '{}' | v2 结构化判据（兼容旧 success_json） |
| | `account_type` | VARCHAR(20) DEFAULT 'probe' | probe/user/admin_import/service |
| | `label` | VARCHAR(120) DEFAULT '' | 展示名 |
| | `linked_surface_id` | VARCHAR(64) DEFAULT '' | 来源认证面 |
| | `last_test_result` | VARCHAR(30) DEFAULT '' | success/invalid/locked/captcha/uncertain/... |
| | `last_test_message` | VARCHAR(500) DEFAULT '' | 不含秘密 |
| | `last_tested_at` | DATETIME | 最近测试 |
| | `last_exchange_id` | VARCHAR(64) DEFAULT '' | 最近测试证据 |
| `pentest_auth_session` | `session_health` | VARCHAR(20) DEFAULT 'unknown' | active/expired/locked/unknown |
| | `verified_at` | DATETIME | 最近校验 |
| | `last_verify_exchange_id` | VARCHAR(64) DEFAULT '' | |
| | `source` | VARCHAR(20) DEFAULT 'login' | login/import_cookie/import_cookie_json/import_storage/import_har |
| | `refresh_count` | INTEGER DEFAULT 0 | |
| `pentest_login_attempt` | `classification` | VARCHAR(30) DEFAULT '' | invalid/locked/captcha/mfa/network/uncertain |
| | `business_code` | VARCHAR(60) DEFAULT '' | 业务码（如 999999） |
| | `target_host` | VARCHAR(255) DEFAULT '' | |
| | `trigger` | VARCHAR(20) DEFAULT 'run' | test/run/chain/intruder/probe |
| | `criteria_version` | INTEGER DEFAULT 0 | |
| `pentest_lock_state` | `scope` | VARCHAR(20) DEFAULT 'account' | account/target/ip |
| | `observed_threshold` | INTEGER DEFAULT 0 | 观察到的阈值 |
| | `observed_cooldown_s` | INTEGER DEFAULT 0 | |
| | `source_exchange_id` | VARCHAR(64) DEFAULT '' | |
| | `reset_at` | DATETIME | |
| | `manual_unlock_by` | VARCHAR(50) DEFAULT '' | |
| | `manual_unlock_at` | DATETIME | |
| `pentest_auth_surface` | `page_url` | VARCHAR(2048) DEFAULT '' | 与 url 同步（向后兼容读 url） |
| | `api_method` | VARCHAR(12) DEFAULT '' | 登录 API 方法 |
| | `api_source` | VARCHAR(20) DEFAULT '' | js/store/exchange/manual/import |
| | `linked_api_spec_id` | VARCHAR(64) DEFAULT '' | |

> `pentest_auth_session` 现有已有什么字段需以实际代码为准，新增列全部带默认；不删除/改名旧列。

### 1.3 `00076_pentest_stage4_api_import.sql`

| 表/列 | 说明 |
| --- | --- |
| `pentest_api_spec` 新增 | `domain_group VARCHAR(120) DEFAULT ''`, `source_kind VARCHAR(30) DEFAULT 'crawl'`, `method_confidence VARCHAR(16) DEFAULT 'low'`, `discovery_job_id VARCHAR(64) DEFAULT ''`, `evidence_json TEXT DEFAULT '[]'`, `params_raw_json TEXT DEFAULT '[]'`（保留旧 params_json 兼容；或统一解析为结构化数组并版本标记） |
| 索引 | `(project_id, domain_group)`, `(project_id, source_kind)`, `(project_id, risk_tags_json?)`（JSON 不建索引，按 group/method 索引；风险筛选应用层或冗余 tag 表） |
| `pentest_surface_import` 新建 | `id, project_id, format, source_name, source_sha256, bytes, entries_total, entries_imported, entries_skipped, out_of_scope, job_id, summary_json, created_by, created_at`；索引 `(project_id, created_at)`、`(project_id, format, source_sha256)` |
| `pentest_api_candidate`（可选，低置信/噪声审查） | `id, project_id, job_id, method, path, url, url_hash, source_kind, context_kind, confidence, evidence_json, decision(kept/noise/ignored), created_at` |

> 现有 `pentest_api_spec` 已有 `confidence/params_json/risk_tags_json/observed_json/status` 等，复用不重复建；`evidence_json` 若已存在则合并。

### 1.4 `00077_pentest_stage4_authz_probe.sql`

```sql
CREATE TABLE IF NOT EXISTS pentest_authz_run (
    id VARCHAR(64) PRIMARY KEY,
    project_id VARCHAR(64) NOT NULL,
    job_id VARCHAR(64) NOT NULL DEFAULT '',
    operator_session_id VARCHAR(64) NOT NULL DEFAULT '',
    identities_json TEXT NOT NULL DEFAULT '[]',
    filters_json TEXT NOT NULL DEFAULT '{}',
    total_cases INTEGER NOT NULL DEFAULT 0,
    sent_requests INTEGER NOT NULL DEFAULT 0,
    status VARCHAR(20) NOT NULL DEFAULT 'running',
    stop_reason VARCHAR(200) NOT NULL DEFAULT '',
    summary_json TEXT NOT NULL DEFAULT '{}',
    created_by VARCHAR(50) NOT NULL DEFAULT '',
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_authz_run_project ON pentest_authz_run(project_id, created_at);

CREATE TABLE IF NOT EXISTS pentest_authz_case (
    id VARCHAR(64) PRIMARY KEY,
    run_id VARCHAR(64) NOT NULL,
    project_id VARCHAR(64) NOT NULL,
    api_spec_id VARCHAR(64) NOT NULL DEFAULT '',
    method VARCHAR(12) NOT NULL DEFAULT 'GET',
    url VARCHAR(2048) NOT NULL DEFAULT '',
    request_snapshot_json TEXT NOT NULL DEFAULT '{}',
    identity_results_json TEXT NOT NULL DEFAULT '{}',
    verdict VARCHAR(40) NOT NULL DEFAULT 'inconclusive',
    confidence VARCHAR(16) NOT NULL DEFAULT 'low',
    diff_json TEXT NOT NULL DEFAULT '{}',
    finding_id VARCHAR(64) NOT NULL DEFAULT '',
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_authz_case_run ON pentest_authz_case(run_id, verdict);
CREATE INDEX IF NOT EXISTS idx_authz_case_project ON pentest_authz_case(project_id, created_at);

CREATE TABLE IF NOT EXISTS pentest_idor_run (
    id VARCHAR(64) PRIMARY KEY,
    project_id VARCHAR(64) NOT NULL,
    job_id VARCHAR(64) NOT NULL DEFAULT '',
    api_scope_json TEXT NOT NULL DEFAULT '[]',
    max_requests INTEGER NOT NULL DEFAULT 200,
    status VARCHAR(20) NOT NULL DEFAULT 'running',
    summary_json TEXT NOT NULL DEFAULT '{}',
    stop_reason VARCHAR(200) NOT NULL DEFAULT '',
    created_by VARCHAR(50) NOT NULL DEFAULT '',
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS pentest_idor_case (
    id VARCHAR(64) PRIMARY KEY,
    run_id VARCHAR(64) NOT NULL,
    project_id VARCHAR(64) NOT NULL,
    api_spec_id VARCHAR(64) NOT NULL DEFAULT '',
    method VARCHAR(12) NOT NULL DEFAULT 'GET',
    url VARCHAR(2048) NOT NULL DEFAULT '',
    param_name VARCHAR(120) NOT NULL DEFAULT '',
    param_in VARCHAR(20) NOT NULL DEFAULT '',
    original_id_masked VARCHAR(200) NOT NULL DEFAULT '',
    variant_kind VARCHAR(40) NOT NULL DEFAULT '',
    owner_role VARCHAR(40) NOT NULL DEFAULT '',
    requester_role VARCHAR(40) NOT NULL DEFAULT '',
    status_code INTEGER NOT NULL DEFAULT 0,
    similarity DOUBLE PRECISION NOT NULL DEFAULT 0,
    marker_matched BOOLEAN NOT NULL DEFAULT FALSE,
    verdict VARCHAR(40) NOT NULL DEFAULT 'inconclusive',
    confidence VARCHAR(16) NOT NULL DEFAULT 'low',
    exchange_ids_json TEXT NOT NULL DEFAULT '[]',
    finding_id VARCHAR(64) NOT NULL DEFAULT '',
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_idor_case_run ON pentest_idor_case(run_id, verdict);

CREATE TABLE IF NOT EXISTS pentest_probe_run (
    id VARCHAR(64) PRIMARY KEY,
    project_id VARCHAR(64) NOT NULL,
    job_id VARCHAR(64) NOT NULL DEFAULT '',
    kind VARCHAR(60) NOT NULL DEFAULT '',
    template_id VARCHAR(100) NOT NULL DEFAULT '',
    template_version VARCHAR(20) NOT NULL DEFAULT '',
    targets_json TEXT NOT NULL DEFAULT '[]',
    policy_json TEXT NOT NULL DEFAULT '{}',
    status VARCHAR(20) NOT NULL DEFAULT 'running',
    stop_reason VARCHAR(200) NOT NULL DEFAULT '',
    totals_json TEXT NOT NULL DEFAULT '{}',
    created_by VARCHAR(50) NOT NULL DEFAULT '',
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_probe_run_project ON pentest_probe_run(project_id, created_at);

CREATE TABLE IF NOT EXISTS pentest_probe_result (
    id VARCHAR(64) PRIMARY KEY,
    run_id VARCHAR(64) NOT NULL,
    project_id VARCHAR(64) NOT NULL,
    template_id VARCHAR(100) NOT NULL DEFAULT '',
    template_version VARCHAR(20) NOT NULL DEFAULT '',
    api_spec_id VARCHAR(64) NOT NULL DEFAULT '',
    endpoint_id VARCHAR(64) NOT NULL DEFAULT '',
    method VARCHAR(12) NOT NULL DEFAULT 'GET',
    url VARCHAR(2048) NOT NULL DEFAULT '',
    param_name VARCHAR(120) NOT NULL DEFAULT '',
    param_in VARCHAR(20) NOT NULL DEFAULT '',
    payload TEXT NOT NULL DEFAULT '',
    payload_family VARCHAR(80) NOT NULL DEFAULT '',
    baseline_exchange_id VARCHAR(64) NOT NULL DEFAULT '',
    exchange_id VARCHAR(64) NOT NULL DEFAULT '',
    oob_callback_id VARCHAR(64) NOT NULL DEFAULT '',
    status_code INTEGER NOT NULL DEFAULT 0,
    response_length INTEGER NOT NULL DEFAULT 0,
    body_sha256 VARCHAR(64) NOT NULL DEFAULT '',
    timing_ms BIGINT NOT NULL DEFAULT 0,
    verdict VARCHAR(30) NOT NULL DEFAULT 'inconclusive',
    confidence VARCHAR(16) NOT NULL DEFAULT 'low',
    matched_rules_json TEXT NOT NULL DEFAULT '[]',
    evidence_snippet VARCHAR(2048) NOT NULL DEFAULT '',
    error VARCHAR(500) NOT NULL DEFAULT '',
    finding_id VARCHAR(64) NOT NULL DEFAULT '',
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_probe_result_run ON pentest_probe_result(run_id, verdict);
CREATE INDEX IF NOT EXISTS idx_probe_result_project ON pentest_probe_result(project_id, template_id, created_at);

CREATE TABLE IF NOT EXISTS pentest_vuln_template (
    id VARCHAR(64) PRIMARY KEY,
    scope VARCHAR(20) NOT NULL DEFAULT 'project',
    project_id VARCHAR(64) NOT NULL DEFAULT '',
    template_key VARCHAR(120) NOT NULL,
    version VARCHAR(20) NOT NULL DEFAULT '1',
    format VARCHAR(20) NOT NULL DEFAULT 'ptpl.v1',
    content_text TEXT NOT NULL DEFAULT '',
    sha256 VARCHAR(64) NOT NULL DEFAULT '',
    tier INTEGER NOT NULL DEFAULT 0,
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    source VARCHAR(30) NOT NULL DEFAULT 'manual',
    created_by VARCHAR(50) NOT NULL DEFAULT '',
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE UNIQUE INDEX IF NOT EXISTS uq_vuln_template_key ON pentest_vuln_template(scope, project_id, template_key, version);

CREATE TABLE IF NOT EXISTS pentest_oob_callback (
    id VARCHAR(64) PRIMARY KEY,
    token VARCHAR(128) NOT NULL,
    project_id VARCHAR(64) NOT NULL DEFAULT '',
    job_id VARCHAR(64) NOT NULL DEFAULT '',
    case_ref VARCHAR(64) NOT NULL DEFAULT '',
    protocol VARCHAR(12) NOT NULL DEFAULT 'http',
    remote_addr VARCHAR(80) NOT NULL DEFAULT '',
    method VARCHAR(12) NOT NULL DEFAULT '',
    path VARCHAR(500) NOT NULL DEFAULT '',
    headers_snippet VARCHAR(1000) NOT NULL DEFAULT '',
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    matched_at DATETIME
);
CREATE INDEX IF NOT EXISTS idx_oob_token ON pentest_oob_callback(token, created_at);
CREATE INDEX IF NOT EXISTS idx_oob_project ON pentest_oob_callback(project_id, created_at);

CREATE TABLE IF NOT EXISTS pentest_probe_suppression (
    id VARCHAR(64) PRIMARY KEY,
    project_id VARCHAR(64) NOT NULL,
    endpoint_key VARCHAR(200) NOT NULL DEFAULT '',  -- method+url hash
    category VARCHAR(60) NOT NULL DEFAULT '',
    param_name VARCHAR(120) NOT NULL DEFAULT '',
    reason VARCHAR(300) NOT NULL DEFAULT '',
    created_by VARCHAR(50) NOT NULL DEFAULT '',
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);
```

### 1.5 `00078_pentest_stage4_preauth_package_report.sql`

| 表/列 | 说明 |
| --- | --- |
| `pentest_preauth_surface` 新增 | `udp_json TEXT DEFAULT '{}'`, `ssh_algorithms_json TEXT DEFAULT '{}'`, `cert_chain_json TEXT DEFAULT '[]'`, `meta_json TEXT DEFAULT '{}'`, `job_id VARCHAR(64) DEFAULT ''`（若已存在 `tls_json/ssh_json/rsa_json` 保留，填充真实数据） |
| `pentest_fingerprint` 新增 | `confidence VARCHAR(16) DEFAULT 'medium'`, `rule_id VARCHAR(100) DEFAULT ''`, `rule_version VARCHAR(20) DEFAULT ''`, `evidence_artifact_id VARCHAR(64) DEFAULT ''`, `evidence_exchange_id VARCHAR(64) DEFAULT ''`, `cpe VARCHAR(200) DEFAULT ''`, `product_family VARCHAR(100) DEFAULT ''` |
| `pentest_package` 新建 | `id, project_id, job_id, source_url, artifact_id, sha256, bytes, package_type, product, version, signer, urls_json, domains_json, certs_json, findings_json, status, created_at`；索引 `(project_id, created_at)`、`(project_id, sha256)` |
| `pentest_chain_state` 新增 | `job_id VARCHAR(64) DEFAULT ''`, `executor VARCHAR(60) DEFAULT ''`, `result_ref_json TEXT DEFAULT '{}'`（否则仅用 output_json，需要字段用于查询） |
| `pentest_human_task` 新增 | `state_attempt INTEGER DEFAULT 1`, `payload_json TEXT DEFAULT '{}'`, `resume_action_json TEXT DEFAULT '{}'` |
| `pentest_chain_retest` 新增 | `mode VARCHAR(20) DEFAULT 'full'`, `baseline_manifest_id VARCHAR(64) DEFAULT ''`, `job_id VARCHAR(64) DEFAULT ''` |
| `pentest_report` 新增（按现有模型增补） | `snapshot_json`/`snapshot_hash`（若已有 json/内容字段则复用）、`doc_type`（engagement/run）、`draft`/`finalized_at`、`revision_of`（见 `12`） |
| `pentest_project_control` 检查 | 确保 `kill_switch/stop_reason/updated_by/updated_at` 持久化可读（已有模型字段核对） |

> 以上所有 `ALTER TABLE ADD COLUMN` 在 SQLite/PG 均可执行；不建依赖方言的部分索引/JSONB 操作；JSON 字段查询在应用层或兼容 SQL。迁移末尾 `-- +goose Down` 对新增列提供对应 `DROP COLUMN`（SQLite 旧版本不支持 DROP COLUMN 时保留列并注释说明；新表 `DROP TABLE IF EXISTS`），保持现有迁移风格幂等/可回滚。

---

## 2. 核心 API 契约汇总（新增/变更）

> 所有路径前缀 `/api/v1/pentest`；响应统一 `{code,message,data}`；列表分页 `limit/offset`（或既有 cursor）；项目作用域接口沿用现有 `projectGuard` 与项目成员权限。权限码带 ★ 的为新增（需同步 `auth_permission/platform_menu/platform_route_permission`）。

### 2.1 Job 与通用

| 方法 | 路径 | 权限 | 说明 |
| --- | --- | --- | --- |
| GET | `/jobs/:id` | `pentest:project:view` | 状态/进度/摘要（结果正文摘要化） |
| GET | `/jobs?project_id=&kind=&status=&limit=&offset=` | `pentest:project:view` | 列表；项目成员过滤 |
| GET | `/jobs/:id/events?since=` | `pentest:project:view` | 增量事件 |
| POST | `/jobs/:id/cancel` | `pentest:project:write`（或项目成员角色） | 取消（≤2s 生效目标） |
| POST | `/jobs/:id/resume` | 同上 | 续跑可恢复 Job |
| POST | `/projects/:id/control`（已有 PUT/GET） | 项目 owner/管理权限 | kill switch/QPS/预算；审计 |

### 2.2 认证、会话、登录

| 方法 | 路径 | 权限 | 说明 |
| --- | --- | --- | --- |
| POST | `/auths`（已有） | `pentest:auth:manage` | 校验 auth_type/token_type/success_criteria；支持 cookie_json/storage 导入参数 |
| POST | `/auths/:id/test`（已有） | `pentest:auth:manage` | 结构化结果；真实登录+判据+校验；失败写 attempt/lock；无缓存假成功 |
| PUT | `/auths/:id/flow`（已有） | 同上 | 更新 flow/criteria/failure/captcha/lock_policy |
| POST | `/auths/:id/flow/validate` ★ | 同上 | 校验判据/flow 语法，dry-run（不实际登录或仅 preflight 可选） |
| POST | `/auths/:id/sessions/import` ★ | 同上 | 导入 Cookie/JSON/storage/header；校验后加密存 session |
| POST | `/projects/:id/sessions/:sid/verify` ★ | 同上 | 健康校验；更新 session_health |
| POST | `/auths/:id/lock/unlock` ★ | `pentest:auth:manage` + 审批权限 | 人工解除锁定+原因+审计（可选审批） |
| GET | `/projects/:id/locks` / `/projects/:id/login-attempts` ★ | `pentest:project:view` | 锁定/尝试列表（脱敏） |
| POST | `/projects/:id/auth-surface/infer-login` ★ | `pentest:auth:manage` | 推断 page/api_url/字段/方法，更新认证面 |
| POST | `/projects/:id/auth-surface/crawl`（已有） | `pentest:auth:manage`/crawl 权限 | 默认异步；扩展 mode/budget/identity；返回 job_id |
| POST | `/projects/:id/auth-surface/scan`（已有） | 同上 | 从 API/JS/资产生成认证面 |
| GET | `/projects/:id/api-specs`（已有） | `pentest:project:view` | 新增筛选 domain_group/source_kind/risk_tag/min_confidence/has_params；分页 |
| GET | `/projects/:id/api-specs/overview` ★ | 同上 | 域/方法/认证要求/风险标签统计与覆盖 |
| POST | `/projects/:id/api-specs/:id/params` ★ | `pentest:auth:manage` | 人工修正参数/方法/是否 API |
| POST | `/projects/:id/imports` ★ | `pentest:auth:manage` | 导入 HAR/OpenAPI/Postman/curl；大文件走 Job；幂等摘要 |
| GET | `/projects/:id/imports` / `/imports/:id` ★ | `pentest:project:view` | 导入记录 |

### 2.3 越权矩阵 / IDOR

| 方法 | 路径 | 权限 | 说明 |
| --- | --- | --- | --- |
| POST | `/projects/:id/authz/runs` ★ | `pentest:access:run` ★ | 创建矩阵 Job（identities/filters/budget/options） |
| GET | `/projects/:id/authz/runs` ★ | `pentest:project:view` | 列表 |
| GET | `/authz/runs/:id` ★ | 同上 | 摘要/覆盖/缺口 |
| GET | `/authz/runs/:id/cases` ★ | 同上 | 分页矩阵行（摘要化） |
| GET | `/authz/cases/:id` ★ | 同上 | 单行详情+多角色证据引用 |
| POST | `/projects/:id/authz/idor-runs` ★ | `pentest:access:run` ★ | IDOR Job |
| GET | `/authz/idor-runs/:id` ★ | `pentest:project:view` | 结果 |
| POST | `/authz/runs/:id/retest` ★ | `pentest:access:run` ★ | 复测/对比 |
| POST | `/authz/runs/:id/export` ★ | `pentest:export:view` | CSV/JSON 脱敏导出 |
| POST | `/authz/runs/:id/cancel`（或通用 Job cancel） | 同上 | 取消 |

### 2.4 验证引擎 / 模板 / OOB

| 方法 | 路径 | 权限 | 说明 |
| --- | --- | --- | --- |
| POST | `/projects/:id/probes/run` ★（已有 `probes/run` 扩展） | `pentest:probe:run` ★ | 创建验证 Job；targets/template/kind/options/approval_id；默认异步 |
| GET | `/probes/runs/:id` / `/probes/runs/:id/results` ★ | `pentest:project:view` | 摘要/结果分页（evidence/verdict/confidence） |
| GET | `/projects/:id/probe-templates` ★ | `pentest:project:view` | 内置+项目模板 |
| POST | `/probe-templates` / `PUT/DELETE /probe-templates/:id` ★ | `pentest:probe:template:manage` ★ | 导入/管理（静态校验+审计） |
| POST | `/probe-templates/validate` ★ | 同上 | 校验/dry-run（不发送） |
| GET | `/projects/:id/probe-coverage` ★ | `pentest:project:view` | 类别×接口×参数覆盖 |
| POST | `/projects/:id/probe-suppressions` ★ | `pentest:finding:review` | 抑制误报规则 |

### 2.5 预认证面 / 指纹 / 安装包 / 攻击链 / 导入导出

| 方法 | 路径 | 权限 | 说明 |
| --- | --- | --- | --- |
| POST | `/projects/:id/preauth-surface/scan`（已有 `preauth-surface/scan` 扩展） | `pentest:recon:run` ★ 或扫描权限 | 默认异步主动探测 |
| GET | `/projects/:id/preauth-surface`（已有） | `pentest:project:view` | 最新结果（扩展字段） |
| POST | `/projects/:id/fingerprints/scan`（已有） | 扫描权限 | 异步；返回 hints/指纹 |
| GET | `/projects/:id/fingerprints`（已有） | 同上 | 分页/筛选 evidence |
| POST | `/projects/:id/packages/analyze` ★ | `pentest:package:analyze` ★ | 下载+静态分析 Job |
| GET | `/projects/:id/packages` / `/packages/:id` ★ | `pentest:project:view` | 结果 |
| POST | `/chains/:id/run`（已有） | 链运行权限 | 默认异步返回 job_id；模式新值兼容 |
| POST | `/chains/:id/assisted` ★（已有 SwitchAssisted 路由整合） | 链写权限 | 绑定身份/会话并续跑认证后 |
| POST | `/chains/:id/retests`（已有扩展） | 链写权限 | 真实复测（full/targeted/finding_ids） |
| GET/POST | `/chains/:id/manifest`（已有扩展） | `pentest:project:view`/写 | schema_v2 含 refs/校验 |
| GET | `/chains/:id/human-tasks`（已有）扩展 | 项目权限 | 状态/续跑绑定 |
| POST | `/human-tasks/:id/claim|complete`（已有） | 项目成员 | 完成后推进/恢复链 |
| GET | `/pentest/search`（已有） | view | `keyword` + 兼容 `q`；真实编码契约 |
| GET/POST/PUT/DELETE | `/pentest/views`（已有） | view/manage | `project_id` 兼容 `projectId` |
| POST | `/findings/batch`（已有） | `pentest:finding:review` | `action/ids` 兼容 `status/finding_ids`；undo 不变 |
| GET | `/pentest/overview`、`/projects/:id`（已有） | view | `can_*` 统一投影；计数带 scope 口径 |
| GET | `/pentest/reports`（已有） | view | 报告快照计数/类型/版本 |
| GET | `/pentest/config/capabilities` ★ | 登录用户 | 功能开关/超时上限/浏览器/OOB/模板可用性 |

### 2.6 统一错误与契约

- 400 带明确字段名与允许别名（见 `09 §4.1`）；403 无权限；404 不存在/不属于项目统一返回不存在避免枚举；409 冲突（锁定、kill switch、范围快照失效、审批过期）；422 校验失败（模板/判据）。
- 列表响应统一分页字段：`items, total, limit, offset, next_cursor?`；详细字段按现有风格兼容。
- 版本化：新增字段只增不改类型；前端按 capabilities/存在性降级。

---

## 3. 权限码与菜单同步

新增权限建议（沿用现有命名风格，落地时核对 auth 模块现有码）：

| 权限码 | 含义 | 关联菜单/路由 |
| --- | --- | --- |
| `pentest:access:run` | 运行角色矩阵/IDOR | 认证与越权/矩阵 |
| `pentest:probe:run` | 运行漏洞验证 | 漏洞验证 |
| `pentest:probe:template:manage` | 管理验证模板 | 漏洞验证/模板 |
| `pentest:package:analyze` | 安装包下载与静态分析 | 预认证/包分析 |
| `pentest:recon:run` | 预认证面/指纹主动探测 | 扫描/预认证 |
| `pentest:crawl:browser` | 使用浏览器爬虫（可选） | 认证面爬取 |
| `pentest:approval:review`（若已有则复用） | 审批 T2/高风险动作 | 审批/Inbox |

- 每个新权限需同步：`auth_permission`、`platform_menu`、`platform_route_permission` 与后端中间件/前端按钮门禁；项目成员角色（owner/admin/editor/viewer）映射到这些权限的功能权限矩阵需写进迁移/种子与测试（默认：viewer 只读、editor 可运行只读/矩阵/验证、owner/admin 可审批与写类/模板管理）。
- 所有查询必须带 project 归属校验；新增资源（run/case/result/template/session/import/job）在读取/导出/取消时校验当前项目成员/权限，防止跨项目 IDOR。

---

## 4. 双后端与迁移测试

1. **迁移幂等**：goose 版本控制 + `IF NOT EXISTS`；重复启动不报错；SQLite/PG 各执行一次 Up/Down/Up 验证（或至少有 SQL 语法/迁移单测，与现有 `migration_sql_test.go` 对齐）。
2. **SQL 兼容**：
   - 不使用 SQLite 专有/ PG 专有函数在业务查询中（JSON 查询在应用层；文本截断 `substr` 两边均支持；时间用参数传入而非方言函数；布尔用 GORM 映射）；
   - `ON CONFLICT` 用法沿用现有代码（SQLite 3.24+ 与 PG 均支持目标列形式）；删除用精确 ID；
   - `DOUBLE PRECISION` 在 SQLite 可接受为类型名（或统一 REAL/NUMERIC 由迁移按现有风格；测试验证）。
3. **索引**：只对查询热点建普通索引；JSON 筛选应用层/分页后过滤需注意性能与覆盖（大项目下先按 project/time 过滤）。
4. **回滚**：新表可保留；Down 迁移可选保留数据；功能开关回退行为但不删审计/证据。
5. **测试**：现有 `go test ./internal/pentest/...` 全绿基础上新增模型/迁移/契约/Job/证据脱敏/权限测试。

---

## 5. 落地注意事项（从测试教训来）

- 测试曾因模糊删除误触 finding：新增删除/批量接口必须精确 ID/显式条件 + 确认 + 审计；禁止 `keyword` 触发批量删除。
- 大响应：新结果/列表接口一律返回摘要 + evidence 引用；正文通过 exchange/artifact 详情获取。
- 结果大小：Job 结果/矩阵/探测 result 列表分页返回，单条 `<50KB`；导出走流式。
- 凭证测试/锁定：新增列全部有默认值，旧记录 `success_criteria_json={}` → 测试返回 `uncertain`（预期安全修复），首页/凭证页需给迁移提示。
- 部署默认：SQLite 单后端进程；生产默认口令/CORS 强制（`10 §6.3`）。
