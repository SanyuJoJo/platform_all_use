# 05 API 资产化与越权矩阵 / IDOR 验证

> 对应：建议 2（AuthCrawl → AuthzMatrix / IDOR）、P1-7、OWASP API Security Top 10 2023：API1 BOLA、API3 BOPLA、API5 BFLA、API2 认证失效。
> 现状：`stage2_access_auto.go:42-160` 已能对 API 清单做 anon + active 凭证的 GET 对比，但仅 GET、判定仅状态/长度、只自动建 `anon_access` 疑似发现，缺少横向/纵向/属性级、归一化 diff、证据与误报控制；实测 61.210 无会话时 `access_results=0`。

---

## 1. 设计目标

1. **矩阵可解释**：同一请求快照在 anon / role_a / role_b / role_admin（可选更多角色）下发送，输出每个单元的状态/长度/hash/归一化差异/verdict/置信度/证据 exchange。
2. **覆盖越权类型**：
   - 垂直越权（BFLA / function-level）：低权访问高权接口（管理/系统设置/敏感导出/危险动作只读）；
   - 水平越权（BOLA / IDOR）：同角色/跨角色用他人资源 ID 读取本应不可见的对象；
   - 属性级越权（BOPLA）：低权响应返回不应暴露的字段（密码哈希、token、证件号、内部配置等）；
   - 认证失效/匿名访问（API2）：声明需登录或路径敏感的接口匿名 2xx；
   - 不能判定的情况明确 `inconclusive/needs_human`，不硬判漏洞。
3. **自动化默认只读**：GET/HEAD（和白名单内“安全读”POST 查询）；写方法不主动跨角色发送，除非审批 + 无害 payload。
4. **证据可复盘**：每个请求落 exchange（含 role_key），矩阵行汇总 evidence_ids；报告/UI 可下钻；可对矩阵跑复测对比结论变化。
5. **防误报/防放大**：请求预算、抽样、QPS、锁定、会话过期即停、429/403 突增熔断、自动建发现只限高置信规则且为 suspected/needs_human。

---

## 2. 输入：从 API 清单生成矩阵用例

### 2.1 用例来源

- 爬取/导入得到的 `pentest_api_spec`（见 `04 §6`）按风险优先级排序：
  - 有 `has_id_param`（path/query/body 的 `id/uid/userId/orderId/fileName/...`）→ IDOR 候选；
  - `admin_path`/`/systemManage|/admin|/manage|/config|/export|/download` → 垂直越权候选；
  - `file_download/upload/command_candidate/url_param/search_input` → 后续验证引擎候选（`06`），矩阵先做只读访问控制；
  - 未知/普通 GET 也可做匿名 vs 角色对比（确认认证要求）。
- 手工选择：UI 可从 API 清单勾选、按域/标签批量、或从 Repeater exchange 一键加入矩阵。
- 手工资源：复用 `pentest_resource`（`endpoint_id, resource_type, resource_id_raw/norm, owner_role`），IDOR 用。
- 无 API 清单时不自动 fuzz 路径（只允许手填 endpoint），避免目录爆破/放大。

### 2.2 方法白名单

| 方法 | 矩阵是否自动发 | 说明 |
| --- | --- | --- |
| GET / HEAD | 是（默认） | 只读 |
| OPTIONS | 可选 | 仅取 Allow/CORS，不算漏洞证据 |
| POST | 仅标记 `read_like` 且白名单（URL/参数/body 不含写语义词：`create|update|delete|set|edit|save|upload|import|reboot|reset|add|remove|power` 等）且项目显式允许才发；否则 `skipped(needs_approval)` | 61.210 的查询类 POST（如某些 getConfigInfo 若为 POST）需人工确认后加入白名单 |
| PUT/PATCH/DELETE | 否 | 仅显示候选，不自动发；需走验证引擎写类审批 |

- 用例生成时使用捕获/导入的请求样例（URL、query、headers、body）去除敏感头，保留参数结构；URL 模板中的 path 参数用资源样例或占位（不能把 `{id}` 原样发出去当有效请求，若无法填充则标记 `needs_input`）。

