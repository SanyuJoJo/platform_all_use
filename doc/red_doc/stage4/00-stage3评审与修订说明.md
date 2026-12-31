# 00 stage3 评审与修订说明

> 目的：回答“stage3 是否合理、哪里不合理、stage4 改了什么”。
> 方法：文档主张 × 代码事实 × 数据模型 × 可交付性，四层交叉核对。
> 结论只评价设计与事实一致性，不评价代码质量本身。

---

## 1. 评审范围与方法

| 维度 | 做法 |
| --- | --- |
| 文档 | 通读 `stage3/README.md`、`00`~`05`，对照 `stage2/00`、`02`、`11`、`12`、`13`、`14` |
| 后端 | 走查 `handler.go`、`run_service.go`、`findings.go`、`mcp.go`、`traffic_service.go`、`stage_s3.go`、`models/pentest.go`、`auth/seed.go`、`menu/seed.go` |
| 前端 | 走查 `frontend/src/views/pentest/**`、`frontend/src/api/pentest.ts`、`router/dynamic.ts`、`utils/menu.ts` |
| 数据库 | 核对 SQLite/PostgreSQL 双驱动、迁移、索引、FTS 能力 |
| 交付 | 核对任务数、排期、人员假设、性能指标是否有测量口径 |

> 走查时间：2026-12-04。代码是唯一事实来源；stage3 的“现状”描述凡与代码不符，均列入问题清单。

---

## 2. 总体结论

**stage3 的问题意识成立，设计方向成立，实施口径不成立。**

- **成立**：把“数据库管理台”改成“安全工作台”；任务导向 IA；人读优先；稳定 URL；四态；证据链；“未测试/无法验证”必须显性。
- **不成立**：部分“现状”与代码不符；搜索/视图只考虑 SQLite；权限与协作假设没有数据模型；范围与工期明显偏乐观；若干验收数字不可测。

因此 stage4 不推翻 stage3 的价值观，而是做四件事：

1. 修正事实错误与内部矛盾；
2. 把“想做的全部”收敛成 M0/M1/M2；
3. 给出 SQLite/PostgreSQL 双后端可落地的查询与存储方案；
4. 把权限、协作、指标改成“有模型、有证据、可验收”。

---

## 3. 应保留的部分

| 保留项 | 原因 |
| --- | --- |
| 任务导向 IA（总览/项目/执行/发现/Inbox/专项/网络流量/交付） | 现有 13 项按后端模块平铺，确实不符合日常任务 |
| 详情路由化，抽屉只做快速预览 | 抽屉无 URL、不能分享、后退失效，是明确可用性问题 |
| 人读优先、状态三编码、相对时间、JSON 折叠 | 现有页面大量裸 ID/JSON，阅读成本高 |
| 四态（加载/空/错误/部分失败） | 现有页面多数只有 loading + empty + toast |
| 全链路可点击（发现→资产→入口→证据→流量→复测） | 后端血缘字段较全，前端未暴露 |
| “未测试/无法验证”显性化 | 安全平台最危险的误读是把“没测到”当“没问题” |
| 验收用任务成功率/耗时/点击数 | 比“页面存在”更接近真实可用性 |
| 不改变 stage2 安全边界 | 方向正确，必须保留 |

---

## 4. 问题清单

### 4.1 A 类：硬错误与内部矛盾

