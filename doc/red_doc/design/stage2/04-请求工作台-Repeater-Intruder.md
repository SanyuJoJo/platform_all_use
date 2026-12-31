# 04 请求工作台：History / Repeater / Intruder

> 目标：让平台具备“改包、重发、对比、批量尝试”的能力，成为渗透测试的主工作台，而不是只看扫描结果。
> 对应功能：RW-01~RW-07。登录/会话见 `03`，手工发现见 `06`，护栏见 `10`。

---

## 1. 为什么必须有

61.210 的登录请求需要修改：

```text
userName / userPwd / userPIN / userLoginMode
```

注册/初始化/越权/文件/命令测试也都要改包。现状没有：

- HTTP History；
- Repeater；
- Intruder；
- Cookie Jar；
- 请求/响应证据链。

结果：攻击链第 3~8 步全部在平台外，外部结果无法回填。

---

## 2. 操作会话（Operator Session）

### 2.1 定义

交互式请求不属于自动扫描 run，使用独立容器：

```json
{
  "id": "ops_...",
  "project_id": "prj_...",
  "scope_snapshot_id": "snp_...",
  "egress_profile_id": "egr_...",
  "operator": "alice",
  "name": "61.210 登录测试",
  "mode": "repeater|intruder|browse",
  "status": "active|paused|closed",
  "auth_profile_id": "aut_...",
  "role_key": "role_a",
  "limits": {"qps": 2, "max_requests": 200, "max_duration_s": 3600},
  "approval_id": "apv_...",
  "started_at": "2026-12-14T18:00:00Z",
  "ended_at": null
}
```

规则：

- 创建会话必须选择项目、最新范围快照、出口；
- 会话继承范围/出口/fail-closed，不允许另开直连；
- 所有请求写 `http_exchange`，带 `operator_session_id`；
- 关闭会话后不可再发请求；历史保留；
- 会话不计入扫描覆盖率，但可关联到 run/发现/报告；
- 项目级 kill switch 可关闭全部会话。

### 2.2 与 run 的关系

| 容器 | 用途 | 状态机 | 是否自动执行 |
| --- | --- | --- | --- |
| `pentest_run` | 自动扫描/复测/报告 | queued/running/... | 是 |
| `pentest_operator_session` | 人工交互/Repeater/Intruder | active/paused/closed | 否，按人操作 |

两者共享：范围快照、Transport、出口、证据、审计、限速。
不把交互会话塞进 run，避免污染扫描统计与状态机。

---

## 3. HTTP Exchange

### 3.1 数据

每次请求/响应落一条：

```json
{
  "id": "exc_...",
  "project_id": "prj_...",
  "operator_session_id": "ops_...",
  "run_id": "",
  "auth_session_id": "ses_...",
  "role_key": "role_a",
  "method": "POST",
  "url": "https://10.100.61.210/login/login",
  "request": {
    "headers": {"Content-Type": "application/json", "AuthToken": "••••"},
    "body_inline": "{\"userName\":\"••••\",\"userPwd\":\"••••\"}",
    "body_artifact_id": "",
    "body_sha256": "...",
    "content_type": "application/json"
  },
  "response": {
    "status": 200,
    "headers": {"Content-Type": "application/json"},
    "body_inline": "{\"code\":0,\"token\":\"••••\"}",
    "body_artifact_id": "",
    "body_sha256": "...",
    "length": 128
  },
  "timing_ms": 320,
  "source": "history|repeater|intruder|crawler|import",
  "parent_exchange_id": "",
  "replay_of": "",
  "in_scope": true,
  "approval_id": "",
  "error": "",
  "created_at": "..."
}
```

存储策略：

- ≤64KB 正文内联；>64KB 或二进制存 artifact，DB 只存引用/哈希；
- 请求/响应头脱敏：`Cookie/Authorization/AuthToken/Set-Cookie` 值掩码；
- 保留原始哈希用于证据/复盘；
- 删除会话不删除 exchange（审计保留），按保留策略清理。

### 3.2 采集来源

- 认证爬虫（`05`）；
- Repeater/Intruder；
- 登录宏（`03`）；
- MITM 流量（可选导入）；
- HAR/curl/Burp 导入（`02`/`06`）。

所有来源统一进 History，按来源/角色/状态筛选。

---

## 4. 工作台 UI

路由：`/pentest/workbench?project_id=...&session_id=...`