---

## 3. 多身份矩阵执行

### 3.1 身份集合

```json
{
  "project_id": "prj_...",
  "operator_session_id": "ops_...",
  "identities": [
    {"role_key": "anon", "kind": "anonymous"},
    {"role_key": "role_a", "auth_profile_id": "aut_...", "auth_session_id": "ses_..."},
    {"role_key": "role_b", "auth_profile_id": "aut_...", "auth_session_id": "ses_..."},
    {"role_key": "role_admin", "auth_profile_id": "aut_...", "session_id": "ses_..."}
  ],
  "api_ids": ["api_..."],
  "filters": {"domain_group": ["/mainPage"], "risk_tags": ["has_id_param"]},
  "max_requests": 500,
  "options": {"include_anon": true, "allow_read_like_post": false, "normalize_json": true}
}
```

- 角色至少要有 anon + 1 个 active 会话才是完整矩阵；仅 anon 时只输出 `auth_required` 探测；仅一个角色时不做横向断言（标注 `no_second_role` 覆盖缺口）。
- 会话健康：Job 开始前对每个 identity 做一次 `verify`/轻量探测（`02 §4.2`）；任一所需角色过期 → Job `stopped(session_expired)` 并写 chain gap/blocker，不用 anon 顶替。
- 顺序：按 API 用例外层循环，内层按角色依次发送（同一时刻一个请求，限速/QPS 用项目配置；矩阵并发默认 1~2），保证同一时刻目标压力可控；每个角色请求使用同一请求模板但独立 headers（注入各自会话）与同一 cookie jar 语义。
- 中间失败记录：某角色请求 error 不阻塞其他角色，结果标 error，verdict `inconclusive`。

### 3.2 响应归一化与比较

比较维度（均记录原始与归一化值）：

1. **状态码**：精确 + 类别（2xx/3xx/4xx/5xx）；401/403→302 登录跳转视同拒绝（需识别登录重定向）。
2. **长度/大小**：`len`、压缩前/后？仅内容长度；差异百分比阈值。
3. **正文哈希**：原始 SHA256 + **归一化哈希**（见下）。
4. **JSON 结构差异**：字段路径集合、类型、值变化；区分“动态字段”和“业务字段”。
5. **文本相似度**：对 HTML/文本，去标签/空白后 simhash/分片相似度（用于登录页 vs 数据页、fallback 判定）。
6. **敏感标记/数据特征**：响应中出现当前角色明显不应有的对象 ID、邮箱、手机号、配置项、文件内容特征等（用于 IDOR/BOPLA 增强）。
7. **错误/拒绝特征**：403 body、登录页标题/表单、统一错误页、WAF 拦截页、SPA fallback（与随机路径基线对比）。

**归一化规则**（避免时间戳/请求 ID 造成“差异”误判）：

- 移除/掩码动态值：ISO 时间、Unix 时间戳（10/13 位）、UUID、`requestId/traceId/csrf/nonce/timestamp` 字段、随机验证码、每次响应变化的计数器；
- 对 JSON：递归替换上述键的值为占位符，key 排序；数组保持顺序但可比较长度/元素模板；
- 对 HTML：去 script/style 动态片段、去 token/时间；保留标题/表单/主要文本；
- 对列表响应：区分“空列表/权限拒绝空列表”与“含他人数据”：若两者都 200 且空，不一定越权；结合内容/对象 ID 判断。

### 3.3 Verdict 分类与置信度