| ID | stage3 原文/主张 | 事实与证据 | 判定 | stage4 处置 |
| --- | --- | --- | --- | --- |
| A1 | `05` §6.2 标题“任务脚本（8 个）”，下表实际 10 行 | 表格含 1~10 共 10 项；§6.3 又写“至少 9/10 任务” | **硬错误** | 已改标题为“10 个：8 核心 + 2 扩展”，通过标准改为核心 8 项 ≥90%、扩展单独记录 |
| A2 | `00` U-13 “run 详情缺流水线/失败目标/SSE” | 后端已有 `GET /pentest/runs/:id/stream`（`handler.go:75`），`StreamRun` 支持 `since` 补发（`:714-786`）；前端 `runs/index.vue` 仍 `setInterval(tick, 3000)`（`:758-765`、`:911`） | **表述不准确**：缺的是前端 SSE 消费，不是后端 SSE | 已改为“缺 SSE 消费”，并注明后端已有 |
| A3 | `02` §9.2 “先补齐到 15，建议扩展到约 20”，随后列 6 个新工具 | 9 现有 + 6 补齐 = 15；再 +6 = 21 | **算术不一致** | 已改为“再增加 6 个至 21” |
| A4 | `01` 路由 `/pentest/automations` | 现有菜单种子为 `/pentest/automation`（单数，`menu/seed.go:770-775`） | **会破坏现有菜单** | 已改为 `/pentest/automation`，并在 §2.2 后补旧路由重定向 |
| A5 | `03` 引用权限 `pentest:finding:evidence` | 权限种子只有 `pentest:finding:view` / `pentest:finding:review` / `pentest:asset:view`（`auth/seed.go:160-198`） | **引用了不存在的权限码** | 已改为 M0 复用 `pentest:asset:view`；M1 若要独立证据权限，在 stage4/03 新增 |
| A6 | `02` §10.6 重建接口权限 `pentest:admin` | 权限种子无 `pentest:admin` | **引用了不存在的权限码** | 已改为新增 `pentest:search:admin`，并在 stage4/03 定义 |
| A7 | `02` §8.6 新增 `POST /reports`、`POST /retests` | 现有 `POST /runs` 已支持 `kind=report|retest` + `parent_run_id`（`run_service.go:61-85`） | **入口语义重复风险** | 已加注：新接口只是包装，必须复用同一 service |
| A8 | `02` §10.4 新增 `position`/`value_type`/`sample_masked` | 现有 `pentest_param` 已有 `location`/`type`/`sample`（`models/pentest.go:576-588`） | **重复列** | 已改为复用现有列，只补 `tested` |
| A9 | `02` §10.2 `pentest_finding_comment` 与 stage2 `pentest_comment` “二者择一” | stage2/02 已命名 `pentest_comment`；迁移中尚无表 | **未决命名** | 已裁决统一用 `pentest_comment(entity_type/entity_id)` |
| A10 | `02` §4.4 与 §10.6 两次定义 `pentest_search` | 同一张表两处 DDL | **重复定义** | 已加注“只定义一次，迁移只建一次” |

### 4.2 B 类：技术选型与可移植性

| ID | stage3 主张 | 事实与风险 | 判定 | stage4 处置 |
| --- | --- | --- | --- | --- |
| B1 | FTS5 `tokenize='trigram'` 作为搜索主方案 | 后端 `database.go:75-91` 按 DSN 支持 `glebarez/sqlite` 与 `gorm.io/driver/postgres`；PostgreSQL 没有 FTS5 | **单后端方案，PG 不可用** | stage4/02 改为“搜索文档表 + 方言索引”：SQLite FTS5 / PG `pg_trgm` GIN，统一 `search_mode` |
| B2 | `CREATE VIEW v_endpoint_flat` 等 SQLite 视图 | 视图 SQL 含 SQLite 习惯写法；PG 类型/函数不完全兼容 | **未给 PG 版本** | stage4/02 明确视图只用于 SQLite 快照；PG 用查询 service，不依赖视图 |
| B3 | 直接要求 cursor 分页 | 现有列表统一 offset/limit（`findings.go:512-519`、`handler.go:801-809`） | **一次性改造成本高** | stage4/01 把 cursor 放到 M1，M0 保留 offset/limit；统一响应先落地 |
| B4 | 搜索索引与主表双写，但未定义事务边界 | SQLite 单写、PG 并发；双写失败会造成搜索与主表不一致 | **一致性风险** | stage4/02 定义同事务 upsert + 夜间重建 + 差异校验；失败降级 LIKE |
| B5 | 统一 `pentest_search` 与 stage2 的 `pentest_finding_fts`/`pentest_traffic_summary_fts` 并存 | stage2/02 第 895 行明确两张 FTS 表 | **索引重复** | stage4/02 裁决：统一搜索文档表取代两张旧 FTS；旧表不建或只做迁移兼容 |

### 4.3 C 类：数据模型与权限缺口

| ID | stage3 主张 | 事实与证据 | 判定 | stage4 处置 |
| --- | --- | --- | --- | --- |
| C1 | “我的待办/指派给我”依赖 `assignee` | `pentest_finding` 无 `assignee` 字段（`models/pentest.go:611-651`） | **字段不存在** | stage4/02 增补 `assignee`，明确为 `auth_user.username`；M0 未上线时默认视图退化 |
| C2 | 保存视图“分享给项目成员” | 无项目成员表；只有平台级 `RequirePermission` | **无模型支撑** | stage4/03：M1 只按“有项目查看权限”共享；M2 再引入 `pentest_project_member` |
| C3 | 评论/@/关注 | 无 `pentest_comment` 迁移；`pentest_notification` 是项目级订阅，不是用户级关注（`models/pentest.go:1309-1342`） | **能力不存在** | stage4/03：M1 只做评论（统一表）；@/关注/用户级通知放 M2 |
| C4 | Inbox 聚合网络变更/拦截/CA 审批 | `pentest_approval.kind` 默认 `fuzz_payload`，唯一索引 `(project_id, kind, key)`（`00045_pentest_approval.sql:10-28`）；代码只写 `fuzz_payload` | **无数据源** | stage4/03：M1 只聚合 5 类已有源；扩展 kind 放 M2 |
| C5 | 跨项目搜索 `scope=all` + “项目成员/管理员” | 无项目成员；平台 RBAC 是唯一授权 | **权限假设不成立** | stage4/03：M0/M1 `scope=all` 仅平台管理员；M2 再按项目成员收紧 |
| C6 | 风险分冗余到 finding，S7 写入 | `pentest_risk_score` 按 `(finding_id, model)` 唯一（`models/pentest.go:1119-1133`），可能多模型 | **来源不明确** | stage4/02 增加 `risk_model`，明确默认模型与回填规则 |
| C7 | `pentest_finding_comment` 与 stage2 命名冲突 | 见 A9 | **一致性问题** | 统一 `pentest_comment` |