```text
┌ 左：History ─────────┬ 中：Request / Response ──────────────┬ 右：详情 ─────┐
│ 筛选：主机 状态 角色  │ [Raw] [Form] [JSON] [Multipart]       │ 概览/时间     │
│ 来源 关键字           │ Method URL                            │ 角色/出口     │
│ ─────────────────    │ Headers                               │ 范围校验      │
│ 200 GET /login/...   │ Body                                  │ 证据/哈希     │
│ 200 GET /login/...   │ [发送 Ctrl+Enter] [保存] [发送到...]   │ 关联发现/用例 │
│ 200 POST /login/...  │ ─────────────────────────────────────  │ 审批/审计     │
│ 403 GET /mainPage... │ Response: [Raw][Headers][Preview][Diff]│               │
│ ...                  │ status / time / length                 │               │
└──────────────────────┴────────────────────────────────────────┴───────────────┘
```

### 4.1 History

列：时间、方法、URL、状态、长度、耗时、来源、角色、是否在范围。
筛选：项目、主机、状态、方法、来源、角色、关键字、时间。
操作：查看、重放、发送到 Repeater/Intruder、保存为发现、导出 HAR/curl、复制 URL。
空态：

```text
还没有请求。
从认证面“测试一次登录”、Repeater 发送，或导入 HAR 开始。
[导入 HAR] [打开认证面]
```

### 4.2 Repeater

- 编辑器：Raw / Form / JSON / Multipart 四种视图；切换不丢数据；
- 支持二进制/大 body：上传文件或从 exchange 复制；
- 发送前显示：目标是否在范围、出口、角色、审批、预计请求数；
- 发送后：状态/头/正文/耗时；与上一次/基线做 diff；
- 自动跟随重定向可开关；Cookie Jar 可开关；
- 支持“发送并保存为发现”“发送到 Intruder”“复制为 curl”；
- 快捷键：Ctrl+Enter 发送，Ctrl+S 保存；
- 错误：范围/出口/审批/网络/超时，给原因与动作。

### 4.3 响应查看

- Raw：原始头+正文；
- Headers：表格；
- Preview：HTML 渲染（禁用脚本/外链）、JSON 树、图片；
- Diff：与选定 exchange 对比（状态/头/长度/正文），忽略时间戳/随机数可配置；
- 大响应：截断 + 下载 artifact；高亮匹配关键字；
- 不自动执行响应中的 JS。

### 4.4 Intruder-lite

```text
目标请求：POST /login/login
位置：userPwd（JSON body）
攻击类型：Sniper / Battering Ram / Pitchfork / Cluster Bomb
Payload：内置小字典 / 自定义 / 从文件导入
限制：并发 1、延迟 1s、最大 20 次、锁定即停、管理员账号排除
[预览请求数] [开始] [停止]
```

规则：

- 位置用 `§...§` 标记；支持 query/body/header/path；
- 攻击类型：
  - Sniper：单参数逐个；
  - Battering Ram：所有位置同一 payload；
  - Pitchfork：多字典按行并行；
  - Cluster Bomb：笛卡尔积；
- 结果表：序号、payload（脱敏）、状态、长度、耗时、匹配、错误；
- 停止条件：达到最大请求数/时长、429/403 激增、锁定关键字、WAF 页面、手动停止；
- 必须绑定 `lock_policy` 与审批；默认最大 20 次，超过需审批；
- 不做自动“成功判定”，由人看响应/保存发现。

---

## 5. Cookie Jar 与角色绑定

- 每个 `auth_session` 一个 jar；
- 响应 `Set-Cookie` 自动更新（可关）；
- 请求可选择“使用角色 anon/role_a/role_b/admin”或“不使用会话”；
- 工作台顶部显示当前角色/会话/出口，避免用错；
- 会话过期时提示“刷新/重登”，不静默继续；
- 手填 Cookie 的会话也可绑定，但提示“无法自动刷新”。

---

## 6. HTTP/2、WebSocket、gRPC

| 协议 | P0 | P1 | 说明 |
| --- | --- | --- | --- |
| HTTP/1.1 | 完整 | — | 原始/表单/JSON/multipart |
| HTTP/2 | 查看 + 重放 | 帧详情 | 复用 Transport |
| WebSocket | 查看握手/消息 | 重放/改帧 | 消息列表/时间序 |
| gRPC | 查看调用 | 重放/改 protobuf | 复用 descriptor |

P0 至少保证 HTTP/2 请求可查看/重放；WS/gRPC 先只读，避免承诺过度。

---

## 7. 从请求到发现

工作台右侧“保存为发现”：

```text
标题（自动：POST /login/login 响应差异）
严重度（人工）
类别（认证/越权/文件/注入/...）
位置（method/url/参数）
证据（当前 exchange 自动关联 + 可选截图/附件）
状态（未验证/确认）
[保存并打开发现] [保存并继续]
```

规则：

- 自动生成 `origin=manual`、`origin_ref_id=exchange.id`；
- 证据只引用 exchange/artifact，不复制明文；
- 同一 exchange 可生成多条发现（不同问题），但需不同标题/位置；
- 保存后进入 stage1 生命周期（确认/误报/修复/复测）。

---

## 8. 护栏与限制

