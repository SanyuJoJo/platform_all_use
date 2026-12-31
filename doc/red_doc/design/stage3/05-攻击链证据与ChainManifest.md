# 05 攻击链证据与 Chain Manifest（BlackBox-first）

> 目标：每个状态/分支自动产出证据；一条链有可导出、可校验、可复盘的清单，而不是散落的截图/聊天记录。
> 对应功能：CM-01~CM-05。请求交换见 stage2 `04`，复盘包见 stage2 `08`。

---

## 1. 为什么需要 Chain Manifest

61.210 的证据目前在：

- `assets/round1_capture.json`；
- `assets/round2_bypass.txt`；
- `assets/round3_endpoints.json` / `round3_ports.txt` / `round3_tls_ssh.txt`；
- 截图/文档/人工脚本。

问题：不在平台内、无法回点、无法证明“为什么走这条”、3 个月后无法重放、报告引用不了。

Chain Manifest 是**一条攻击链的事实包**：

```text
状态 + 分支 + 决策 + 请求/响应 + 截图 + 哈希 + 覆盖缺口 + 下一步 + 报告/复测引用
```

---

## 2. 证据采集原则

| 原则 | 做法 |
| --- | --- |
| 自动 | 状态执行即采集 |
| 最小 | 必要片段/哈希；大 body 走 artifact |
| 可回点 | exchange/artifact id |
| 脱敏 | 密码/Token/Cookie/密文/私钥掩码 |
| 可校验 | 原始 SHA256 |
| 可导出 | ZIP + manifest.json |
| 可重放 | method/url/headers/body/role/egress |

---

## 3. 每个状态的证据

| 状态 | 证据 |
| --- | --- |
| recon | 端口/服务/TLS/SSH/UDP/资产/JS/未认证接口/截图 |
| auth_surface | 登录页/登录 API/注册/SSO/UKey/字段/加密/截图 |
| protocol | 公钥/随机数（哈希）/登录请求/响应/篡改/从零生成 |
| credential_acquisition | 每次尝试（账号掩码/结果/状态/耗时/锁定提示）/no_session 原因 |
| session | 会话 hint/角色/过期/验证请求 |
| auth_crawl | 页面/菜单/API/参数/截图 |
| authz_matrix | 每角色请求/响应/差异 |
| post_auth_vuln_probe | payload/请求/响应/截图/OOB |
| pre_auth_vuln_probe | 端口/TLS/SSH/UDP/JS/接口/绕过矩阵/文件路径/注入/截图 |
| evidence | Manifest/索引/哈希 |
| report | 报告 artifact/版本/hash |
| retest | 基线/复测/diff |

规则：

- 无证据的状态必须写 `no_evidence_reason`；
- 失败/无会话也是证据；
- 证据可关联多个状态；
- 证据不能删除，只能软删除/归档。

---

## 4. Chain Manifest

### 4.1 Schema

```json
{
  "schema": "pentest.chain.manifest.v1",
  "chain": {
    "id": "chn_...",
    "project_id": "prj_...",
    "target": "10.100.61.210",
    "mode": "blackbox",
    "execution_mode": "assist",
    "branch": "no_session",
    "status": "partial",
    "current_state": "report",
    "started_at": "...",
    "ended_at": "...",
    "operator": "alice"
  },
  "scope": {
    "snapshot_id": "snp_...",
    "hash": "...",
    "targets": ["10.100.61.210"],
    "ports": [22, 443]
  },
  "states": [
    {
      "name": "recon",
      "status": "succeeded",
      "summary": {"tcp_ports": [22,443], "udp": "161/123 open|filtered", "tls": "1.2 A", "ssh": "modern", "js": 3},
      "evidence": ["exc_...", "art_..."]
    },
    {
      "name": "auth_surface",
      "status": "succeeded",
      "summary": {"login": "/dist/login", "api": "/login/login", "register": "/dist/register", "sso": "/login/ssoLogin"},
      "evidence": ["exc_...", "art_..."]
    },
    {
      "name": "protocol",
      "status": "succeeded",
      "summary": {"content_type": "multipart/form-data", "crypto": "RSA-1024 PKCS1v15", "variants": ["original","tamper","from_scratch"]},
      "evidence": ["exc_...", "exc_...", "exc_..."]
    },
    {
      "name": "credential_acquisition",
      "status": "done",
      "branch": "no_session",
      "summary": {"attempts": 2, "branches": ["default_single","enumeration","register","reset","sso"], "no_session": true},
      "evidence": ["exc_...", "exc_..."]
    },
    {
      "name": "pre_auth_vuln_probe",
      "status": "done",
      "summary": {"endpoints": 35, "blocked": 30, "static_200": 5, "bypass": "no", "files": "no", "rsa_bits": 1024},
      "evidence": ["exc_...", "art_..."]
    }
  ],
  "gaps": [
    {
      "state": "session",
      "code": "no_session",
      "impact": "认证后爬虫/越权/业务逻辑未覆盖",
      "next_actions": ["expand_preauth", "manual_takeover", "report"],
      "suggest_account": true
    }
  ],
  "findings": {"confirmed": 0, "suspected": 0, "manual": []},
  "coverage": {"states_done": 7, "states_not_run": 4, "preauth": "done", "postauth": "not_covered"},
  "report": {"id": "rpt_...", "version": 1, "sha256": "..."},
  "retest": null,
  "redaction": ["cookie", "password", "token", "ciphertext", "private_key"]
}
```