| verdict | 条件（示例） | 置信度 | 自动动作 |
| --- | --- | --- | --- |
| `auth_required_missing` / `anon_access` | 无 `auth_required=required` 依据时仅标 `anon_2xx`（信息）；若该 API 在角色访问时返回数据而 anon 也在**无会话**下返回等价业务数据（非登录页/空壳/公开配置），且路径/标签非公开接口 → `suspected` | 中/高（需规则） | 建 `needs_human` 疑似发现（去重） |
| `vertical_escalation_suspected` | role_a（低权或普通角色）访问 `admin_path`/管理/系统设置/敏感导出接口返回 2xx 且响应非空/非错误页，而 role_admin 返回同类数据或该路径在业务语义上高权；或 anon/低权与高权响应结构等价 | 中（路径敏感）/高（若 role_a 获得 admin 专属字段/写操作回执，只读请求） | `suspected`（needs_human） |
| `horizontal_escalation_suspected`（BOLA/IDOR 矩阵侧） | role_a 与 role_b 请求同一资源 URL/参数（该资源属于 role_b，见资源归属）→ role_a 返回 2xx 且包含资源归属标记/与 role_b 相同业务内容 → 高；仅响应长度/结构相似但无归属证据 → 中/低 | 高/中 | `suspected`/`needs_human`；高置信可标 `confirmed` 仅当资源归属+内容匹配双证据（默认仍建议人工复核） |
| `bopla_exposure_suspected` | 低权/anon 响应出现高权响应才有的敏感字段集合或全局敏感字段模式（passwordHash/token/idCard/bankCard/internalConfig 等）且非占位/自身字段 | 中 | `needs_human`（附字段路径与掩码值） |
| `no_difference` / `consistent` | 低权与高权等价且符合公开/自身数据预期 | — | 不建 finding |
| `both_denied` / `public` | 所有人 401/403 或所有人公开数据 | — | 仅记录覆盖 |
| `inconclusive` | 请求失败、WAF、验证码、fallback、无法识别登录页、字段全动态 | — | 记录原因，不建 finding |
| `skipped` | 方法不允许/无参数填充/未授权审批/会话缺失 | — | 覆盖缺口 |

**关键防误报**：
- anon 访问公开接口（登录公钥、随机数、版权、静态页）不叫越权：需要 API 元数据（`auth_required`/来源）或响应内容与登录后差异证明；登录后才有数据而 anon 得到登录页/403 是正常。
- 角色 A/B 各自返回不同“自己的资料”不能判横向；必须证明 A 取到了 B 的资源（ID 匹配/唯一标记/资源拥有者字段）。
- 不同角色菜单不同导致 JSON 字段略有差异，不判越权；字段风险仅对敏感字段或高权专属字段。
- fallback/软 404 响应必须先识别并排除（与随机路径基线比对/内容类型/标题）。
- 429/5xx/WAF 阻断页 → `inconclusive`。

### 3.4 自动创建发现规则

- 默认每个 `(project, api_spec_id, verdict_family)` 至多 1 条疑似发现；合并证据与出现次数；重复运行只更新观测/证据不重复创建。
- finding 字段：标题（含方法+路径+类型，如“疑似水平越权：GET /xxx 可读取他人资源”）、severity 建议（越权通常 high/medium，按数据敏感度/是否写）、CWE（CWE-639 IDOR、CWE-285/862 授权缺失、CWE-213 敏感信息暴露）、`status=needs_human`（或证据完备时 `suspected` 由人工确认；平台现有模型无 suspected finding 状态时用 `needs_human` + `confidence=high` 文案）、evidence：exchange ids（多角色对照）、api spec id、diff 摘要（不泄露敏感完整值）、remediation。
- 审批/权限：矩阵运行需 `pentest:access:run` 与项目成员写权限（遵循现有 project guard）；自动建发现需 `pentest:finding:create` 对应权限/系统内置 actor `system:authz` 并在审计记录。

---

## 4. IDOR / BOLA 深入验证

矩阵发现 ID 型接口后，可运行 `idor_probe` Job（也可手工触发单点）：

### 4.1 资源收集

- 来源：
  1. 既有 `pentest_resource` 手工/自动资源；
  2. 从 role_b/role_admin 的矩阵响应中提取对象 ID（JSON 字段名匹配 `id,uid,userId,orderId,fileId,fileName,certId,recordId,reportId` 等；只记录掩码示例与类型）；
  3. 从 URL/请求参数模板取已验证的 ID 样例（来自 HAR/真实 exchange）；
  4. 由操作员在 UI 指定“A 的资源 ID 列表/范围”。
