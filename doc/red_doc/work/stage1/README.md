# 渗透测试模块重构实施进度（work/stage1）

> 依据：`doc/red_doc/design/stage1/` 的 13 份设计文档
> 实施目标：先交付 **R0 体验止血 + 可解释最小闭环**，再进入 R1 结果可信与报告。
> 代码基准：`backend-go/internal/pentest`、`frontend/src/views/pentest`、`frontend/src/components/pentest`

---

## 1. 当前状态

| 切片 | 主题 | 状态 | 说明 |
| --- | --- | --- | --- |
| R0 | 体验止血 + 可解释最小闭环 | **约 75%（R0-7 部分）** | 组件、扫描向导、Plan/Preview、Run 摘要、报告列表、术语清理已落地并部署 |
| R1 | 结果可信 + 单 Run 报告 + 生命周期 | **约 99%** | 范围归一化、覆盖账本/API、摘要口径、生命周期、SLA、复测已落地；剩页面级视觉细化 |
| R2 | 认证 + Engagement 交付 | **99%** | 登录配置/测试连接/认证爬虫重登、越权提升、Engagement HTML+PDF、审批/交付包/证据多卷/版本 diff、PG 迁移目录全部落地 |
| R3 | 规模化与集成 | 未开始 | 不在本轮范围 |

R0 内部估算：R0-1 组件 70%、R0-2 向导 90%、R0-3 Plan/Preview 90%、R0-4 摘要 80%、R0-5 报告列表 70%、R0-6 术语/错误 55%、R0-7 稳定性 20%。

**结论**：R0/R1/R2 的功能与工程化项已全部关闭并部署；PostgreSQL goose 迁移目录、证据分卷清单、CopyableId、DataTable、SSE、PDF 均已完成。R3 按设计不在本轮范围。

---

## 2. 文档索引

| 文件 | 内容 |
| --- | --- |
| [`00-R0改造总览.md`](./00-R0改造总览.md) | R0-1~R0-7 逐项完成度、证据、未完成原因 |
| [`01-后端改造记录.md`](./01-后端改造记录.md) | 新增/修改接口、数据字段、迁移、算法口径 |
| [`02-前端改造记录.md`](./02-前端改造记录.md) | 新组件、扫描向导、列表/详情改造、术语替换 |
| [`03-验收与回归记录.md`](./03-验收与回归记录.md) | 已执行的构建/测试命令与结果、人工验收待办 |
| [`04-未完成项与R1计划.md`](./04-未完成项与R1计划.md) | 明确未做的内容、R1/R2 对接点、回滚开关 |
| [`05-第二轮实施与部署记录.md`](./05-第二轮实施与部署记录.md) | R1/R2 第二轮改动、远程构建、部署、数据库修复与验收结果 |
| [`06-第三轮收尾与部署记录.md`](./06-第三轮收尾与部署记录.md) | 认证测试/爬虫、报告审批/交付包、越权提升、SLA、MITM 向导、cron、导出 0 行与部署验收 |
| [`07-工程化收尾记录.md`](./07-工程化收尾记录.md) | 证据权限/分卷、Manifest diff、S3 重登、请求取消、Toast 去重、URL query、1280 级走查 |
| [`08-最终收尾与验收.md`](./08-最终收尾与验收.md) | Engagement PDF、PostgreSQL 兼容、认证会话集成测试、Fuzz Job 持久化、最终浏览器验收 |
| [`09-全部剩余项收尾.md`](./09-全部剩余项收尾.md) | DataTable 全量替换、证据多卷、列表 SSE、项目页签 URL、PG 兼容与最终验收 |
| [`10-三项长尾关闭与最终部署.md`](./10-三项长尾关闭与最终部署.md) | PostgreSQL goose 方言目录、证据分卷清单、CopyableId、最终部署 |

---

## 3. 变更范围（代码）

### 后端

- 新增 `backend-go/internal/pentest/scan_plan.go`：ScanPlan 读模型、列表/单方案、只读 `preview`。
- 新增 `backend-go/internal/pentest/run_summary.go`：`pentest.run.summary.v1`、覆盖状态/评分、未覆盖项、惰性回填。
- 新增 `backend-go/migrations/00063_pentest_stage1_refactor.sql`：run 摘要/方案字段、报告交付字段（加法式）。
- 修改 `run_service.go`：创建 run 时写入 `plan_key/plan_version`，详情返回 summary。
- 修改 `runner.go`：run 结束写入 summary/coverage；移除“MVP-0 跳过”提示。
- 修改 `handler.go`：新增 `/scan-plans`、`/scan-plans/preview`、`/runs/:id/summary`；创建 run 兼容 `plan_key/overrides/targets`；列表补 summary。
- 修改 `findings.go`：报告列表补项目名/主机数/条目数/发现数/最高严重度。
- 修改 `profiles.go`：内置方案描述与阶段同源，去掉会过期的 MVP 文案。
- 修改 `stage_s8.go`：报告写入 `kind/title/classification/manifest/content_hash`。

### 前端

- 新增组件：`PentestDialog`、`DataTable`、`EmptyState`、`ErrorPanel`、`CopyableId`、`CoverageBar`。
- 新增页面：`/pentest/scans/new`（三步扫描向导）。
- 改造页面：项目列表/详情、执行列表/详情、报告列表/详情、Fuzz、定时与通知、发现/风险/资产的空态与术语。
- 项目页与执行页的“创建扫描”统一跳转向导，不再打开两套弹窗。

---

## 4. 关键行为变化

1. **创建扫描只有一个入口**：项目页、执行页、执行列表的 `create=1` 都进入 `/pentest/scans/new`。
2. **提交前可解释**：Step 3 展示主机/授权条目/Web 入口/排除、阶段链、端口、预计耗时、出口、优先级、队列位置、预检结果。
3. **预检只读**：`POST /scan-plans/preview` 不创建 run、不生成快照、不修改范围；有单元测试保护。
4. **Run 列表有结果与覆盖**：执行列表新增“方案/结果/覆盖/耗时”，覆盖栏区分完整/部分/证据不足。
5. **0 发现不再只写“执行 S4/S5 后出现”**：执行详情按 `complete/partial/insufficient` 给出不同说明，并列出未覆盖能力。
6. **报告列表可读**：名称、项目、类型、目标、风险、状态、版本、作者、生成时间、固定操作列；空态给出下一步。
7. **术语清理**：主界面移除 `MVP-0`、`kind=retest`、`last_error` 等内部词（仍在后端字段/高级视图中保留）。

---

## 5. 如何验证（最短路径）

```powershell
cd backend-go
go test ./internal/pentest/... ./internal/models/...

cd ..\frontend
npx vue-tsc --noEmit
pnpm build
```

本机 Node 版本过低时，构建结果记录见 [`03-验收与回归记录.md`](./03-验收与回归记录.md)。

手工走查：

1. 项目页 → 新建项目（授权人/授权说明必填）→ 详情 → 发起扫描；
2. 向导 Step 1 添加范围 → Step 2 选择方案 → Step 3 检查预检/队列 → 创建；
3. 执行详情首屏看结论/覆盖/未覆盖项；
4. 报告页看列表列与空态，下载 HTML/PDF；
5. 1280×800 下确认向导按钮、报告操作列、弹窗底栏可见。
