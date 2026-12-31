# 27 M2 基线修复状态与 SLA

> 定位：给 S6 基线失败项补“谁认领、什么时候到期、是否已修”的跟踪层，并在按资产视图与待修复队列里把逾期的先拎出来。
> 状态：2026-12-11 已实现；后端测试、前端类型检查与构建通过。

---

## 1. 交付

| 能力 | 状态 | 说明 |
| --- | --- | --- |
| 修复字段 | ✅ | `fix_state` / `fix_owner` / `fix_due_at` / `fixed_at` / `fix_note` |
| 状态机 | ✅ | `open` / `in_progress` / `fixed` / `accepted` / `false_positive` |
| 结果不可改 | ✅ | 只写修复跟踪字段，`status`/`severity`/`title`/`detail` 原样保留 |
| 更新接口 | ✅ | `PATCH /baseline/checks/:id/fix` |
| 待修复清单 | ✅ | `GET /baseline/fix-queue`，逾期 → 严重度 → 到期时间排序 |
| SLA 指标 | ✅ | 修复率、逾期率、中位修复时长、无到期时间、未指派 |
| 资产聚合 | ✅ | `baseline/summary` 的资产行补 `open_fix`/`overdue`/`fixed`/`unassigned` |
| 前端页签 | ✅ | 新增“待修复与 SLA”，4 张指标卡 + 筛选 + 处理弹窗 |
| 详情抽屉 | ✅ | 展示修复状态/负责人/到期或修复时间/原因 |

---

## 2. 接口

### 2.1 更新修复状态

```text
PATCH /pentest/baseline/checks/:id/fix
{ "fix_state": "in_progress", "fix_owner": "alice",
  "fix_due_at": "2026-12-20T00:00:00Z", "clear_due": false,
  "fix_note": "已排期，跟随 3.2 发布" }
→ PentestBaselineCheck（含新增修复字段）
```

规则：

- 只有 `fail` / `error` 的检查允许修复跟踪；`pass`/`skipped`/`info` 直接 400，
  避免把噪声项塞进待修复队列；
- `fix_state` 必须属于允许集合，非法值 400；
- `accepted`（接受风险）与 `false_positive`（误报）必须填 `fix_note`，否则 400；
- `fixed` 写 `fixed_at = now`；回到 `open`/`in_progress` 清空 `fixed_at`；
- `fix_due_at` 为 nil 且 `clear_due=false` 表示“不改到期时间”，
  `clear_due=true` 才显式清空；
- 未传的字段沿用原值（部分更新），不覆盖负责人/备注；
- 每次更新写审计 `baseline.fix`（含 check/asset/state/owner），便于追责。

### 2.2 待修复清单与 SLA

```text
GET /pentest/baseline/fix-queue?project_id=prj_xxx&limit=200
→ {
  "schema": "pentest.baseline.fix_queue.v1",
  "items": [
    {"id":"bch_...","check_key":"tls.legacy","title":"TLS 旧版本","category":"transport_security",
     "severity":"high","status":"fail","asset_id":"ast_...","asset_host":"a.example.com",
     "fix_state":"in_progress","fix_owner":"alice","fix_due_at":"2026-12-05T00:00:00Z",
     "fix_note":"排期中","overdue":true,"days_overdue":6,"priority":168}
  ],
  "total": 1,
  "states": {"open":0,"in_progress":1,"fixed":2,"accepted":0,"false_positive":0},
  "sla": {"tracked":3,"open":0,"in_progress":1,"fixed":2,"accepted":0,"false_positive":0,
          "overdue":1,"due_soon":0,"no_due":0,"unassigned":0,
          "sla_fix_rate":0.667,"overdue_rate":0.333,"median_fix_hours":20}
}
```

口径：

- `tracked` 只统计 `fail`/`error`，`pass`/`skipped`/`info` 不进 SLA；
- 终态（`fixed`/`accepted`/`false_positive`）不进入 `items`，也不再计逾期；
- `overdue` = 有到期时间、非终态、到期时间早于当前；
- `due_soon` = 非终态且到期时间在未来 72 小时内；
- `no_due` = 非终态且没有到期时间（这类无法考核 SLA，单独计数而非算作合格）；
- `unassigned` 只在非终态里统计；
- `sla_fix_rate = fixed / tracked`，`accepted`/`false_positive` **不计入分子**，
  避免“接受风险”把修复率刷高；
- `median_fix_hours` = `fixed_at - created_at` 的中位数（小时），偶数取中间两值均值；
- `items` 排序：`priority`（严重度权重 + 逾期加成）→ 到期时间早的优先 → 标题；
  `priority` 只用于排序，不写入数据库、不参与任何结论。

### 2.3 概览补字段

`GET /pentest/baseline/summary` 返回值新增：

- `assets[]` 每行补 `open_fix` / `overdue` / `fixed` / `unassigned`；
- 顶层补 `sla`（结构同 2.2 的 `sla`）。

资产排序改为：逾期条数降序 → 失败+错误降序 → critical 降序 → 主机名。

---

## 3. 数据库

`migrations/00062_pentest_baseline_fix.sql`：

