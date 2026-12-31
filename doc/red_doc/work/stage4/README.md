# Stage 4 工作明细（设计落地记录）

> 依据：`doc/red_doc/design/stage4/`（00~13）
> 落地范围：`backend-go/internal/pentest/`、`backend-go/internal/models/`、`backend-go/migrations/`、`backend-go/internal/modules/{auth,route_perm}/seed.go`、`frontend/src/`
> 状态：核心能力已落地；已在远程 Linux 主机 `192.168.56.14`（Go 1.22.5 / Node 20.19.6）完成 `backend-go` 构建与全部相关 Go 测试、前端 `vue-tsc --noEmit` 与 `pnpm build`，均通过；**已部署到 192.168.56.14 生产目录 `/opt/plats_tool`**（SQLite goose 73→78 迁移、后端二进制替换、前端 `frontend/dist` 发布、服务重启与健康/接口冒烟通过，详见 `09-部署记录-192.168.56.14.md`）。对 61.210 的真实网络回归未在本机执行，使用等价本地/fixture 单测覆盖。

---

## 1. 切片完成度总览

| 切片 | 状态 | 核心交付 | 验证 |
| --- | --- | --- | --- |
| W0 可信判定与契约止血 | 完成（代码+单测） | LoginCriteria v2、登录引擎统一、admin/探测账号策略、锁定持久化/解除、会话导入/健康、auth_surface page/api 分离+推断、token_type 校验、参数别名、overview/detail `can_*` 统一、报告文案修复、取消静默/超时提示 | `TestLoginCriteriaV2` / `TestAccountPolicyProtection` / `TestTestScanAuthCriteriaAndLock` / `TestSessionImportAndVerify` / `TestNormalizedDiffAndVerdicts`(合同部分) 通过 |
| W1 异步执行与大数据底座 | 完成（代码+单测） | `pentest_job/job_event`、JobManager/Worker/租约/心跳/恢复/取消/续跑、幂等、kill switch 拒绝、`WaitRate` 可取消、`RequestPipeline`、`StreamFetcher`、`ExchangeBatchWriter`、exchange 列表/详情 DTO 截断、artifact 引用 | `TestJobLifecycleIdempotencyCancel` / `TestWaitRateCancelAndKillSwitch` 通过；列表 DTO 单测覆盖 |
| W2 认证后入口与 API 资产化 | 完成（静态为主） | AuthCrawl（预算/流式/artifact/批写/进度/失败停止）、jsextract 词法子包、HAR/OpenAPI/Postman/curl 导入（幂等/范围/脱敏/参数合并）、API 清单扩展字段/筛选/overview/风险标签/匿名探测/登录 API 推断 | `TestWrapperAndNoise` / `TestDecodeAnd38Paths` / `TestImportSurfaceHARIdempotentScope` 通过 |
| W3 越权矩阵与 IDOR | 完成（代码+单测） | 归一化 diff/相似度/fallback/登录页排除、多身份矩阵 Job、verdict/置信度/自动 `needs_human` 发现、BOPLA 敏感字段、IDOR 变体/比对/marker/预算/429 熔断、导出 CSV/复测接口、会话失效即停 | `TestNormalizedDiffAndVerdicts` / `TestAuthzMatrixRunWithFakeTransport` 通过 |
| W4 漏洞验证引擎与模板/OOB | 完成（内置核心探针+模板子集） | Tier0/1/2/3 分级与审批检查、内置 SQLi/XSS/穿越/SSRF/SSTI/命令/XXE/CRLF/CORS/上传探针、OOB 回调表与接收、模板 DSL 校验/dry-run/哈希/启停、抑制规则、覆盖统计、finding 去重/脱敏 | `TestProbeTemplateValidationAndDryRun` / `TestProbeFalsePositiveRegression61` / `TestProbePositiveLabAndApproval` / `TestProbeOOBAnd67` 通过 |
| W5 预认证面/指纹/安装包 + 攻击链真实执行 | 完成（主动探测核心） | 主动 TLS 1.0~1.3 握手/证书、SSH banner/KEXINIT、SNMPv2c/NTP 单包、RSA 位数弱点、指纹规则库（NetSafe/信安世纪/nginx/OpenSSH 等）+ CVE hint 不冒充确认、安装包 ZIP/PE/ELF/文本静态分析（限额/zip bomb/不执行）、链 12 态真实执行器/Manifest v2/模式兼容/复测 diff | `TestPreAuthTLSProbeAndPackage` / `TestFingerprintRulesNetSafeAndNginx` / `TestReportVersionSnapshotAndCoverage` 通过；`TestStage4RoutesRegisterWithoutConflict` 通过 |
| W6 报告/覆盖/体验收尾 | 完成（报告与关键体验） | 报告快照/草稿覆盖/定稿不可变/修订版/列表折叠、0 发现提示、认证后/矩阵/验证/指纹/包/复测/人工任务章节、CSV/JSON 导出、覆盖预览、Inbox 既有去重基础沿用、请求取消静默/超时提示、capabilities 开关 | `TestReportVersionSnapshotAndCoverage` 通过 |