- 归一化/分类：纯数字（长度/范围/步长）、UUID、十六进制/哈希、字符串（文件名/路径/编码 Base64）。不自动遍历大范围。

### 4.2 请求变换（有界、只读）

- 对每个候选参数位置（path/query/header 不常用/body JSON/form）替换资源 ID：
  - 数字：`id±1`（最多 3 个邻近值）、保留位数补零；若资源已知范围则用已知相邻 ID；
  - 字符串/文件名：用 B 的资源值替换；路径穿越变体仅用于路径类参数（由 Probe 引擎执行，不混入 IDOR 基础）；
  - Base64/编码 ID：解码→变换→编码（仅在可识别且平台确认解码成功时）；
  - UUID：不做随机枚举（不可行且噪声），仅使用 B 的已知 UUID 替换（真正的跨用户访问测试）；
  - JSON body：仅当方法为 read-like POST 且批准；默认只测 GET。
- 预算：每 API ≤10 个变体、总请求 ≤200（可配）、QPS 按项目、每个变体对比基线与 role_b 参照响应；命中/429/403 激增即停。

### 4.3 判定

请求方身份固定为低权 `role_a`（或匿名若目标本应公开受限），资源拥有者 `role_b`；若：

1. `role_a` 请求使用 B 的资源 ID 返回 2xx（非 fallback/错误页），且
2. 响应归一化内容与 `role_b` 取同一资源的响应**高相似**（字段结构匹配 + 关键业务字段匹配，且不含自身账号信息冲突），或包含 B 的唯一标记（marker/owner id/邮箱/文件名/内容片段），
→ 高置信 `horizontal_escalation`；创建 `needs_human` 或 `confirmed`（若 marker 匹配且无歧义可标高置信，默认 `needs_human` 等待人工点击确认，符合平台“自动发现需复核”原则）。
否则仅记录差异 `inconclusive`。

- 同时对已确认的 IDOR 提供复测：同样请求快照，比对返回是否 403/登录页/空 → `resolved`/`persisting`。

---

## 5. BOPLA（属性级越权/过度暴露）

只读检测（不发送写请求，不做 mass assignment 注入）：

- 收集高权（role_admin）响应字段集合 vs 低权（role_a/anon，若允许）响应字段集合；提取敏感字段名模式：
  `password|passwd|pwd|hash|salt|token|secret|apiKey|privateKey|idCard|身份证|phone|mobile|bank|cardNo|address|salary|internal|config|ssh|license|session` 等；
- 同一 endpoint 不同角色响应中，低权响应出现高权专属敏感字段（非当前用户自身字段）或明显隐藏字段（如 `passwordHash` 非空）→ `bopla_exposure_suspected`；
- 字段值必须掩码/仅显示存在性与前 3 位/长度，不把敏感明文写入 finding/报告/日志；
- 泛滥字段（如 `id`、`name`、`createdAt`）不纳入；公共配置字段需人工确认；
- 与 API3:2023 对应；误报由人工复核。

---

## 6. 矩阵结果模型与 UI

### 6.1 数据模型（详见 `11`）

- `pentest_authz_run`：`id, project_id, job_id, operator_session_id, identities_json, filters_json, total_cases, sent_requests, status, stop_reason, summary_json, created_by, created_at`。
- `pentest_authz_case`：`id, run_id, api_spec_id, method, url, request_snapshot_json(脱敏), identity_results_json(role→{status,length,body_sha256,norm_sha256,error,exchange_id}), verdict, confidence, diff_json(归一化差异摘要), finding_id?, created_at`。
- `pentest_idor_case`（或复用 probe_result）：`run_id, api_spec_id, param, original_id_masked, variant_kind, owner_role, requester_role, status, similarity, marker_matched, verdict, exchange_ids, created_at`。

### 6.2 可视化（复用 stage4 M2 越权工作台）