```sql
ALTER TABLE pentest_baseline_check ADD COLUMN fix_state VARCHAR(20) NOT NULL DEFAULT 'open';
ALTER TABLE pentest_baseline_check ADD COLUMN fix_owner VARCHAR(50) NOT NULL DEFAULT '';
ALTER TABLE pentest_baseline_check ADD COLUMN fix_due_at TIMESTAMP;
ALTER TABLE pentest_baseline_check ADD COLUMN fixed_at TIMESTAMP;
ALTER TABLE pentest_baseline_check ADD COLUMN fix_note TEXT NOT NULL DEFAULT '';
ALTER TABLE pentest_baseline_check ADD COLUMN updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP;
CREATE INDEX idx_pentest_baseline_check_fix
    ON pentest_baseline_check(project_id, fix_state, fix_due_at);
```

- 旧数据 `fix_state` 默认 `open`，等于“全部待处理”，无需回填脚本；
- `models.PentestBaselineCheck` 同步新增字段，`EnsurePentestTables` 的 AutoMigrate 自动补列；
- Down 段不删列（SQLite 删列需重建表），只留 `SELECT 1`，避免升级后数据丢失。

---

## 4. 前端

`views/pentest/baseline/index.vue`：

- “按资产”页签：
  - 新增“逾期待修”汇总卡（逾期数 / 追踪数 / 未指派数）；
  - 有逾期时顶部红色告警；
  - 资产表新增“修复跟踪”列：待修、逾期、未指派、已修；
- 新增“待修复与 SLA”页签：
  - 4 张指标卡：SLA 修复率、逾期率、中位修复时长、无到期时间；
  - 筛选：修复状态下拉 + “只看逾期” + “只看未指派”；
  - 表格列：严重度、检查项、资产、修复状态、负责人、到期时间（逾期标红 + 逾期天数）、处理；
- “处理”弹窗：状态、负责人、到期时间（`t-date-picker` 带时间，`value-type=timestamp`）、原因/备注；
  前端先拦“接受风险/误报未填原因”，后端仍二次校验；
- 检查详情抽屉补修复状态/负责人/到期或修复时间/原因，且 `fail`/`error` 时出现“更新修复状态”按钮
  （`v-permission="'pentest:baseline:fix'"`）；
- `findCheck` 从队列跳到检查页签并按失败过滤，便于核对原始结论。

---

## 5. 与安全边界

- 新增权限码 `pentest:baseline:fix`（更新修复状态），读接口沿用 `pentest:baseline:view`；
- 前端按钮 `v-permission` 只做体验，后端 `RequirePermission` 是唯一边界；
- 修复跟踪**不改** run、范围、证据与 AI 边界；不新增执行入口、不发起任何网络请求；
- `project_guard.go` 的实体反查表补 `/pentest/baseline/checks/` → `pentest_baseline_check`，
  enforce 模式下按项目角色校验，避免跨项目改别人基线；
- SLA 是提示性指标，不自动关闭问题、不自动降级严重度。

---

## 6. 验证

```text
cd backend-go
go test ./internal/pentest/ ./internal/migrate/ ./internal/modules/menu/ ./internal/modules/route_perm/ ./internal/modules/auth/ -count=1
# ok  backend-go/internal/pentest        7.224s
# ok  backend-go/internal/migrate        1.726s
# ok  backend-go/internal/modules/menu   3.010s
# ok  backend-go/internal/modules/route_perm 29.511s
# ok  backend-go/internal/modules/auth   5.638s

cd frontend
npx vue-tsc --noEmit   # 通过（无输出）
npx vite build         # ✓ built in 45.77s
```

新增 `baseline_fix_test.go`：

- `TestBaselineFixUpdateRules`：`pass` 检查拒绝跟踪；非法状态拒绝；
  `accepted` 无原因拒绝；认领+到期时间生效；`fixed` 写 `fixed_at`；
  回退清空 `fixed_at`；队列排序逾期优先；SLA 计数与修复率/逾期率正确。
- `TestBaselineSLAStatsMedianAndRates`：`tracked=5`，终态不参与未指派，
  `due_soon=1`、`no_due=1`，中位数 20 小时，修复率 0.4。
- `TestBaselineSummaryFixFieldsAndSLA`：资产行修复字段与顶层 `sla` 一致。
- `TestBaselineFixQueueIgnoresTerminal`：终态不进队列；空 `project_id` 返回空清单不报错。

---

## 7. 未完成

- 默认 SLA 策略（按严重度自动计算 `fix_due_at`）尚未内置，当前由人工填写；
- 逾期通知/定时提醒未接入 `automation`；
- 修复状态变更历史只留审计日志，没有独立的“修复时间线”表；
- 资产页签的“修复跟踪”列尚未支持点击下钻到该资产的待修复子集；
- SLA 趋势（按周看逾期率）未做，需要定时快照。

---

## 8. 回滚

- 新增路由可单独撤下：`RegisterBaselineFixRoutes` 一行注释即可，基线检查其余功能不受影响；
- 新增权限码 `pentest:baseline:fix` 可从 `auth/seed.go` 与 `route_perm/seed.go` 删除，
  已授权角色会保留无效权限码，不影响启动；
- 表字段是纯新增（默认 `open`），历史行为等价于“未开始跟踪”；
- 前端页签与按钮可单独撤下，`summary` 新增字段旧调用方可忽略。