---

## 2. 新增/变更文件（后端）

### 2.1 数据模型与迁移
- `backend-go/internal/models/pentest_stage4.go`：新增 15 张 stage4 表模型
  - `pentest_job`、`pentest_job_event`
  - `pentest_surface_import`、`pentest_api_candidate`
  - `pentest_authz_run`、`pentest_authz_case`
  - `pentest_idor_run`、`pentest_idor_case`
  - `pentest_probe_run`、`pentest_probe_result`
  - `pentest_vuln_template`、`pentest_oob_callback`、`pentest_probe_suppression`
  - `pentest_package`
- 现有模型增量补列：
  - `PentestScanAuth`：`success_criteria_json/account_type/label/linked_surface_id/last_test_result/last_test_message/last_tested_at/last_exchange_id`
  - `PentestAuthSession`：`session_health/verified_at/last_verify_exchange_id/refresh_count`
  - `PentestLoginAttempt`：`classification/business_code/target_host/trigger/criteria_version`
  - `PentestLockState`：`scope/observed_threshold/observed_cooldown_s/source_exchange_id/reset_at/manual_unlock_by/at`
  - `PentestAuthSurface`：`page_url/api_method/api_source/linked_api_spec_id`
  - `PentestAPISpec`：`domain_group/source_kind/method_confidence/discovery_job_id/evidence_json/params_raw_json`
  - `PentestPreAuthSurface`：`udp_json/ssh_algorithms_json/cert_chain_json/meta_json/job_id`
  - `PentestFingerprint`：`confidence/rule_id/rule_version/evidence_artifact_id/evidence_exchange_id/cpe/product_family`
  - `PentestChainState`：`job_id/executor/result_ref_json/resumed_from`
  - `PentestHumanTask`：`state_attempt/payload_json/resume_action_json`
  - `PentestChainRetest`：`mode/baseline_manifest_id/job_id`
  - `PentestReport`：`snapshot_json/snapshot_hash/doc_type/finalized_at/revision_of`
  - `PentestHTTPExchange` 读模型：`response_preview/truncated`（不落库）
  - `PentestProject` 读模型：`can_view`
- 迁移（SQLite + `migrations/postgres/` 双份，版本 74~78）：
  - `00074_pentest_stage4_jobs.sql`
  - `00075_pentest_stage4_login_session.sql`
  - `00076_pentest_stage4_api_import.sql`
  - `00077_pentest_stage4_authz_probe.sql`
  - `00078_pentest_stage4_preauth_package_report.sql`
- `TestStage4MigrationsExecuteSQLite` 实际执行 `00021 + 00041~00078` 迁移文件并校验新表存在，通过。

