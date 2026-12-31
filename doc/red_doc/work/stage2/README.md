# Stage 2 改造进度（work/stage2）

> 依据：`doc/red_doc/test/stage2/` 二次验收（3.7/10）与 `doc/red_doc/design/stage2/` 设计。
> 第一轮落地：A0 止血 + A1 认证面最小闭环 + A2 请求工作台/手工发现核心。

---

## 1. 当前状态

| 切片 | 状态 | 说明 |
| --- | --- | --- |
| A0 止血与引导 | 完成 | Quick Start、项目下一步、方案卡片、手工发现入口 |
| A1 认证测试闭环 | 部分完成 | 认证面主动抓取/JS、登录宏（RSA）、会话、锁定保护、角色会话 |
| A2 请求工作台 | 完成 | 操作会话、History、Repeater、Intruder-lite、导入、diff/复测、复盘包 |
| A3 深度能力 | 部分 | JWT 分析、只读 POC、WSTG 用例生成；文件/命令/SSRF/XXE 未自动执行 |
| A4 企业长尾 | 未开始 | POC UI、协作、知识库、出口轮换 |

详细逐项对照见 `doc/red_doc/work/stage2/02-功能完成明细.md`。  
61.210 目标级验收见 `doc/red_doc/work/stage2/03-61.210目标级验收.md`。

---

## 2. 已落地

### 2.1 数据模型

新增：

- `pentest_auth_surface`：登录/注册/SSO/UKey/init/logout 认证面；
- `pentest_api_spec`：API 清单；
- `pentest_operator_session`：人工操作会话；
- `pentest_http_exchange`：统一请求/响应交换；
- `pentest_login_attempt`：登录尝试（脱敏）；
- `pentest_lock_state`：锁定/冷却状态。

扩展：

- `pentest_finding`：`is_manual/cvss_vector/impact/references_json/created_by/severity_source/evidence_count`；
- `pentest_finding_evidence`：`exchange_id/caption/redacted/created_by`。

迁移：

- `00067_pentest_stage2_workbench.sql`；
- PostgreSQL 方言目录同步生成并验证到版本 67。

### 2.2 认证面 / API 清单

- `POST /projects/:id/auth-surface/scan`
  - 从已有资产/入口识别 login/register/reset/sso/ukey/init/logout；
  - 同步生成 API 清单（非 GET、/api/、带参数入口）。
- `GET /projects/:id/auth-surface`
- `POST /auth-surface/:id/confirm`
- `GET /projects/:id/api-inventory`
- `POST /api-inventory/:id/auth-required`

前端：

- 认证与越权页新增“认证面”页签；
- 扫描按钮、认证面表、API 清单表、确认操作。

### 2.3 请求工作台

- `POST /projects/:id/operator-sessions`
- `GET /operator-sessions/:id`
- `POST /operator-sessions/:id/close`
- `GET /exchanges`
- `GET /exchanges/:id`
- `POST /exchanges/:id/replay`
- `POST /repeater/send`

行为：

- 操作会话固化范围快照/出口；非直连出口必须已授权；
- 每个请求发送前 `guard.MatchURL`；越界拒绝并落 exchange；
- 请求/响应落 `http_exchange`；
- ≤64KB 内联，大 body 存 artifact；
- Cookie/Authorization/Token/password 头与 JSON/form 字段脱敏；
- 锁定状态为 locked/cooldown 时阻止请求；
- 会话请求预算 200；
- 前端 `/pentest/workbench`：
  - 历史列表；
  - Repeater 编辑器（method/URL/headers/body）；
  - 响应状态/头/正文；
  - Ctrl+Enter 发送；
  - 复制 curl。

### 2.4 登录宏 / 会话 / 锁定保护

- `PENTEST_SCAN_AUTH` 扩展：`flow_json/crypto_json/success_json/failure_json/captcha_json/lock_policy_json/source/last_test_status/last_test_error`
- `POST /auths/:id/login` 执行登录宏：
  - 支持 http / crypto / verify 步骤；
  - `rsa-jsencrypt`：base64 DER 公钥 + RSA PKCS#1 v1.5 + base64，兼容 JSEncrypt；
  - 支持 `$var` 变量与 `{{username}}{{random}}` 模板；
  - 登录步骤 URL 必须通过最新范围快照；
  - 非直连出口必须已授权；
  - 管理员账号默认阻断；
  - 锁定/冷却状态阻断；
  - 响应命中锁定/验证码立即停止并写锁定状态；
  - 成功保存加密 `pentest_auth_session`；工作台请求自动注入会话头。
- `PUT /auths/:id/flow` 保存登录宏。
- `GET /auth-sessions` / `POST /auths/auth-sessions/:id/disable`。
- 前端凭证表新增“登录”“登录宏”，支持高级流程 JSON、失败条件、锁定策略。
- 新增 `TestRSAJSEncryptAndClassify`：RSA 加密/解密、锁定/验证码/账号错分类。
- 实测：管理员账号登录返回 `admin_protected`，未向目标发包。

### 2.5 手工发现

- `POST /projects/:id/findings/manual`
- `POST /findings/:id/evidence`
- `POST /findings/:id/evidence/upload`
- `GET /findings/:id/evidence-chain`

行为：

- 必须选择项目与范围快照；
- URL 必须通过范围守卫；
- 默认状态 `needs_human`；
- 确认状态至少 1 项证据；
- 证据支持 exchange/artifact/note；
- 请求工作台“保存为发现”自动关联当前 exchange；
- 发现列表新增“新增发现”弹窗。

