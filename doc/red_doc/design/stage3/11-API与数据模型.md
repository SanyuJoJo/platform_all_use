# 11 API 与数据模型（BlackBox-first）

> 目标：用加法式、可回滚、双后端一致的表/接口支撑双模式攻击链；复用 stage2 的认证/交换/证据。
> 基础迁移见 stage1 `10`，请求/证据见 stage2 `11`。

---

## 1. 原则

| # | 原则 | 做法 |
| --- | --- | --- |
| C1 | 链只编排 | 不直接发包；请求走 operator_session/run |
| C2 | 双模式 | mode=blackbox/assisted；无账号可跑 |
| C3 | 分支可追溯 | session/no_session、preauth/postauth 落库 |
| C4 | 缺口/阻断分开 | gap 不阻塞；blocker 硬停 |
| C5 | 证据复用 | 只存 exchange/artifact 引用 |
| C6 | 加法迁移 | 新表/字段可空；旧扫描/报告不破坏 |
| C7 | 可回滚 | 功能开关；旧接口保留 |

---

## 2. 新增表

### 2.1 `pentest_attack_chain`

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `id` | varchar(64) | `chn_...` |
| `project_id` | varchar(64) | idx |
| `name` | varchar(200) | |
| `target_key` | varchar(512) | |
| `scope_snapshot_id` | varchar(64) | 固化 |
| `egress_profile_id` | varchar(64) | 固化 |
| `mode` | varchar(20) | blackbox/assisted |
| `execution_mode` | varchar(20) | assist/auto_safe/auto_full/step |
| `branch` | varchar(20) | none/session/no_session |
| `status` | varchar(20) | created/running/needs_human/paused/blocked/partial/done/canceled/failed |
| `current_state` | varchar(32) | |
| `operator_session_id` | varchar(64) | |
| `auth_profile_id` | varchar(64) | |
| `acquisition_id` | varchar(64) | |
| `stats_json` | text | 链级统计 |
| `created_by/created_at/updated_at` | | |

索引：`(project_id,status)`、`(mode,branch)`。

### 2.2 `pentest_chain_state`

| 字段 | 说明 |
| --- | --- |
| `id/chain_id` | |
| `name` | recon/auth_surface/protocol/credential_acquisition/session/auth_crawl/authz_matrix/post_auth_vuln_probe/pre_auth_vuln_probe/evidence/report/retest |
| `seq/attempt` | |
| `status` | pending/running/succeeded/partial/failed/needs_human/canceled/skipped |
| `branch` | session/no_session/— |
| `input_json/output_json/stats_json` | |
| `error` | |
| `started_at/finished_at` | |
| `idempotency_key/reused_from` | |

唯一：`(chain_id,name,attempt)`。

### 2.3 `pentest_chain_transition`

`id/chain_id/from_state/to_state/reason/actor/approval_id/created_at`；只追加。

### 2.4 `pentest_chain_gap`

| 字段 | 说明 |
| --- | --- |
| `id/chain_id/state` | |
| `code` | no_session/no_second_role/no_account/... |
| `kind` | coverage_gap |
| `message/impact/evidence_json` | |
| `next_actions_json` | |
| `suggest_account` | bool |
| `status` | open/resolved |
| `resolved_at/resolved_by` | |

### 2.5 `pentest_chain_blocker`

| 字段 | 说明 |
| --- | --- |
| `id/chain_id/state` | |
| `code` | scope_revoked/approval_expired/account_locked/waf_blocked/kill_switch/timeout |
| `kind` | blocker |
| `message/impact/resume_when` | |
| `status` | active/resolved/expired |
| `resolved_at/resolved_by` | |

### 2.6 `pentest_human_task`

`chain_id/state/kind/instruction/screenshot_artifact_id/request_exchange_id/timeout_s/assignee/status/result`。

### 2.7 `pentest_credential_acquisition` / `_attempt`

字段见 `03` §7；`branch=no_session/session`；attempt 不存明文。

### 2.8 `pentest_account_registry`

字段见 `03` §7.3。

### 2.9 `pentest_preauth_surface`

| 字段 | 说明 |
| --- | --- |
| `id/project_id/chain_id` | |
| `ports_json` | TCP/UDP/服务/版本 |
| `tls_json` | 版本/套件/证书 |
| `ssh_json` | kex/cipher/banner |
| `rsa_json` | 登录公钥位数/指纹 |
| `assets_json` | 主机/URL |
| `status` | running/done/partial |
| `created_at` | |

### 2.10 `pentest_endpoint_enum`

| 字段 | 说明 |
| --- | --- |
| `id/project_id/chain_id` | |
| `method/path` | |
| `source` | js/static/manual |
| `status_code/length/content_type` | |
| `body_sha256` | |
| `fallback` | bool |
| `verdict` | blocked/static/fallback/suspected |
| `exchange_id` | |

### 2.11 `pentest_bypass_matrix` / `_case`

字段见 `04` §10；`verdict` 增加 fallback。

### 2.12 `pentest_secret_finding`

`project_id/artifact_id/kind/masked/source/confidence/finding_id`。

### 2.13 `pentest_chain_evidence` / `_manifest`

字段见 `05` §8。

### 2.14 `pentest_chain_retest` / `_item`

字段见 `08` §7；verdict 增加 `resolved/still_no_session`。

---

## 3. 字段扩展

- `pentest_http_exchange`：`chain_id`、`chain_state_id`（可空）。
- `pentest_operator_session`：`chain_id`（可空）。
- `pentest_report`：`chain_id`、`chain_manifest_id`（可空）。
- `pentest_finding`：`chain_id`、`chain_state`（可空）。
- `pentest_scan_auth`：复用 stage2 字段，不重复加。