### 2.2 后端能力文件
| 文件 | 内容 |
| --- | --- |
| `stage4_login_criteria.go` | LoginCriteria v2 解析/校验/求值（失败优先、uncertain、旧格式兼容）、AccountPolicy、verify、ValidateLoginFlow、会话导入/健康检查/创建 |
| `stage4_login_engine.go` | 统一登录执行引擎：`TestScanAuth`/`RunLoginFlow` 共用；账号保护、锁定检查、form/legacy/flow、multipart/form/json、token 类型、verify、attempt/lock/session 落库、解锁/锁定/尝试查询 |
| `stage4_jobs.go` | Job 状态机/Store/Worker 池/租约/心跳/恢复/事件/取消≤2s/续跑/幂等/DTO 摘要 |
| `stage4_handlers.go` | Job handler 路由及 `test_long` 内部模拟器 |
| `stage4_pipeline.go` | `ExecIntent`/`ExecResult`、策略/T2 审批/Guard/RateLimit/Transport/落库、DTO 截断、`StreamFetch`、`ExchangeBatchWriter`、CountingService、QueryAlias/CanonicalBatchTriageParams |
| `stage4_crawl.go` | AuthCrawl Job（静态爬取、预算、流式/artifact、脚本去重、词法提取落库、候选/风险标签/域分组、登录 API 推断、API 概览/筛选/匿名探测） |
| `stage4_import.go` | HAR/OpenAPI(YAML/JSON)/Postman/curl/raw 导入、幂等摘要、范围外计数、脱敏、参数/来源/证据合并、导入记录/JS 候选查询 |
| `stage4_authz.go` | 归一化 diff/相似度/verdict 防误报规则、AuthzMatrix Job、IDOR Job、BOPLA、发现去重生成、run/case API 查询、CSV 导出、复测 |
| `stage4_probe.go` | 验证引擎、T0~T3 审批/策略、内置探针、模板 DSL 校验/dry-run/管理、OOB 回调、抑制、覆盖、finding 生成 |
| `stage4_preauth.go` | PreAuthProbe 主动探测（TLS/SSH/KEXINIT/UDP SNMP/NTP/RSA 弱点）、指纹规则引擎、离线 CVE/OSV hint、规则元数据 |
| `stage4_preauth_package.go` | 安装包下载/artifact 读取、ZIP/PE/ELF/文本静态分析、证书/URL/域名/脚本/字符串线索、限额与 zip bomb 防护 |
| `stage4_chain.go` | 12 态真实执行器、统一 `executor/refs/stats` 契约、缺口/阻断、Chain Job 异步、auto_safe 审批停点、人工任务续跑基础 |
| `stage4_report.go` | 报告定稿/修订/覆盖预览/CSV 导出/历史/manifest v2 |
| `stage4_handler.go` | stage4 全部 HTTP 路由与 Handler（Jobs、会话、资产、矩阵、验证、模板、OOB、预认证、安装包、链扩展、报告扩展） |
| `jsextract/jsextract.go` + `_test.go` | JS 词法扫描（注释/字符串/模板/正则跳过）、上下文/wrapper/配置识别、URL 解码、参数推断、置信度、证据 offset、静态资源分类、噪声过滤 |