### 2.6 完整功能包（本轮新增）

- 认证面主动抓取：页面/JS bundle、软 404、登录/注册/SSO 入口；
- 外部导入：curl / 原始 HTTP / HAR / Postman / OpenAPI；
- 角色矩阵：anon + 已登录角色 GET 对比，anon 可访问自动生成疑似发现；
- WSTG 用例生成与状态流转；
- Intruder-lite：Sniper/Battering/Pitchfork/Cluster、匹配、QPS、429/5xx/锁定停止；
- kill switch / 项目 QPS；
- exchange diff / retest；
- 复盘包导出/导入（ZIP+manifest）；
- JWT 只读分析；
- 只读 POC（GET/HEAD + matcher）；
- 项目 next-steps / 授权书与测试账号状态；
- 指纹/CVE 提示、Cookie Jar、IDOR 只读探测、stage2 覆盖摘要；
- 审批页签、POC 弹窗、验证码输入重试、AES/SM2 适配器；
- 授权书上传、项目审计查询、报告 v2 与复盘包 hash 引用；
- 报告新增认证面/API/手工发现/锁定/测试账号章节与“0 发现语义”。

逐项状态见 `doc/red_doc/work/stage2/02-功能完成明细.md`。

---

## 3. 验收（当前）

| 项 | 结果 |
| --- | --- |
| `go test ./internal/pentest/...` | 通过（9.6s） |
| `vue-tsc --noEmit` | 通过 |
| `pnpm build` | 通过 |
| PostgreSQL 迁移 00001~00070 | 通过，123 张表，版本 70 |
| SQLite 迁移 00070 | 通过，版本 70 |
| 认证面抓取 | 实测 61.210：15 页 / 19 请求；认证面 11 个；软 404 未发现 |
| API 清单 | 实测清理后 12 个：`/index`、`/403`、`/503`、`/dist/js/*` 等 |
| Intruder | 实测 battering 2 条，exchange 落库 |
| 角色矩阵 | 实测返回 rows（GET 只读） |
| diff/retest | 实测状态 301 → 301，返回 before/after |
| 导入 | 实测 curl 导入为 1 条 exchange |
| JWT | 实测 alg=none + 长有效期提示 |
| 复盘包 | 实测生成 ZIP，`bnd_...` 与 artifact 落库 |
| 项目下一步/授权书 | 实测 PATCH `engagement-info`，next-steps 90%，测试账号 provided |
| kill switch | 实测开启/关闭项目控制成功 |
| 报告扩展 | 实测生成 `rpt_...`，HTML 含认证面/API/手工发现/0 发现语义/锁定章节 |
| 指纹/CVE | 实测 4 条指纹，返回风险提示 |
| IDOR 只读探测 | 实测 2 个 ID，返回状态/长度/差异 |
| POC | 实测 GET 首页，status matcher 命中 |
| stage2 覆盖 | 实测返回认证面 11、API 12、交换来源、用例、锁定与限制 |
| 只读 Probe | 实测 XSS payload 2 条，无命中，exchange 落库 |
| SSO 分析 | 实测 missing_state + external redirect_uri + OIDC scope |
| CSRF POC | 实测从 GET exchange 生成 HTML |
| 授权书/审计 | 实测上传授权书 artifact；审计返回 50 条 |
| 报告 v2 | 实测 `engagement-v2`，manifest/HTML 引用复盘包 |
| 浏览器走查 | 总览/项目详情/认证面/用例/审批/工作台无 Console error，无页面级横向溢出 |
| 61.210 目标级 | 认证面/SSO/Probe/IDOR/POC/指纹/Cookie 通过；登录宏被目标拒绝为“解密失败”，已停止尝试 |

> 说明：认证面/API 已从“静态分类”升级为“主动抓取 + 静态补充”；抓取结果仍受 JS 打包/路由复杂度限制，不把 0 条包装成“已测”。

> 61.210 目标级：认证面、SSO、Probe、IDOR、POC、指纹、Cookie 已实测；**登录宏到达 `/login/login` 但目标返回“账号/密码解密失败”**，已停止尝试避免锁定，详见 `03-61.210目标级验收.md`。

---

## 4. 未完成/限制（stage2 后续）

- A1：任意自定义 JS 函数；验证码截图-暂停-继续/OCR（当前为输入验证码后重试）；
- A2：History 大 body artifact 预览；HTTP/2/WS/gRPC 专用重放；
- A3：文件/命令/SSRF/XXE/SQLi/XSS/CSRF 自动执行器（当前只生成用例，避免默认破坏性行为）；
- RP：报告正文自动引用 bundle hash、独立认证测试模板；
- A4/P1/P2：SSO/SAML/OIDC、UKey/PKCS#11、AI 攻击路径、协作/知识库、外部集成、云/AD/OT；
- POC：已有只读执行器 + 工作台弹窗，尚无 YAML 模板库/导入。

---

## 5. 部署

本轮已在 `192.168.56.14` 完成：

- SQLite/PostgreSQL 迁移到版本 69；
- 后端 `go build` + `/opt/plats_tool/bin/restart.sh`；
- 前端 `pnpm build` 并替换 `frontend/deploy/main-app`；
- 健康检查 `http://127.0.0.1:8000/health` 200。