### 4.4 D 类：范围、工期与指标

| ID | stage3 主张 | 风险 | 判定 | stage4 处置 |
| --- | --- | --- | --- | --- |
| D1 | U0 2 周完成 IA + 设计系统 + 全局搜索 + FTS + 发现筛选/分面/保存视图 + 资产/入口页 + 数据迁移 | 仅“设计系统 + 资产/入口页 + 搜索”就接近 2 周×2 人 | **明显偏乐观** | stage4/01 拆成 M0（4~5 周）并删去分面/保存视图/评论/Inbox |
| D2 | U1 3 周完成发现详情/批量/Run 详情/Inbox/报告/复测 | 报告阅读器 + 复测差异 + Inbox 都是独立子系统 | **偏乐观** | M1 单独 5 周，报告先 HTML 阅读器，结构化 outline 后置 |
| D3 | U2 3 周覆盖网络/流量/越权/Fuzz/基线/AI | 7 个专项模块，每个都有独立后端语义 | **严重偏乐观** | M2 6~7 周，按“排障优先”排序，低频能力可裁剪 |
| D4 | U3 2 周完成键盘/a11y/10 万压测/移动/可用性测试/文档 | 10 万压测与 a11y 走查本身需要多轮 | **偏乐观** | 拆入 M2 尾部与独立验收周；压测在 M1 就开始埋点 |
| D5 | 搜索 P95 ≤300ms（10 万发现） | 未给硬件、数据集、查询类型；SQLite LIKE 回退不可能稳定 300ms | **不可测承诺** | stage4/04 给参考环境与 500ms 目标，未达标降级并显示 `search_mode` |
| D6 | 30 条分诊 ≤10 分钟 | 若含逐条读证据，20 秒/条不现实 | **口径不清** | 拆成“批量分诊 30 条 ≤15 分钟”和“深度复核 5 条 ≤10 分钟” |
| D7 | “任意关键对象 ≤2 次点击可达” | 详情内关联对象可能需要 3 次 | **绝对化** | 改为“从总览/列表到详情 ≤2 次；详情内关联 ≤1 次跳转” |

### 4.5 E 类：文档一致性与表述

| ID | 问题 | 处置 |
| --- | --- | --- |
| E1 | `05` 任务数 8/10 矛盾 | 已修正（A1） |
| E2 | `00` U-13 把前端缺口写成后端缺口 | 已修正（A2） |
| E3 | `02` MCP 15/20/21 不一致 | 已修正（A3） |
| E4 | `01` 自动化路由单复数不一致 | 已修正（A4） |
| E5 | `03`/`02` 引用不存在的权限码 | 已修正（A5/A6），stage4/03 统一权限表 |
| E6 | `02` 搜索表重复定义 | 已修正（A10） |
| E7 | `02` 评论表二选一未决 | 已裁决（A9） |
| E8 | `02` 参数列重复 | 已修正（A8） |
| E9 | `01` `/pentest/risk`、`/pentest/export` 被新 IA 移除但未给重定向 | 已在 `01` §2.2 后补旧路由兼容说明 |
| E10 | `04` “五类待办 100% 聚合”超出模型 | 已加数据源收敛说明；stage4/03 给矩阵 |

---

## 5. 代码证据附录