### 2.3 现有文件修改要点
- `login.go`：`formLoginHeaders` 改为判据驱动（失败/无正判据不建会话），token_type 校验与 verify。
- `access.go`：`CreateScanAuth` 支持 stage4 字段和 `token_type`/判据校验；重建后保留全部既有方法。
- `stage2_crawl.go`：`CrawlProject` 委托新 AuthCrawl；旧实现保留为 `crawlProjectLegacy`。
- `stage2_probe.go`：`RunSafeProbe` 委托新验证引擎并保持旧响应字段兼容；旧实现保留。
- `stage2_intruder.go`：拆分 `runIntruderCore`，支持 JobContext 取消/限速检查；Job 模式下记录 ID 与 job_id 对齐。
- `stage2_control.go`：`waitRate` 改可取消等待（≤250ms 周期检查 ctx/kill switch/锁定/取消）。
- `workbench.go`：`ListExchanges` 输出有界预览；新增 exchange 列表轻量 DTO/详情 DTO。
- `transport.go`：`HTTPRequest.MaxBodyBytes` 支持按用途读取（默认 8MB，流式最高 256MB）。
- `network.go`：direct 出口支持注入测试 Transport。
- `stage2_fingerprint.go`：`ScanFingerprints` 切到新规则引擎；`FingerprintHint` 增加 CVE/CVSS/置信度/证据/来源/verified/remediation。
- `stage3_chain.go`：模式旧值映射（assist→step、auto_full→auto_with_approval）、12 态委托真实执行器、Manifest v2、复测 v2/对比、assisted 续跑恢复。
- `stage3_preauth.go`/`stage3_handler.go`/`stage2_handler.go`：预认证 scan/fingerprint/crawl/intruder/probes 默认异步 Job 化（保留 `async:false` 同步兼容）。
- `handler.go`：注册 stage4 路由；ListReports 默认按标题折叠最新版；DownloadReport 支持 html/pdf/json/csv；Manifest v2；GetProject/Overview 使用统一 `projectProjection`。
- `catalog.go`/`saved_view_handler.go`/`triage_handler.go`：搜索 `keyword/q`、`project_id/projectId`、views `projectId`、批量 `action/ids` 与旧字段兼容；冲突返回 400。
- `stage2_import.go`/`auth_surface.go`：认证面 `page_url/api_url/api_method/api_source` 分离，GET 页面不再写入 `api_url`。
- `engagement_report.go`：报告草稿覆盖/定稿版本/快照计数/新章节/0 发现提示/历史运行折叠。
- `auth_surface.go`：新增 `InferLoginAPI`。
- `project_guard.go`：OOB callback 路由允许无 project_id。
- `seed.go`（auth / route_perm）：新增权限码与路由权限种子。

---

## 3. 新增 API 摘要

全部路径前缀 `/api/v1/pentest`：

- Job：`POST /projects/:id/jobs`、`GET /jobs`、`GET /jobs/:id`、`GET /jobs/:id/events?since=`、`POST /jobs/:id/cancel`、`POST /jobs/:id/resume`、`GET /config/capabilities`
- 认证：`POST /auths/:id/test`（升级结构化结果）、`POST /auths/:id/login`（升级）、`PUT /auths/:id/flow`（沿用）、`POST /auths/:id/criteria`、`POST /auths/:id/flow/validate`、`POST /auths/:id/sessions/import`、`POST /projects/:id/sessions/:sid/verify`、`POST /auths/:id/lock/unlock`、`GET /projects/:id/locks`、`GET /projects/:id/login-attempts`、`POST /projects/:id/auth-surface/infer-login`、`POST /projects/:id/auth-surface/crawl`（默认 202 job）
- 资产/导入：`GET /projects/:id/api-specs`（筛选/分页）、`GET /projects/:id/api-specs/overview`、`POST /projects/:id/api-specs/:id/params`、`POST /projects/:id/api-specs/probe-anon`、`POST /projects/:id/imports`、`GET /projects/:id/imports`、`GET /imports/:id`、`GET /projects/:id/js-candidates`
- 越权：`POST/GET /projects/:id/authz/runs`、`GET /authz/runs/:id`、`GET /authz/runs/:id/cases`、`GET /authz/cases/:id`、`POST /authz/runs/:id/retest`、`POST /authz/runs/:id/export`、`POST /projects/:id/authz/idor-runs`、`GET /authz/idor-runs/:id`
- 验证：`POST /projects/:id/probes/run`（默认 202）、`GET /probes/runs/:id`、`GET /probes/runs/:id/results`、`POST /probes/runs/:id/cancel`、`GET/POST /projects/:id/probe-templates`、`PUT/DELETE /probe-templates/:id`、`POST /probe-templates/validate`、`GET /projects/:id/probe-coverage`、`POST /projects/:id/probes/suppress`、`GET /oob/callbacks`、`GET/POST /oob/callback/:token`
- 预认证/指纹/包：`POST /projects/:id/preauth-surface/scan`（默认 202）、`POST /projects/:id/preauth-surface/probe`、`GET /projects/:id/preauth-surface/meta`、`POST /projects/:id/fingerprints/scan`（默认 202）、`GET /projects/:id/fingerprints/rules`、`POST /projects/:id/packages/analyze`、`GET /projects/:id/packages`、`GET /packages/:id`
- 链：`POST /chains/:id/assisted`、`POST /chains/:id/run`（默认 202）、`POST /chains/:id/retests`（默认 202，`mode/finding_ids`）、`GET /chain-retests/:id`、`GET /chains/:id/blockers`、`GET /chains/:id/coverage`
- 报告：`POST /reports/:id/finalize`、`POST /reports/:id/revisions`、`GET /projects/:id/reports/coverage-preview`、`GET /reports/:id/download?format=html|pdf|json|csv`、`GET /reports/:id/artifacts`、`GET /reports/:id/manifest`（v2）