- 三视角矩阵：行=API（方法+路径），列=anon/role_a/role_b/role_admin；单元格=状态码+长度+verdict 色；点击展开 diff/证据。
- 概览：按类型（anon_access/vertical/horizontal/bopla/inconclusive）计数、风险接口 TopN、域分组；覆盖缺口（无角色会话/未执行方法/会话过期）。
- 详情抽屉：请求快照、每个角色响应摘要（≤1KB 预览 + artifact 链接）、差异字段、对应 finding 链接、人工复核按钮。
- 导出：CSV/JSON（脱敏）；报告章节（`12`）。
- 复测对比：两次 run 的 verdict/状态变化（沿用 M2 对比模型扩展 verdict 变化）。

### 6.3 公平与性能

- 1000 个 API × 3 角色的 2QPS 会很久：默认按优先级抽样（最高 200 API / 500 请求，可调），并在 run 摘要显示 `sampled/truncated/skipped` 数量与原因（覆盖不能假装全量）。
- 请求去重（相同 method+url+identity 在一次 run 内只发一次）；URL 规范化后去重；失败重试仅限网络层一次。
- 矩阵结果的自动发现最多每 run 20 条（其余汇总在矩阵行/导出，避免发现爆炸），可配置。

---

## 7. API 契约摘要

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `POST` | `/projects/:id/authz/runs` | 创建矩阵 Job；body 见 §3.1；返回 202 job_id |
| `GET` | `/projects/:id/authz/runs` | 列表（分页/状态） |
| `GET` | `/authz/runs/:run_id` | 摘要+统计+身份/覆盖 |
| `GET` | `/authz/runs/:run_id/cases?verdict=&domain_group=&min_confidence=&limit=&offset=` | 矩阵行（摘要化，不内联大正文） |
| `GET` | `/authz/cases/:case_id` | 单 case 详情 + identity 证据 exchange/artifact |
| `POST` | `/projects/:id/authz/idor-runs` | 创建 IDOR Job（基于 api_specs/resource/资源来源） |
| `GET` | `/authz/idor-runs/:id` | IDOR 结果与证据 |
| `POST` | `/authz/runs/:run_id/retest` | 生成复测 Job/对比 |
| `POST` | `/authz/runs/:run_id/export?format=csv|json` | 导出（脱敏，走现有导出权限） |
| `POST` | `/api-specs/:id/authz-required`（已有 MarkAPIAuth 兼容） | 人工标记 `auth_required` 并记审计 |

权限：沿用 `pentest:project:view`（读）、项目成员/`pentest:access:run`（执行）、`pentest:finding:review`（复核发现）、导出走现有 `pentest:export:view/manage`。跨项目隔离由现有 project guard 中间件强制。

---

## 8. 测试与验收（详见 `13`）

1. **归一化 diff 单测**：动态字段（时间/UUID/requestId）不产生差异；JSON 嵌套/数组/空列表；HTML 去动态；登录页识别；fallback 排除。
2. **靶场**（Juice Shop/WebGoat/自建 Nest/Flask API）：内置故意 BOLA（用户 A/B 订单/文件）、BFLA（普通用户访问 /admin）、BOPLA（返回 passwordHash）；矩阵应准确产生对应 verdict/疑似发现，证据 exchange role_key 正确；公开接口不误报。
3. **61.210**（有/无测试账号）：
   - 无会话：只做 anon 探测，标记认证后未覆盖；不产生越权误报；
   - 导入测试账号后：anon vs role_a 对 `/mainPage/*`/`/systemManage/*` 等输出矩阵；如出现 2xx 差异按规则标疑似/待人工；证据落库；报告显示矩阵覆盖与未覆盖。
4. **IDOR**：A 用 B 资源 ID 命中 → 高置信/疑似 + marker 证据；B 资源越权但 A 无权限返回 403 → 不误判；429/403 突增熔断；最大请求数/变体数生效。
5. **会话失效停止**：中途吊销会话 → Job `stopped(session_expired)`，后续不再发包。
6. **预算/抽样**：超 max_requests 时 `partial/truncated` 明示，不静默截断。
7. **SQLite/PG**：run/case 批量写入/查询分页一致。