| 事实 | 位置 |
| --- | --- |
| 路由总表、只读组 8 条、SSE 路由 | `backend-go/internal/pentest/handler.go:29-113` |
| SSE 实现与 `since` 补发 | `backend-go/internal/pentest/handler.go:714-786` |
| 项目概览只有 assets/alive/ports/runs 计数 | `backend-go/internal/pentest/handler.go:186-207` |
| 发现筛选仅 project/run/status/severity/category/keyword | `backend-go/internal/pentest/findings.go:474-522` |
| MCP 9 个工具与实现 | `backend-go/internal/pentest/mcp.go:36-46`、`:117-215` |
| 报告/复测通过 run kind 创建 | `backend-go/internal/pentest/run_service.go:61-85` |
| endpoint 字段（无 auth_required/summary/last_run_id） | `backend-go/internal/models/pentest.go:494-510` |
| param 字段（location/type/sample） | `backend-go/internal/models/pentest.go:576-588` |
| finding 字段（无 assignee/tags/risk_score） | `backend-go/internal/models/pentest.go:611-651` |
| report 字段（无 summary/outline/finding_count/pdf_error） | `backend-go/internal/models/pentest.go:701-723` |
| retest 字段（无 summary/counts） | `backend-go/internal/models/pentest.go:1184-1216` |
| 风险分唯一键 `(finding_id, model)` | `backend-go/internal/models/pentest.go:1119-1133` |
| 通知是项目级订阅 | `backend-go/internal/models/pentest.go:1309-1342` |
| 审批 kind 默认 fuzz_payload | `backend-go/migrations/00045_pentest_approval.sql:10-28` |
| 权限种子（无 finding:evidence / admin） | `backend-go/internal/modules/auth/seed.go:160-198` |
| 13 个 pentest 页面菜单 | `backend-go/internal/modules/menu/seed.go:699-781` |
| SQLite/PostgreSQL 双驱动 | `backend-go/internal/database/database.go:75-91` |
| S3 写 param 表 | `backend-go/internal/pentest/stage_s3.go:283-315` |
| 发现抽屉与 `location_json` | `frontend/src/views/pentest/findings/index.vue:49-113` |
| 发现列表分页 offset | `frontend/src/views/pentest/findings/index.vue:140` |
| run 3 秒轮询 | `frontend/src/views/pentest/runs/index.vue:758-765`、`:911` |

---

## 6. 已对 stage3 做的修订

| 文件 | 修订 |
| --- | --- |
| `stage3/05-实施路线与验收.md` | 任务数改为 10（8 核心 + 2 扩展）；通过标准同步；顶部加 stage4 权威说明 |
| `stage3/00-现状评估与可用性差距.md` | U-13 改为“缺 SSE 消费”，注明后端已有 SSE |
| `stage3/02-检索、查询与数据契约.md` | 补 PG 限制；修 MCP 21；加报告/复测入口说明；统一评论表；参数列去重；权限码修正；性能目标加参考环境；项目成员假设修正 |
| `stage3/03-展示与交互规范.md` | 证据权限改为现有 `pentest:asset:view`，并注明 M1 可新增 |
| `stage3/01-目标信息架构与关键页面.md` | 自动化路由改为 `/pentest/automation`；补旧路由重定向；成员 Tab 后置；默认视图退化；Inbox 数据源收敛 |
| `stage3/04-关键流程设计.md` | 报告/复测入口说明；Inbox 验收收敛；评论/@/关注分层 |
| `stage3/README.md` | 标注“问题陈述，实施以 stage4 为准” |
| `doc/red_doc/README.md` | 增加 stage4 索引，调整 stage3 定位 |

---

## 7. 未采纳的 stage3 建议

| 建议 | 不采纳原因 | stage4 替代 |
| --- | --- | --- |
| 一步到位做 cursor 分页 | 现有全 offset；一次性改造会拖慢 M0 | M0 offset，M1 高频列表 cursor |
| FTS5 作为唯一搜索 | PostgreSQL 不支持 | 双实现 + 统一 `search_mode` |
| `pentest_finding_comment` | 与 stage2 `pentest_comment` 冲突 | 统一 `pentest_comment` |
| 新增 `position/value_type/sample_masked` | 与现有 `location/type/sample` 重复 | 复用现有列 |
| Inbox 一次聚合网络/拦截/CA | 无 `approval.kind` 数据源 | M1 五类，M2 扩展 |
| “项目成员/项目级权限”直接上线 | 无表、无中间件、无测试，安全风险高 | M2 单独设计 + 灰度 + 越权测试 |
| 10 万发现 P95 300ms 作为硬指标 | 未给环境，SQLite LIKE 回退不成立 | 参考环境实测 + 降级口径 |

---

## 8. 评审结论

- **stage3 合理吗？** 作为“问题陈述与设计意图”合理；作为“实施设计”不合理。
- **哪里不合理？** 事实错误、单后端搜索、权限/协作假设、范围与指标。
- **stage4 做了什么？** 修正事实、收敛范围、双后端方案、权限裁决、可测验收。
- **下一步？** 按 `01` 的 M0 开始，不要先做 Inbox/报告阅读器/网络拓扑；先把“找得到、看得懂、点得通”做扎实。