| 项 | 规则 |
| --- | --- |
| 范围 | 每个请求发送前 `guard.MatchURL`；越界拒绝并记录 |
| 出口 | 只能用会话/项目的出口；非直连必须授权；fail-closed |
| 审批 | 凭据攻击/上传/命令/SSRF/破坏性动作需 approval |
| 锁定 | Intruder 绑定 lock_policy；命中即停 |
| 限速 | 每主机 QPS/并发；默认 2 QPS、并发 1 |
| 预算 | 每会话最大请求数/时长；超限停止 |
| 熔断 | 429/403 激增、5xx、WAF、超时 → 暂停会话 |
| 停止 | 会话级/项目级 kill switch |
| 脱敏 | 请求/响应头/正文按规则掩码；下载需权限 |
| 审计 | 操作人/IP/UA/角色/审批/请求哈希/结果 |

---

## 9. 数据模型

### 9.1 `pentest_operator_session`

| 字段 | 说明 |
| --- | --- |
| `id/project_id` | |
| `scope_snapshot_id/egress_profile_id` | 固化 |
| `operator/name/mode/status` | |
| `auth_profile_id/role_key` | 默认会话 |
| `limits_json` | qps/max_requests/max_duration |
| `approval_id` | 高风险 |
| `started_at/ended_at` | |
| `stop_reason` | |

### 9.2 `pentest_http_exchange`

字段见 §3.1；索引：

```sql
(run_id, created_at)
(operator_session_id, created_at)
(project_id, created_at)
(url_hash, created_at)
```

### 9.3 `pentest_intruder_job`

| 字段 | 说明 |
| --- | --- |
| `id/project_id/operator_session_id` | |
| `base_exchange_id` | 模板请求 |
| `positions_json` | 位置 |
| `attack_type` | sniper/ram/pitchfork/cluster |
| `payloads_json` | 字典/文件引用 |
| `limits_json` | 并发/延迟/最大请求/停止条件 |
| `status` | queued/running/stopped/done/failed |
| `stop_reason` | |
| `approval_id` | |
| `created_by/created_at` | |

### 9.4 `pentest_intruder_result`

`job_id/seq/payload_hash/status/length/timing/matched/exchange_id/error`；payload 明文不落库（只存哈希/掩码）。

---

## 10. 接口

```http
POST /api/v1/pentest/projects/:id/operator-sessions
GET  /api/v1/pentest/operator-sessions/:id
POST /api/v1/pentest/operator-sessions/:id/close
POST /api/v1/pentest/operator-sessions/:id/pause
POST /api/v1/pentest/operator-sessions/:id/resume

GET  /api/v1/pentest/exchanges
GET  /api/v1/pentest/exchanges/:id
POST /api/v1/pentest/exchanges/:id/replay
GET  /api/v1/pentest/exchanges/:id/curl
GET  /api/v1/pentest/exchanges/:id/har

POST /api/v1/pentest/repeater/send
POST /api/v1/pentest/intruder/jobs
GET  /api/v1/pentest/intruder/jobs/:id
POST /api/v1/pentest/intruder/jobs/:id/stop
GET  /api/v1/pentest/intruder/jobs/:id/results
```

`repeater/send` 请求：

```json
{
  "operator_session_id": "ops_...",
  "auth_session_id": "ses_...",
  "method": "POST",
  "url": "https://10.100.61.210/login/login",
  "headers": {"Content-Type": "application/json"},
  "body": "{\"userName\":\"...\"}",
  "follow_redirects": false,
  "save": true
}
```

响应包含 `exchange_id` + 完整响应（按权限脱敏）。

---

## 11. 61.210 验收

| 项 | 期望 |
| --- | --- |
| History | 看到 `getPublicKey`、`getRandomNumber`、`login` 三个请求 |
| Repeater | 修改 `userName/userPwd/userPIN` 重发，响应可对比 |
| 登录 | 用测试账号成功时能保存 token 到会话 |
| 锁定 | Intruder 达到 1 次/锁定提示即停 |
| 保存发现 | 能把登录请求保存为“认证测试”发现 |
| 范围 | 改 URL 到 8.8.8.8 被拒绝 |
| 证据 | 请求/响应/角色/时间/耗时齐全，敏感值脱敏 |

---

## 12. 验收清单

- [ ] 所有手工请求有操作会话与范围校验；
- [ ] History 可按项目/主机/状态/来源/角色筛选；
- [ ] Repeater 支持 raw/form/JSON/multipart 与 diff；
- [ ] Intruder 支持四种攻击类型、限速、锁定熔断、审批；
- [ ] Cookie Jar/角色绑定可见、可切换；
- [ ] 从 exchange 一键生成手工发现；
- [ ] 大响应/二进制走 artifact，不塞 DB；
- [ ] kill switch 能立即停止会话与任务；
- [ ] 全链路无明文凭据。