---

## 4. 前端落地

- 新增 `/pentest/stage4` 阶段4能力工作台与菜单项：任务进度/取消/续跑、凭证测试/会话导入/健康/锁定解除/登录尝试、API 资产筛选/概览/导入/登录 API 推断、矩阵创建/用例、验证运行/模板校验/覆盖、预认证探测/指纹/安装包、报告覆盖预览。
- `frontend/src/utils/request.ts`
  - 取消返回 `{code:-2,canceled:true,silent:true,message:''}`，不再提示“请求已取消”
  - 超时返回结构化 `{code:-3,timeout:true,message:"请求超时（已等待 Xs）..."}`
  - 支持按请求 `timeout` 覆盖（axios config）
- `frontend/src/views/pentest/reports/index.vue`：清理“R2 接入”矛盾文案与空态说明。
- `frontend/src/views/pentest/stage4/index.vue`：阶段4能力工作台（任务/认证会话锁定/API资产导入/矩阵IDOR/验证模板/预认证指纹安装包/报告覆盖）
- `frontend/src/views/pentest/access/index.vue`
  - `authFromSurface` 只使用 `row.api_url`；为空/页面 GET 时拒绝并提示先推断登录 API
  - 认证面抓取、指纹扫描适配 202 Job + 轮询任务结果
- `frontend/src/views/pentest/workbench/index.vue`
  - Intruder 适配异步 Job 轮询与结果查询
  - 旧同步探测显式传 `async:false` 保持工作台兼容
  - 取消静默不弹错
- `frontend/src/api/pentest.ts`：新增 Job/会话导入/锁定/API 资产筛选/导入/矩阵/验证/模板/包分析/报告定稿等 API 封装

---

## 5. 权限/种子

- 新增权限码：`pentest:access:run`、`pentest:probe:run`、`pentest:probe:template:manage`、`pentest:package:analyze`、`pentest:recon:run`、`pentest:crawl:browser`、`pentest:approval:review`
- `route_perm` 种子补充 stage4 新路由（Job/会话/API 资产/矩阵/验证/模板/预认证/安装包/链扩展/报告扩展）

---

## 6. 测试与验证记录

