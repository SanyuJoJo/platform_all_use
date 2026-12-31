# 15 M2 项目成员：enforce 覆盖

> 定位：把 `14` 的项目成员从“影子模式”推进到可实际开启的 `enforce`。
> 覆盖 `/pentest` 下的人类 REST 路由；Relay Agent / MCP 使用项目绑定 Token，不走中间件。
> 状态：2026-12-10 已实现；后端测试、前端类型检查通过。

---

## 1. 交付

| 能力 | 状态 | 说明 |
| --- | --- | --- |
| 全局项目角色守卫 | ✅ | `/pentest` 路由组统一 `projectMemberGuard` |
| project_id 解析 | ✅ | path / query / JSON body / 实体 ID 自动解析 |
| 实体项目反查 | ✅ | 发现/资产/入口/run/报告/复测/artifact/网络/流量/AI/保存视图等 |
| 最小角色 | ✅ | GET=viewer；写=member；项目/成员/导出/网络拦截=admin |
| 缺 project_id | ✅ | 有过滤能力的列表放行并过滤；其他项目级请求 400 |
| 列表过滤 | ✅ | 项目列表、发现、run、报告、复测、Inbox 按成员项目过滤 |
| 超管绕过 | ✅ | 平台超管不受项目角色限制 |
| shadow 保留 | ✅ | 影子模式只审计 `project.member.shadow_deny`，不拒绝 |
| 灰度开关 | ✅ | `PENTEST_PROJECT_MEMBER_MODE=off|shadow|enforce` |

---

## 2. 守卫行为

```text
/pentest/**（人类 REST）
  -> AuthMiddleware（登录态）
  -> projectMemberGuard
       off      : 放行
       shadow   : 解析项目 -> 审计“会拒绝谁” -> 放行
       enforce  : 解析项目 -> 角色不足 403；缺 project_id 400
  -> RequirePermission（平台 RBAC）
  -> handler
```

解析顺序：

1. `/pentest/projects/:id`、`/pentest/read/projects/:id` 直接取 path；
2. `?project_id=`；
3. JSON body 的 `project_id`；
4. 实体 `:id` 反查 `project_id`；
5. 批量发现取 `ids[0]` 的项目；
6. 评论按 `entity_type/entity_id` 反查。

白名单（不需要 project_id）：

```text
GET/POST /pentest/projects        # 项目列表/创建；列表按成员过滤
GET      /pentest/read/projects
GET      /pentest/findings        # 无 project_id 时按成员项目过滤
GET      /pentest/findings/facets
GET      /pentest/runs
GET      /pentest/reports
GET      /pentest/retests
GET      /pentest/read/runs
GET      /pentest/assignees
GET      /pentest/profiles
GET      /pentest/fuzz/wordlists
GET      /pentest/baseline/standards
POST     /pentest/findings/batch/undo
GET      /pentest/inbox           # 内部按成员项目过滤
```

其他项目级请求在 enforce 下必须显式带 `project_id`，避免“省略项目参数=全项目扫描”。
带过滤能力的列表（发现/分面/run/报告/复测/项目/Inbox）可以不传 `project_id`，
由服务层限制为成员项目集合；集合为空时返回空列表。

---

## 3. 最小项目角色

| 路由类型 | 最小角色 |
| --- | --- |
| GET/HEAD 读取 | viewer |
| 复核/评论/执行/复测/AI/定时等写操作 | member |
| 项目修改/归档/快照/成员/导出 Token/导出 JSONL/网络/拦截 | admin |
| 平台超管 | 绕过 |

平台 RBAC 仍然独立生效：项目角色不能授予平台没有的权限。

---

## 4. 列表过滤

enforce 下，当请求不带 `project_id` 时：

- **项目列表**：只返回成员项目 + `owner/created_by` 兜底项目；
- **发现/分面**：`AllowedProjectIDs` 限制 `project_id IN (...)`；
- **run/报告/复测**：同一套允许项目集合；
- **Inbox**：5 类源表统一按允许项目集合过滤；
- **空集合**：返回空列表，不泄露其他项目计数。

shadow 模式不做过滤，保持与 M1 完全一致。

---

## 5. 兼容与兜底

- 历史项目无成员行时，`owner`/`created_by` 作为兜底角色（owner/admin）；
- 新建项目在事务内直接写入成员行：指定 owner → owner，创建人 → admin/owner；
- 即使成员行意外缺失，创建人仍可通过 `created_by` 兜底访问；
- 回填迁移仍保留，启动后把历史 owner/created_by 写入成员表；
- Relay Agent / MCP 使用项目绑定 Export Token，不经过人类 REST 守卫。

---

## 6. 验证

```text
cd backend-go
go test ./internal/pentest/ ./internal/migrate/ ./internal/modules/menu/ ./internal/modules/route_perm/ ./internal/modules/auth/ -count=1
# 全部 ok

cd frontend
npx vue-tsc --noEmit   # 通过
npx vite build         # ✓ built in 40.87s
```

新增/覆盖：

- `TestProjectMemberGuardEnforce`
  - viewer 可读项目；
  - 非成员列表/详情 403；
  - 缺 project_id 400；
  - viewer 不能写项目，owner 可以；
  - 全局项目列表放行；
  - shadow 不拒绝。
- `TestProjectMemberRolesAndScope`
  - `AllowedProjectIDs`、发现列表空集合/成员集合过滤；
  - 最后 owner 移除/降级保护；
- 既有分诊/评论/Inbox/Run/报告用例不回归。

---

## 7. 未完成

- Relay Agent / MCP Token 的项目角色绑定校验（当前依赖 Token 的 project_id）；
- 项目成员变更后的缓存/会话失效（当前每次请求实时查表）；
- owner 转移/成员状态/项目详情按钮门禁已在 `16-M2-owner转移与角色门禁-落地记录.md` 补齐；
- 其他页面（发现/run/报告）的按钮级门禁；
- 灰度观察看板、拒绝率统计与回滚演练。

---

## 8. 回滚

- 立即止血：`PENTEST_PROJECT_MEMBER_MODE=off`，恢复 M1 行为；
- 代码：撤 `g.Use(h.projectMemberGuard())` 与列表过滤参数即可；
- 数据：保留 `pentest_project_member`，不删表；
- 权限：撤 `pentest:project:member` 的菜单/路由权限，不影响既有项目查看/管理。