### 4.2 约束

- `states` 按执行顺序；
- 每个状态有 `branch`（session/no_session）或结果；
- 无会话是 `gaps`，不是 `blocked`；
- `blocked` 只用于硬停（范围/审批/锁定/WAF/运维）；
- 证据只存 id/哈希，不内联明文；
- Manifest 生成后不可变；更新版本；
- 报告/复测引用 `chain_id + manifest_hash`；
- 导出 ZIP 包含 manifest + request/response + evidence。

---

## 5. 证据链模型

```text
chain
 ├─ state
 │   ├─ exchange (request/response)
 │   ├─ artifact (screenshot/js/cert)
 │   └─ branch/gap/decision
 ├─ finding (auto/manual)
 ├─ report
 └─ retest/replay_bundle
```

规则：

- 任一发现可回点 exchange/artifact/state；
- 任一状态可回点 chain/report；
- 报告链章节引用 manifest；
- 复盘包引用同一 exchange/hash。

---

## 6. 导出/导入

导出 ZIP：

```text
manifest.json
states.json
exchanges/
artifacts/
report/
README.txt
sha256sums.txt
```

导入：

- 校验 manifest/hash；
- 恢复为只读链；
- 可按当前范围重放关键请求；
- 不自动执行；
- 导入记录审计。

---

## 7. UI

```text
链：61.210（BlackBox · no_session · partial）
[Manifest] [导出 ZIP] [校验哈希]

状态证据：
  Recon                22/443 · TLS1.2A · SSH现代 · JS3
  AuthSurface          登录/注册/SSO/API
  Protocol             multipart/RSA · 重放/篡改/生成
  Credential           2 次非 admin · 无会话
  PreAuthVulnProbe     35 接口 · 30×403 · 5 静态 · 无突破
  Session/AuthCrawl    未覆盖（no_session）
  ...
```

空态：“还没有证据。运行攻击链后自动生成。”

---

## 8. 数据模型

### 8.1 `pentest_chain_evidence`

| 字段 | 说明 |
| --- | --- |
| `id/chain_id/state_id` | |
| `kind` | exchange/artifact/screenshot/note |
| `exchange_id/artifact_id` | |
| `sha256` | |
| `caption` | |
| `redacted` | |
| `created_at` | |

### 8.2 `pentest_chain_manifest`

| 字段 | 说明 |
| --- | --- |
| `id/chain_id` | |
| `version` | 递增 |
| `manifest_json` | |
| `artifact_id` | ZIP |
| `content_hash` | |
| `created_by/created_at` | |

---

## 9. 接口

```http
GET  /api/v1/pentest/chains/:id/manifest
GET  /api/v1/pentest/chains/:id/evidence
POST /api/v1/pentest/chains/:id/evidence
GET  /api/v1/pentest/chain-manifests/:id/download
POST /api/v1/pentest/chain-manifests/import
```

---

## 10. 61.210 验收

| 项 | 期望 |
| --- | --- |
| Manifest | 5 个完成状态 + no_session gap + 4 未覆盖 |
| 协议证据 | 原样/篡改/从零生成 3 条 |
| 凭据证据 | 2 次非 admin + 5 分支不可用/无差异 |
| 预认证证据 | 端口/TLS/SSH/UDP/35 接口/矩阵/RSA1024 |
| 缺口 | `no_session` / 认证后未覆盖 / 下一步 |
| 导出 | ZIP + manifest + 哈希 |
| 3 个月 | 导入后可回点/可重放 |
| 报告 | 引用 manifest |

---

## 11. 验收清单

- [ ] 每个状态自动采集证据；
- [ ] Manifest 可生成/校验/导出/导入；
- [ ] 无会话缺口完整；
- [ ] 报告/复测引用 chain_id；
- [ ] 证据链可回点；
- [ ] 脱敏/权限/审计；
- [ ] 大 body/截图走 artifact；
- [ ] 无明文凭据。