---

## 4. 接口

### 4.1 链

```http
GET  /api/v1/pentest/chains
POST /api/v1/pentest/chains
GET  /api/v1/pentest/chains/:id
POST /api/v1/pentest/chains/:id/start
POST /api/v1/pentest/chains/:id/step
POST /api/v1/pentest/chains/:id/pause
POST /api/v1/pentest/chains/:id/resume
POST /api/v1/pentest/chains/:id/stop
POST /api/v1/pentest/chains/:id/retry
POST /api/v1/pentest/chains/:id/switch-assisted
GET  /api/v1/pentest/chains/:id/timeline
GET  /api/v1/pentest/chains/:id/stats
```

### 4.2 状态/分支

```http
GET  /api/v1/pentest/chains/:id/states
GET  /api/v1/pentest/chain-states/:id
POST /api/v1/pentest/chain-states/:id/retry
POST /api/v1/pentest/chain-states/:id/takeover
```

### 4.3 缺口/阻断/接管

```http
GET  /api/v1/pentest/chains/:id/gaps
GET  /api/v1/pentest/chains/:id/blockers
POST /api/v1/pentest/chain-gaps/:id/actions/:key
POST /api/v1/pentest/chain-blockers/:id/resolve
GET  /api/v1/pentest/human-tasks
POST /api/v1/pentest/human-tasks/:id/claim
POST /api/v1/pentest/human-tasks/:id/complete
```

### 4.4 预认证

```http
POST /api/v1/pentest/projects/:id/preauth-surface/scan
GET  /api/v1/pentest/projects/:id/preauth-surface
POST /api/v1/pentest/projects/:id/endpoint-enum
GET  /api/v1/pentest/endpoint-enums/:id
POST /api/v1/pentest/projects/:id/bypass-matrices
GET  /api/v1/pentest/bypass-matrices/:id/cases
```

### 4.5 凭据

```http
POST /api/v1/pentest/projects/:id/credential-acquisitions
GET  /api/v1/pentest/credential-acquisitions/:id
POST /api/v1/pentest/credential-acquisitions/:id/run
POST /api/v1/pentest/credential-acquisitions/:id/stop
GET  /api/v1/pentest/credential-acquisitions/:id/attempts
```

### 4.6 证据/复测

```http
GET  /api/v1/pentest/chains/:id/evidence
GET  /api/v1/pentest/chains/:id/manifest
GET  /api/v1/pentest/chain-manifests/:id/download
POST /api/v1/pentest/chain-manifests/import
POST /api/v1/pentest/chains/:id/retests
GET  /api/v1/pentest/chain-retests/:id
```

---

## 5. 错误码

```text
chain.invalid_state
chain.transition_denied
chain.scope_changed
chain.budget_exhausted
chain.kill_switch
gap.no_session
gap.not_resolved
blocker.account_locked
blocker.approval_expired
credential.admin_protected
credential.lock_detected
credential.no_session
protocol.content_type_mismatch
protocol.decrypt_failed
preauth.udp_unconfirmed
preauth.fallback_detected
human.timeout
manifest.hash_mismatch
```

统一响应：

```json
{
  "code": 40901,
  "message": "凭据获取未获得会话，已转预认证漏洞",
  "data": {
    "schema": "pentest.error.v1",
    "error_code": "credential.no_session",
    "gap_id": "gap_...",
    "next_state": "pre_auth_vuln_probe",
    "trace_id": "req_..."
  }
}
```

---

## 6. 兼容

| 旧行为 | 新行为 | 策略 |
| --- | --- | --- |
| 扫描 run | 攻击链 | 新表；run 不变 |
| 手工会话 | 链复用 | `chain_id` 可空 |
| `credential_strategy` | `credential_acquisition` | 旧 API 别名 |
| `blocked(no_account)` | `gap(no_session)` | 旧数据映射 |
| 报告 | 链章节 | 旧字段保留 |
| 复测 | 链复测 | 旧 retest 保留 |

---

## 7. 迁移/回填

```text
M1 建 chain/state/transition/gap/blocker/human/evidence/manifest
M2 建 credential/preauth/endpoint/bypass/retest/secret
M3 加字段（exchange/operator/report/finding）
M4 回填：旧 chain 的 blocked(no_account) → gap(no_session)；mode 默认 blackbox
M5 灰度：新链可创建；旧扫描不受影响
```

回滚：关闭 `attack_chain`；旧扫描/报告可用；新表保留；不删证据。

---

## 8. 保留/性能

| 数据 | 策略 |
| --- | --- |
| chain/state/transition | 长期 |
| exchange | 180 天/项目配置 |
| manifest | 长期/ZIP |
| preauth surface | 长期（摘要） |
| endpoint enum | 180 天 |
| human task | 长期/审计 |
| credential attempt | 长期（脱敏） |

索引：

```sql
pentest_attack_chain(project_id,status)
pentest_attack_chain(mode,branch)
pentest_chain_state(chain_id,seq)
pentest_chain_gap(chain_id,status)
pentest_chain_blocker(chain_id,status)
pentest_credential_attempt(chain_id,created_at)
pentest_endpoint_enum(project_id,verdict)
```

---

## 9. 验收

- [ ] 双模式/分支字段；
- [ ] gap/blocker 分开；
- [ ] 预认证表/接口；
- [ ] 凭据获取/无会话；
- [ ] 链复用 exchange；
- [ ] 报告/发现引用；
- [ ] 旧数据/接口兼容；
- [ ] 迁移幂等/回滚；
- [ ] 审计/脱敏/保留。
