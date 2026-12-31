# 12 M1 落地记录（分面、cursor、证据权限、视图更新、复测向导、报告对比）

> 定位：stage4 M1 收尾切片。补齐“筛选后可点分面、列表可游标翻页、视图可更新/另存、证据正文独立权限”，
> 并把报告版本对比、复测创建向导接到现有入口。不改变 stage2 的 run/范围/证据/AI 边界。
> 状态：2026-12-09 已实现；后端测试与前端类型检查通过。

---

## 1. 交付

| 能力 | 状态 | 说明 |
| --- | --- | --- |
| 分面计数 | ✅ | `GET /pentest/findings/facets`；status/severity/category/source/assignee/tag 六维 |
| 分面 UI | ✅ | 发现列表顶部可点击分面；与 URL query、保存视图共用同一套筛选字段 |
| cursor 分页 | ✅ | `cursor` + `next_cursor`；finding 的 severity/last_seen/first_seen/cvss 稳定排序 |
| 视图更新/另存 | ✅ | 复用 `PATCH /pentest/views/:id`；前端“更新当前视图”“另存为” |
| 证据权限拆分 | ✅ | 新增 `pentest:finding:evidence`；详情默认只回证据元数据，正文走独立接口 |
| 复测创建向导 | ✅ | 风险页“创建复测”：选项目/基线 run/预设/目标，创建 `kind=retest` run |
| 报告版本对比 | ✅ | 报告阅读器“版本对比”：按来源 run 的发现指纹对比新增/移除/严重度与状态变化 |

---

## 2. 分面计数

### 2.1 契约

```text
GET /pentest/findings/facets?project_id=&status=&severity=&category=&source=&assignee=&tag=&facet=
→ {
  "facets": {
    "severity": {"critical": 1, "high": 2},
    "status": {"suspected": 2, "confirmed": 1},
    "category": {"security_headers": 3},
    "source": {"scan": 3},
    "assignee": {"alice": 2, "": 1},
    "tag": {"web": 2, "外部": 1}
  },
  "total": 3,
  "total_estimated": false
}
```

- 计算某一维时排除该维自身的筛选：点“严重度=高”后，严重度分面仍能看到 critical/low，
  其他维度继续受当前筛选约束。
- `assignee` 的空字符串表示“未指派”；前端显示为“未指派”，点击映射为 `assignee=unassigned`。
- `tag` 在 Go 层聚合，避免 SQLite/PG 的 JSON 函数差异；同一发现内重复标签只计一次。
- `facet` 为 CSV 时可只请求部分维度；未传时返回全部六维。
- 分面与列表共用 `findingQuery`，不另写一套过滤逻辑；跨项目计数约束与列表一致。

### 2.2 前端

- 列表顶部渲染可点击 chip：选中再次点击取消；显示当前筛选后的总数与每维前 8 项，超出显示 `+N`。
- 点击分面会同步更新 URL query，因此分享链接、保存视图、刷新后状态一致。
- 新增类别/来源筛选控件；保存视图白名单已包含 `category/source`，前端回填与保存同步补齐。

---

## 3. cursor 分页

```text
GET /pentest/findings?project_id=p1&sort=last_seen&limit=50&cursor=eyJ...
→ { "items": [...], "total": 1234, "next_cursor": "eyJ...", "total_estimated": false }
```

- 游标是 Base64URL 编码的不透明 JSON；至少包含排序标识、排序值/时间、最后一条 `id`。
- 排序统一追加 `id DESC` 作为稳定次序；只对 finding 的 `severity`（默认）/`last_seen`/`first_seen`/`cvss` 开放。
- 显式传 `cursor` 时忽略 `offset`，避免二次跳页；`cursor` 与当前 `sort` 不一致返回 400。
- `total` 仍是真实计数；取满一页才返回 `next_cursor`。
- 前端发现列表新增“连续加载”开关：关闭时保持页码分页；开启后隐藏页码、按 cursor 追加，
  底部显示“已加载 X / total”和“加载更多”。筛选/排序变化会重置列表，URL query 仍保持一致。

---

## 4. 保存视图更新与另存为

- 后端仍使用 `PATCH /pentest/views/:id`，仅 owner/超管可改；本次只补前端入口。
- 发现列表新增：
  - **更新当前视图**：把当前 URL query 写回当前视图，保留名称/共享设置；
  - **另存为**：以当前筛选创建新视图，默认名称为「原视图名 副本」，便于团队派生。