| 命令 | 结果 |
| --- | --- |
| `go test ./internal/pentest/... -count=1` | 通过（含既有 stage1~stage3 全部用例 + stage4 新增用例） |
| `go test ./internal/modules/auth/... ./internal/modules/route_perm/... -count=1` | 通过 |
| `go test ./internal/pentest/jsextract -count=1` | 通过（wrapper/编码/模板/噪声/静态资源/38 路径） |
| `go build ./...`（远程 192.168.56.14 linux/amd64） | 通过（`BACKEND_BUILD_OK`） |
| `go test ./internal/pentest/... ./internal/modules/auth/... ./internal/modules/route_perm/... -count=1`（远程） | 通过 |
| 前端 `pnpm exec vue-tsc --noEmit`（远程 Node 20.19.6） | 通过（`FRONTEND_TYPECHECK_OK`） |
| 前端 `pnpm build`（远程） | 通过（`FRONTEND_BUILD_OK`，vite 生产构建完成） |

---

## 7. 已知边界与后续项（如实说明）

1. **浏览器爬虫（browser mode）**：已实现 `BrowserDriver`/`HTTPBrowserDriver` 本机回环 sidecar 协议、身份 Cookie/Header 注入、范围/同主机二次过滤、XHR/fetch 捕获写入 API 资产、功能开关与失败降级静态（`browser_failed`）；sidecar 进程（无头 Chromium 代理）需按协议独立部署/启动，未在 default 启动中拉起。
2. **OOB 部署**：已实现待命回调行登记、`waitOOBCallback` 异步轮询（可取消/受预算上限）、回调更新 `matched_at` 与来源追溯、OOB matcher → confirmed_proof；默认使用本地回调地址，外部 Interactsh 兼容服务可按 `PENTEST_OOB_BASE_URL` 指向受控入口。
3. **命令注入时间盲校准**：已实现基础阈值比较（标记 suspected/low，未自动 confirmed）；完整 3 次基线中位数校准与复测确认可继续增强。
4. **前端重构页面**：新增 `/pentest/stage4` 阶段4能力工作台（任务/认证会话锁定/API资产导入/越权矩阵IDOR/验证模板/预认证指纹安装包/报告覆盖）并接入菜单，关键修复（取消静默/超时/authFromSurface/异步 Job）完成；未新增 Playwright E2E 自动化用例集。
5. **61.210 真实验收**：本机无对 61.210 的授权网络访问，验收采用 fixture/单测等价覆盖（错误码 999999、锁定、Tomcat 400 反射、SPA fallback、NetSafe/nginx/OpenSSL_isecos、RSA-1024 解析逻辑）；实际目标回归需在授权环境按 `07-验收对照S4-01~32.md` 执行。
6. **生产默认安全（默认口令/CORS）**：capabilities/security-check 返回生产安全告警（admin 仍为默认口令、CORS 含 `*`、SQLite 多实例提示）；未强制阻断启动/登录以避免影响现有部署，部署时需按告警整改。
7. **PostgreSQL**：已在远程 PostgreSQL 12 临时库用 goose 执行 `migrations/postgres` 1~78 全部成功并校验 stage4 新表/列存在；生产当前仍为 SQLite，若切 PG 按同脚本执行。

---

## 8. 文档索引

- [`01-W0-可信判定与契约止血.md`](./01-W0-可信判定与契约止血.md)
- [`02-W1-异步执行与大数据底座.md`](./02-W1-异步执行与大数据底座.md)
- [`03-W2-W3-认证后资产化与越权矩阵.md`](./03-W2-W3-认证后资产化与越权矩阵.md)
- [`04-W4-漏洞验证引擎与模板体系.md`](./04-W4-漏洞验证引擎与模板体系.md)
- [`05-W5-预认证指纹安装包与攻击链.md`](./05-W5-预认证指纹安装包与攻击链.md)
- [`06-W6-报告体验与加固.md`](./06-W6-报告体验与加固.md)
- [`07-验收对照S4-01~32.md`](./07-验收对照S4-01~32.md)
- [`08-变更文件与部署说明.md`](./08-变更文件与部署说明.md)
- [`09-部署记录-192.168.56.14.md`](./09-部署记录-192.168.56.14.md)