- 保存/更新后重新拉取视图列表；同名冲突仍由后端返回明确错误。

---

## 5. 证据权限拆分

### 5.1 权限

新增 `pentest:finding:evidence`（查看/下载证据正文），并同步：

- `auth_permission` 种子；
- `platform_menu` 按钮：发现与证据 → 查看证据正文；
- `platform_route_permission`：`GET /findings/:id/evidence`、`GET /artifacts/:id`；
- 路由中间件与前端提示。

`pentest:asset:view` 退回“资产/端口/入口元数据”，不再默认授予证据正文。

### 5.2 接口行为

```text
GET /pentest/findings/:id        → 元数据 + evidence 摘要；无证据权限时 evidence=[]，
                                    evidence_redacted=true，evidence_count 保留
GET /pentest/findings/:id/evidence → 证据正文列表（需 pentest:finding:evidence）
GET /pentest/artifacts/:id       → 证据文件下载（需 pentest:finding:evidence）
```

- 详情页在无权限时显示“证据正文受权限限制（共 N 条）”，不暴露正文/片段。
- 审查/列表仍只需要 `pentest:finding:view`；证据正文按需单独授权。

---

## 6. 复测创建向导

风险与复测页新增“创建复测”：

1. 选择项目；
2. 选择基线 `scan` run（succeeded/partial/failed 均可，作为 `parent_run_id`）；
3. 选择复测预设（S9 不存在时后端会自动追加）；
4. 可选限定目标与说明；
5. 创建 `kind=retest` run 并跳转执行详情。

后端仍走 `POST /pentest/runs`，没有新增第二套执行入口；S9 以基线 run 的发现为基线，
按 `root_cause_key`/`fingerprint` 匹配当前发现，生成 `new/still_open/reopened/fixed/unverifiable`。

---

## 7. 报告版本对比

报告阅读器新增“版本对比”：

- 列出同项目其他报告版本；
- 分别读取两份报告 `source_run_id` 的发现，按指纹匹配；
- 展示新增、移除、严重度/状态变化，并给出汇总。

对比只使用发现元数据（标题/严重度/状态），不读取证据正文；无证据权限也可使用。
局限：若两个报告版本来源 run 不同，对比反映的是两次执行之间的差异，而不是同一份 HTML 的逐字 diff。

---

## 8. 验证

```text
cd backend-go
go build ./internal/pentest/ ./internal/modules/auth/ ./internal/modules/menu/ ./internal/modules/route_perm/
go test ./internal/pentest/ -count=1
go test ./internal/modules/menu/... ./internal/modules/route_perm/... ./internal/modules/auth/... -count=1
```

覆盖：

- `TestFindingFacetsExcludeOwnDimension`：分面排除自身维度；
- `TestFindingFacetsAssigneeTagAndSelection`：负责人/标签分面与 `facet` 选择；
- `TestFindingCursorPagination`：游标翻页不重不漏、与排序绑定；
- 既有分诊/评论/Inbox/撤销/保存视图用例不回归。

前端：

```text
cd frontend
npx vue-tsc --noEmit      # 通过
npx vite build            # ✓ built in 50.70s
```

---

## 9. 未完成 / 后续

- 从单条发现直接发起复测；
- 报告 HTML 正文逐字 diff；
- 项目成员级可见性（M2）、Inbox 忽略/已读（M2）。

> 分面 `__other__`/展开、cursor 滚动恢复、复测导出、报告章节差异已在 `13-M1-收尾打磨-落地记录.md` 补齐。

---

## 10. 回滚

- 分面：撤前端分面条与 `GET /findings/facets` 路由即可；列表/视图不受影响。
- cursor：调用方不传 `cursor` 时行为与 offset 分页一致；回滚可忽略 `next_cursor`。
- 视图：撤“更新/另存为”按钮即可；PATCH 接口原本已存在。
- 证据权限：可把 `findings/:id/evidence` 与 `artifacts/:id` 路由临时改回 `pentest:asset:view`；
  详情仍可通过 `evidence_redacted` 降级为只回元数据。
- 复测向导/报告对比：纯前端入口，撤按钮即可；创建复测仍可在执行页用 `kind=retest` 完成。
